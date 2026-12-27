---
name: reclaimit
description: "Trigger: free disk space, inspect developer artifacts, reclaimit analyze, classify worktrees, review cleanup plans. Guide read-first ReclaimIt workflows."
license: MIT
metadata:
  author: "svg153"
  version: "1.0"
---

## Activation Contract

Use this skill when a user asks to inspect developer disk usage, classify Git worktrees, compare ReclaimIt reports, or prepare a cleanup plan.

## Hard Rules

- Run a ReclaimIt command only when the user requests that inspection or cleanup workflow. Never execute commands as part of installing or reading this skill.
- Never install ReclaimIt or this skill automatically. If ReclaimIt is unavailable, explain the official installation options and wait for the user.
- Never delete with shell commands, another tool, or a ReclaimIt command the user has not explicitly approved.
- Treat `unknown`, `orphan-review`, `cached-reachable-review`, and `unpushed-keep` as review-only. Only `merged-safe` after explicit `--verify-remote` is remotely verified; it still does not grant cleanup approval.
- Do not infer safety from size or regeneration descriptions. Plans and selection manifests contain real paths; inspect them locally and never expose their contents in logs or shared evidence.

## Decision Gates

| Request | Safe workflow |
| --- | --- |
| Inspect a workspace | `reclaimit analyze --root <workspace>` |
| Classify worktrees | `reclaimit classify --root <workspace>`; add `--verify-remote` only when the user accepts a read-only network query |
| Compare saved JSON reports | `reclaimit diff BEFORE.json AFTER.json` |
| Prepare cleanup for review | Run `reclaimit analyze --root <workspace> --export-plan PLAN.json`, inspect the private plan, then run `reclaimit clean --root <workspace> --plan PLAN.json --dry-run` |
| Apply a reviewed plan | Have the user inspect the exact plan locally and review the dry-run results; use `--yes` only after the user explicitly approves applying that unchanged plan |

## Execution Steps

1. Check `reclaimit --help` and the relevant `reclaimit help <command>` before using unfamiliar options.
2. Keep the requested root narrow. Use read-only analysis first and explain review-only findings.
3. For cleanup, tell the user to inspect the exported plan in a local viewer, then present the dry-run results for review without exposing private paths in shared evidence. Re-scan and ask again if the plan or candidate state changes.
4. After explicit approval of the exact reviewed plan, run `reclaimit clean --root <workspace> --plan PLAN.json --yes`. Report the result and any preserved items.

## Output Contract

State the root analyzed, command used, findings that need review, and whether any cleanup was explicitly approved. Do not expose private paths in shared reports.

## References

- [Manual installation and removal](https://github.com/svg153/reclaimit/blob/main/docs/user-skill-installation.md)
- [Synthetic prompt evaluations](https://github.com/svg153/reclaimit/blob/main/skills/reclaimit/evals.md)
- [ReclaimIt safety contract](https://github.com/svg153/reclaimit/blob/main/docs/category-safety-contract.md)
