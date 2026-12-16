# Poo rule catalog research (R03)

**Decision record, 2026-12-16.** The R03 inventory for #163 is read-only and did
not import upstream rules or change runtime behavior. The final R04 section
records separately verified official documentation for built-in additions.
Paths below use only
documented placeholders (`$HOME`, `%LOCALAPPDATA%`, `<project>`); the inventory
contains no personal paths, report data, usernames, or exact machine sizes.

## Sources and reproducibility

Poo was pinned to commit [`1ba30a6`](https://github.com/morajabi/poo/commit/1ba30a6f224f19b4c3973a2d03a6becfdf1bc4dc)
(`1ba30a6f224f19b4c3973a2d03a6becfdf1bc4dc`). Its `docs/mods.md` describes
literal and glob matching, executable providers, overrides, and the immutable
safety floor. The pinned core tree contains 28 TOML files; relevant Git blob
hashes (SHA-1 as reported by GitHub) are:

| Source | Blob |
| --- | --- |
| [`docs/mods.md`](https://github.com/morajabi/poo/blob/1ba30a6f224f19b4c3973a2d03a6becfdf1bc4dc/docs/mods.md) | `53a8cf38604fb15c40890ca8a146f8d581527bf4` |
| [`rules/core/python.toml`](https://github.com/morajabi/poo/blob/1ba30a6f224f19b4c3973a2d03a6becfdf1bc4dc/rules/core/python.toml) | `f8d352a9550d004286950fd4adbfd3a56559be94` |
| [`rules/core/rust.toml`](https://github.com/morajabi/poo/blob/1ba30a6f224f19b4c3973a2d03a6becfdf1bc4dc/rules/core/rust.toml) | `488c1c82ec20abcaf82c3f42f00471689b52563a` |
| [`rules/core/containers.toml`](https://github.com/morajabi/poo/blob/1ba30a6f224f19b4c3973a2d03a6becfdf1bc4dc/rules/core/containers.toml) | `ebb22527124ce4b6e18df01aebad26090667132d` |
| [`rules/core/dev-web.toml`](https://github.com/morajabi/poo/blob/1ba30a6f224f19b4c3973a2d03a6becfdf1bc4dc/rules/core/dev-web.toml) | `900ec088b4cf2138e7d9a7c73f54a8307d4133f6` |
| [`rules/core/ai.toml`](https://github.com/morajabi/poo/blob/1ba30a6f224f19b4c3973a2d03a6becfdf1bc4dc/rules/core/ai.toml) | `3dce6f0211b9b14503b6226a8842b114d4865b3a` |
| [`rules/core/tools-editors.toml`](https://github.com/morajabi/poo/blob/1ba30a6f224f19b4c3973a2d03a6becfdf1bc4dc/rules/core/tools-editors.toml) | `ab8ea58fefc4ab77956dd572ffeb41355c8758b6` |
| [`LICENSE`](https://github.com/morajabi/poo/blob/1ba30a6f224f19b4c3973a2d03a6becfdf1bc4dc/LICENSE) | `ff31220b67ba890a682785566a13f9701602e329` |

Upstream is MIT-licensed (Copyright 2026 Mo Rajabi). No rule payload or source
code is copied here; the table below paraphrases inventory findings and links
to the pinned files. Keep this attribution with any future copied material and
include the MIT notice if any substantial portion is adopted.

## Ecosystem gap matrix

“Evidence” below is the minimum proof to consider, not a deletion policy. A
future implementation must use reclaimit's literal catalog, platform fixtures,
Git tracked/ignored checks, and fail-closed admission contract. Poo's glob
matchers, configurable executable providers, actions, and broader policy model
are explicitly outside this shortlist.

| Ecosystem / upstream examples | OS and path evidence | Regeneration cost and risk | ReclaimIt status / decision |
| --- | --- | --- | --- |
| JavaScript: project `node_modules`, tool-specific build state | Project-local; package manifest/lockfile plus Git state. Windows/macOS/Linux fixtures required. | Reinstall can download packages; build directories need named tool evidence. | `node_modules` already exists. Keep; do not broaden generic `build`, `dist`, framework, or glob rules from Poo without separate evidence. |
| Python: `.venv`/`venv`, `__pycache__`, `.pytest_cache`, `.mypy_cache`, `.tox` | Project-local names; venv evidence includes `pyvenv.cfg` and a project manifest. Validate Windows `Scripts` as well as Unix `bin`. | Recreate environments or caches from project configuration; medium cost for dependencies. | Existing categories cover these. Poo's `env`, `virtualenv`, wildcard Conda, user environments, and notebook checkpoints are broader or can contain user data; do not import them. |
| Python: Ruff cache (`.ruff_cache`) | Project-local, tool-specific name; require Ruff/project evidence and untracked/unignored candidate checks. | Rebuilt by Ruff; low cost, but verify the official default and cache semantics before implementation. | Candidate P2; add paired project-positive and unrelated-directory-negative fixtures before any code change. |
| Rust: `target/` | Project-local `Cargo.toml`, Cargo target markers, and Git checks; all supported OSes. Cargo permits a configured target directory. | Rebuilt by Cargo; usually medium cost. | Already covered by `rust-target`; preserve existing matcher and fixtures. Cargo registry paths need separate OS-aware resolution and should be review-only due to offline rebuild cost. |
| Go: build cache (`GOCACHE`) | OS-specific standard cache directory or explicit `GOCACHE`; discover via `go env GOCACHE`, never hard-code a macOS/Linux home path. | `go clean -cache` or a later build repopulates it. Rebuilding can be costly; Go says ordinary cache deletion is generally unnecessary. | Candidate P1 for research follow-up; show as report/review until a narrowly scoped, fail-closed resolver and opt-in semantics are specified. Go module cache already exists separately. |
| Containers: BuildKit cache, Docker volumes and VM disks | Engine-managed and platform-dependent; no safe generic home-folder suffix. Volume and disk contents can be user data. | Build cache is managed by builder garbage collection; volumes/VM disks can be non-regenerable data. | Build cache report-only, through an explicit supported engine API if ever added. Docker volumes, desktop disk images, VM disks and arbitrary providers are unsupported/protected; never scan-and-delete them as caches. |
| Editors and coding agents: caches versus sessions, history, workspace storage, databases | Vendor paths and formats vary; many locations contain credentials, active sessions, prompts, diffs, or user-created state. | Cache rebuild may be possible; history/session contents are data and may be irreplaceable. | Defer editor packs pending vendor-specific evidence. Preserve agent worktree/session protections; never promote history, credentials, databases, workspace storage, or checkpoints into safe cleanup. |

The field-evidence record in [`field-evidence-2026-11-25.md`](field-evidence-2026-11-25.md)
shows useful coarse measurements for package caches and agent data, but has no
Ruff or Go-build-cache measurement. Therefore candidate ranking is provisional,
not a claim that those two are the largest user opportunity. Existing #54 asks
for opt-in, anonymized category evidence; its current thread has no responses.

## Official documentation checked

The linked pages were fetched successfully on 2026-12-16. These references
support sample paths or regeneration claims; they do not prove a candidate is
safe to delete.

| Claim checked | Official source and evidence |
| --- | --- |
| Cargo writes build output under workspace `target/` by default and supports `CARGO_TARGET_DIR`. | [Cargo build cache](https://doc.rust-lang.org/cargo/reference/build-cache.html) |
| Python `venv` creates the requested directory and `pyvenv.cfg`; executables differ by platform. | [Python `venv`](https://docs.python.org/3/library/venv.html) |
| Python bytecode may be written under project `__pycache__`, or redirected via `PYTHONPYCACHEPREFIX`. | [Python command line and environment](https://docs.python.org/3/using/cmdline.html#envvar-PYTHONPYCACHEPREFIX) |
| Go selects a system-appropriate build-cache path, honors `GOCACHE`, prints the effective path via `go env GOCACHE`, and documents `go clean -cache`. | [Go build and test caching](https://pkg.go.dev/cmd/go#hdr-Build_and_test_caching) and [go clean](https://pkg.go.dev/cmd/go#hdr-Remove_object_files_and_cached_files) |
| uv resolves its cache directory from explicit config/env or OS-specific defaults, including `%LOCALAPPDATA%` on Windows. | [uv caching](https://docs.astral.sh/uv/concepts/cache/) |
| Ruff lists `.ruff_cache` among default cache-related directories; this is only evidence for a candidate matcher, not a cleanup command. | [Ruff configuration](https://docs.astral.sh/ruff/configuration/#cache-dir) |
| Docker BuildKit cache has a builder-managed garbage-collection policy; this does not authorize removal of volumes or VM disks. | [Docker build garbage collection](https://docs.docker.com/build/cache/garbage-collection/) |
| npm documents cache operations (`verify`, `clean`) and its cache setting; resolve the effective location from npm rather than assuming one OS path. | [npm cache](https://docs.npmjs.com/cli/v11/commands/npm-cache/) |

## Prioritized research backlog and fixture contract

1. **P1 — Go build cache resolution.** Specify how the scanner obtains the
   effective `GOCACHE` without hard-coded OS paths, command execution during
   scanning, or unsafe fallback. Fixtures: explicit and default-like locations
   on Windows/macOS/Linux; symlink/reparse ancestors; missing tool/config;
   unknown or inaccessible location (must omit); verify cache contents remain
   outside repository/user data. No deletion command may be run by ReclaimIt.
2. **P2 — Ruff project cache.** Confirm upstream cache defaults and versioned
   cleanup guidance before implementing. Fixtures: Ruff-marked project with
   `.ruff_cache`; same basename without Ruff evidence; tracked/ignored cache;
   similarly named sibling; all supported platforms. Unknown evidence omits.
3. **P2 — Cargo registry cache.** Resolve `$CARGO_HOME` and platform defaults
   before considering paths. Keep report/review-only until offline build impact
   is addressed. Fixtures: custom home, Unix and Windows layouts, offline
   lockfile build, tracked/ignored paths, missing metadata and symlink ancestor.
4. **Defer — Docker and agent/editor state.** Any future work must use an
   explicit vendor-supported read-only inventory, prove data/cache distinction,
   and default to protected/report-only. Synthetic fixtures must include
   volumes, VM disks, credentials, session history, active work and workspace
   storage; every unknown or unreadable case stays protected.

The Go-cache, Ruff, Cargo-registry, Docker, and agent/editor items above remain
research candidates only. Each needs its own approved issue/specification,
regression tests before a fix, platform coverage, and acceptance evidence; no
task becomes unblocked by this document alone.

## R04 accepted artifact evidence

These upstream references support the R04 implementation metadata; they do not
authorize deletion. Every candidate remains review-only and is filtered by
Git tracking/ignore evidence.

| Candidate | Official source | Bounded claim and exclusions |
| --- | --- | --- |
| Maven `target` | [Maven Clean Plugin](https://maven.apache.org/plugins/maven-clean-plugin/) | The `clean` goal removes the project build output directory. The scanner requires `pom.xml`; packaged output may still be useful, so it remains review-only. |
| .NET `bin` / `obj` | [`dotnet clean`](https://learn.microsoft.com/dotnet/core/tools/dotnet-clean) | The command cleans prior build output and intermediate output. The scanner requires a project/solution file extension and keeps the category at review risk. |
| CMake `CMakeFiles` | [CMake `CMAKE_FILES_DIRECTORY`](https://cmake.org/cmake/help/latest/variable/CMAKE_FILES_DIRECTORY.html) and [CMake build mode](https://cmake.org/cmake/help/latest/manual/cmake.1.html#build-tool-mode) | CMake generates internal build-system metadata. Only `CMakeFiles` beside `CMakeCache.txt` is matched; the full build directory and its outputs are not. |
| Terraform `.terraform/providers` | [`terraform init`](https://developer.hashicorp.com/terraform/cli/commands/init) and [dependency lock file](https://developer.hashicorp.com/terraform/language/files/dependency-lock) | Initialization installs providers and the lock file records provider selections. Only provider binaries with `.tf` source and `.terraform.lock.hcl` are matched; modules, state, backend metadata, source, and whole `.terraform` trees are excluded. |

The built-in evidence primitive `parent_file_extensions` recognizes variable-
named project manifests without globs. It is also available to explicit user
packs only for a fixed allowlist of project extensions and cannot bypass the
normal untracked/non-ignored checks.

## R05 pinned agent path candidates

The following paths were read from Poo's pinned `rules/core/ai.toml` blob
(`3dce6f0211b9b14503b6226a8842b114d4865b3a`) and `mod.toml` at commit
`1ba30a6f224f19b4c3973a2d03a6becfdf1bc4dc`. They are candidate locations,
not imported policy: ReclaimIt keeps state paths opt-in, caches review-only,
and the #145 classifier strictly read-only.

| Vendor | Worktree root candidates | Session/state candidates | Cache/version candidates |
| --- | --- | --- | --- |
| Copilot | `~/.copilot/copilot-worktrees` (existing) | `~/.copilot/session-state`, `~/.copilot/history-session-state` | `~/.copilot/pkg/universal` versions require active-link resolution |
| Codex | `~/.codex/worktrees` (existing) | `~/.codex/sessions`, `~/.codex/archived_sessions`, state databases | `~/.codex/cache`, `~/.codex/plugins/cache`; app-server releases require active-link resolution |
| Claude Code | `~/.claude/worktrees` | `~/.claude/projects`, `~/.claude/file-history` | `~/.claude/plugins/cache`; `~/.local/share/claude/versions` requires active-link resolution |
| Cursor | `~/.cursor/worktrees` | `~/.cursor/chats`, `~/.cursor/projects`, `~/.cursor/ai-tracking` | VS Code-family `Cursor/CachedExtensionVSIXs`; cursor-agent versions require active-link resolution |
| OpenCode | `~/.opencode/worktrees`, `~/.local/share/opencode/worktree` | `~/.local/share/opencode/storage`, `snapshot`, and `opencode.db` | `~/.cache/opencode` |

R05 PR A accepts only the listed worktree/session suffixes and exact cache
locations. Worktree/session IDs remain opt-in. Pinned version directories are
not candidates until the read-only version inventory proves which entry is
active; missing, dangling, or ambiguous pointers keep every version. Do not
match adjacent home directories, source checkouts, credentials, prompts, or
whole agent roots. Poo's cache claims are not treated as vendor documentation;
the accepted catalog metadata records their source and rebuild cost as review
guidance, never as deletion authorization.
