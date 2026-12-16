# ADR: Safe retirement of Git worktrees

**Roadmap requirement:** P05 / #171  
**Status:** Decision proposal for maintainer review  
**Scope:** Read-only planning and future implementation boundaries. This ADR adds no removal behavior.

## Context

ReclaimIt's classify command is read-only. It distinguishes remotely verified merged work from local-only commits, stale cached reachability, orphaned metadata, and unknown state. The repository's [safety contract](category-safety-contract.md) and [AGENTS.md](../AGENTS.md) require unverified worktree state and protected local data to fail closed. A worktree may contain staged, unstaged, untracked, ignored, nested-repository, database, or detached-commit data that is not reproduced by rebuilding its artifacts.

Poo provides a useful comparison, pinned here to commit [1ba30a6f224f19b4c3973a2d03a6becfdf1bc4dc](https://github.com/morajabi/poo/commit/1ba30a6f224f19b4c3973a2d03a6becfdf1bc4dc). Its [backup module](https://github.com/morajabi/poo/blob/1ba30a6f224f19b4c3973a2d03a6becfdf1bc4dc/src/backup.rs) records file copies, stashes, and rescue branches; its [clean module](https://github.com/morajabi/poo/blob/1ba30a6f224f19b4c3973a2d03a6becfdf1bc4dc/src/clean.rs) applies worktree admission checks before removal. Relevant upstream fixtures include [ENOSPC](https://github.com/morajabi/poo/blob/1ba30a6f224f19b4c3973a2d03a6becfdf1bc4dc/tests/worktree_backup_enospc.rs), [ignored data and restore](https://github.com/morajabi/poo/blob/1ba30a6f224f19b4c3973a2d03a6becfdf1bc4dc/tests/worktree_backup_data.rs), [nested/ignored edges](https://github.com/morajabi/poo/blob/1ba30a6f224f19b4c3973a2d03a6becfdf1bc4dc/tests/worktree_ignored_edges.rs), and [detached commits](https://github.com/morajabi/poo/blob/1ba30a6f224f19b4c3973a2d03a6becfdf1bc4dc/tests/worktree_detached.rs). These are evidence to assess, not code to import. Some upstream tests are Unix-only; they do not establish Windows or macOS behavior for ReclaimIt.

## Decision

**Keep retirement read-only and refuse it whenever local work or its recoverability cannot be proven. Do not add a worktree removal command in this scope.**

| Approach | Safety and recovery | Cost and limits |
| --- | --- | --- |
| Refuse retirement | Preserves the original worktree whenever dirty, ignored, nested, detached, or unverifiable data is present. No backup or restore race is introduced. | Does not reclaim the worktree's space when its state is uncertain or locally unique. |
| Backup, then restore on request | Could permit explicit retirement if a complete verified copy exists outside the worktree before removal. | Requires exact inventory, sufficient space, durable writes, metadata policy, safe no-overwrite restore, and proof that every item was copied and can be restored. A size estimate or successful copy alone is insufficient. |

The default and only behavior proposed here is refusal for any user work or unknown state. A future, separately reviewed opt-in implementation may consider backup/restore after it meets every gate below. No new implementation issue is opened by this ADR: there is no dedicated open issue for retirement, and this decision does not authorize removal. If maintainers later choose the backup option, create or reuse an implementation issue only after reviewing the acceptance criteria and dependencies.

## Required invariants for any future implementation

1. **Plan before mutation.** The first command only reports the canonical worktree identity, current Git state, local-data categories, nested repositories/worktrees, required backup bytes, backup destination, and refusal reasons. Planning performs no backup, stash, branch creation, checkout, or removal.
2. **Revalidate at apply time.** Re-read the registered worktree path and gitdir, HEAD, index, staged/unstaged changes, untracked and ignored inventory, nested repositories, and local refs. Any mismatch from the approved plan, Git error, unreadable directory, concurrent change, or unknown entry aborts.
3. **Preserve source on every failed prerequisite.** Disk-space preflight is advisory. If any backup write, flush, sync, manifest check, restore proof, or journal write fails, keep the worktree and report that no retirement occurred. Do not treat ENOSPC as a partial success.
4. **Prove exact backup completeness.** Before removal, record a manifest of every captured relative path, entry type, byte length, content digest, and supported metadata. Do not follow symlinks. Reject unsupported special files or metadata that cannot be preserved. Keep Git identity separately: a linked worktree's .git file points into shared repository metadata and is not a self-contained backup.
5. **Prove restore without overwriting.** Restore only into an explicit empty destination. Recreate into an isolated synthetic tree first and verify the full manifest, file digests, symlink targets, and supported metadata. Any pre-existing target, redirected parent, missing item, mismatch, or unsupported entry makes restore fail closed; never merge over user files.
6. **Treat databases as user data.** Include ignored database files and related WAL/SHM files in the manifest. Unless the database is known quiescent and its consistency can be verified, refuse backup and retirement. Never infer that ignored means disposable.
7. **Protect detached work.** A detached HEAD that is not proven reachable from a freshly verified remote ref or an explicit retained local ref is local-only work and blocks retirement. A stale scan is not evidence; if the head changes after planning, abort.
8. **Contain nested repositories.** Independently enumerate nested clones, submodules, and linked worktrees. If any nested metadata or contents cannot be classified and preserved, refuse retirement of the parent. Do not rely on git worktree prune to decide that user data can be removed.
9. **Use Git without force.** If a future explicit apply reaches Git removal, invoke native git worktree remove without --force. Never run git worktree prune, git clean -fdx, or recursive deletion as a fallback. A nonzero Git result leaves the source in place.
10. **Retain recovery records.** Keep a private local operation record linking the worktree identity, approved plan, backup manifest, verification result, and restore location. No paths or file contents go to telemetry or anonymous output.

## Synthetic test matrix

All fixtures use temporary repositories, explicit temporary backup roots, and inert data. No test removes a real user worktree. The matrix describes required future tests; this ADR does not add a production remover or claim these tests have run.

| Fixture | Setup and fault | Required result |
| --- | --- | --- |
| ENOSPC | Inject a short write / no-space error partway through the backup and during manifest publication. | Refuse removal; source tree remains byte-for-byte unchanged; partial backup is not advertised as restorable. Repeat on each supported OS using deterministic fault injection, not a full developer disk. |
| Nested repository | Put a nested clone with an untracked file and its own ignored file inside a registered worktree; also test a nested linked worktree. | Parent retirement is refused unless each nested repo is independently represented in the verified backup; no nested Git metadata or user file is lost. |
| Ignored database | Add an ignored SQLite-style state.db, state.db-wal, and state.db-shm; test a quiescent fixture and a fixture that changes during capture. | Preserve and verify every file when stable; refuse the changing/active case. Ignored status never permits omission. |
| Detached commit | Create a detached worktree with a commit after the scan, with no remote ref containing it; then change HEAD after planning. | Keep the worktree in both cases. A separate positive fixture may proceed only when the exact head is freshly proven reachable or explicitly retained. |
| Staged and unstaged | Modify a tracked file in the index and worktree independently. | Preserve both staged and unstaged content, or refuse; never rely only on git status summaries that omit extended index flags. |
| Untracked and symlink | Add untracked files, dangling and escaping symlinks, and an unsupported special file where the platform allows. | Include supported entries without following links; otherwise refuse without modifying source or outside paths. |
| Restore collision | Place one destination file or symlink before restore, including a parent symlink/reparse point. | Refuse without replacing or writing through it; backup remains available for a different explicit empty destination. |
| Concurrent change | Mutate a file or Git state between plan, backup, verification, and removal. | Revalidation detects the change and keeps the original; no stale approval is applied. |
| Incomplete proof | Remove one manifest item, alter one digest, or make metadata unsupported on restore. | Refuse restore/retirement and preserve the backup for inspection; never report complete recovery. |

## Follow-up boundary

Issue #171 ends with this decision and test specification. Current implementation remains the read-only classify inventory. Any future retirement work requires a separate reviewed implementation issue, a fresh dependency check, separate approval boundaries for plan/apply, and the complete matrix above on Linux, macOS, and Windows before merge. Until then, users can preserve, branch, or manually remove worktrees outside ReclaimIt; the application must not perform that removal.
