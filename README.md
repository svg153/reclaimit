# reclaimit — Developer disk cleanup CLI

[![Latest release](https://img.shields.io/github/v/release/svg153/reclaimit)](https://github.com/svg153/reclaimit/releases/latest)
[![Go version](https://img.shields.io/github/go-mod/go-version/svg153/reclaimit)](go.mod)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

![reclaimit terminal disk cleanup analyzer](assets/reclaimit-hero.svg)

`reclaimit` is a cross-platform Go CLI and terminal UI for developer disk
cleanup. It finds regenerable build artifacts and caches, groups them by
project, and lets you review them before deletion.

Traditional disk analyzers answer **“what is large?”**. `reclaimit` adds the developer context needed to answer **“what can I recreate if I delete it?”**.

![Animated reclaimit terminal demo showing read-only analysis, TUI review, and a cleanup dry run on a synthetic 20 MiB fixture](assets/reclaimit-demo.svg)

The demo uses generated files and makes no typical-savings claim. Its exact
fixture and commands are documented in [docs/demo.md](docs/demo.md).

## Install

Install the latest published release from the [GitHub Releases page](https://github.com/svg153/reclaimit/releases/latest), or use Homebrew when available. For a source install, use Go 1.25.12 or newer:

```bash
go install github.com/svg153/reclaimit/cmd/reclaimit@v0.9.0
```

Release archives include SHA-256 checksums; the installer verifies the checksum before writing a destination file.
Run `reclaimit doctor` after installing to check the local binary, runtime, and shell environment without scanning or modifying files.

## What it does

- Detects 17 cleanup categories for JavaScript, Python, Rust, frontend builds, Bun, pip, pipx, and macOS metadata.
- Groups candidates by Git repository or path depth instead of presenting one flat list.
- Produces plain-text, Markdown, or JSON reports with per-candidate safety notes,
  plus an interactive TUI.
- Requires explicit confirmation for cleanup and supports a non-destructive `--dry-run`.
- Revalidates identity, type, size, and modification snapshot, then uses a
  same-filesystem quarantine so changed data is preserved.
- Exports and imports versioned JSON selection manifests for repeatable,
  auditable dry runs; changed or missing candidates fail closed and are reported.
- Classifies agent worktrees and clones by git safety (`reclaimit classify`),
  separating review-only cached reachability from directories holding unpushed work.
- Ships as one Go binary for Linux, macOS, and Windows.

## Quick start

```bash
# Inspect a workspace in the terminal
reclaimit analyze --root "$HOME/code"

# Check the local installation before scanning
reclaimit doctor

# Export machine-readable scan metrics
reclaimit analyze --root "$HOME/code" --format json --out reclaimit-report.json

# Share aggregate results without exposing local paths
reclaimit analyze --root "$HOME/code" --format json --anonymous

# Compare two versioned reports without rescanning the filesystem
reclaimit diff before.json after.json

# Review candidates interactively
reclaimit tui --root "$HOME/code"

# Preview one category without deleting anything
reclaimit clean --root "$HOME/code" --include-category python-venv --dry-run

# Save a reviewed selection, then validate it later
reclaimit analyze --root "$HOME/code" --older-than 30d --export-selection selection.json
reclaimit clean --root "$HOME/code" --import-selection selection.json --dry-run

# Create an explicit cleanup plan, review it, then dry-run or apply it
reclaimit analyze --root "$HOME/code" --export-plan cleanup-plan.json
reclaimit clean --root "$HOME/code" --plan cleanup-plan.json --dry-run
reclaimit clean --root "$HOME/code" --plan cleanup-plan.json --yes

# Delete only after reviewing the same selection
reclaimit clean --root "$HOME/code" --include-category python-venv --yes
```

## SARIF output for CI

Generate a local SARIF 2.1.0 report with read-only `analyze`:

```sh
reclaimit analyze --root . --format sarif --out reclaimit.sarif
```

Only selected findings with representable paths under the scan root are included. URIs are relative; `--anonymous` omits locations. Findings are developer disk-hygiene notes, not security-vulnerability claims. ReclaimIt writes locally and never uploads.

This optional workflow uploads the report. Uploading is separate from ReclaimIt; the upload job alone gets `security-events: write`.

```yaml
name: ReclaimIt hygiene report
on:
  pull_request:
permissions:
  contents: read
jobs:
  sarif:
    runs-on: ubuntu-latest
    permissions:
      contents: read
      security-events: write
    steps:
      - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7
      - uses: actions/setup-go@b7ad1dad31e06c5925ef5d2fc7ad053ef454303e # v7
        with:
          go-version: "1.26.5"
      - run: go run ./cmd/reclaimit analyze --root "$GITHUB_WORKSPACE" --format sarif --out reclaimit.sarif
      - uses: github/codeql-action/upload-sarif@cdf488f595d80d6e07e03d4674febd5ab45fa938 # v4.37.9
        with:
          sarif_file: reclaimit.sarif
```

## Supported cleanup categories

| Ecosystem | Detected paths |
| --- | --- |
| JavaScript and frontend | `node_modules`, `dist`, `build`, `.next`, `.nuxt` |
| Python | `.venv`, `venv`, `__pycache__`, `*.pyc`, `*.pyo`, `.pytest_cache`, `.mypy_cache`, `.tox` |
| Python package tools | `.cache/pip`, `.local/pipx` |
| Rust | `target` |
| Bun | `.bun/install/cache` |
| Generic caches | `.cache` |
| macOS | `.DS_Store`, `.Spotlight-V100`, `.Trashes` |
| Go | `go/pkg/mod` (module cache) |
| Package manager caches | `AppData/Local/npm-cache`, `.npm/_cacache`, `.npm/_npx`, `.local/share/pnpm/store`, `Library/pnpm/store`, `AppData/Local/pnpm/store`, `.cache/uv`, `AppData/Local/uv/cache` |
| Browser automation | `.cache/ms-playwright`, `AppData/Local/ms-playwright`, `.cache/puppeteer` |
| pre-commit | `.cache/pre-commit` |
| VS Code | `Code/CachedExtensionVSIXs`, `Code - Insiders/CachedExtensionVSIXs`, `Code - OSS/CachedExtensionVSIXs` |
| AI agent artifacts | `.copilot/copilot-worktrees`, `.codex/worktrees`, `.copilot/session-state`, `.codex/sessions` |

Generic caches and pipx-managed environments can contain useful or costly-to-recreate data. `reclaimit` describes these candidates but leaves the decision to you.

### Regeneration behavior of evidence-based categories

Categories added from field evidence and their official regeneration paths:

| Category | Risk | Regeneration |
| --- | --- | --- |
| `npm-cache` | low | `npm cache verify`; packages re-download on the next install |
| `go-mod-cache` | low | `go clean -modcache`; modules re-download on the next build |
| `uv-cache` | low | `uv cache clean` |
| `playwright-browsers` | low | `npx playwright install` re-downloads the browsers you use |
| `puppeteer-cache` | low | the browser is downloaded again on the next launch |
| `pre-commit-cache` | low | hook environments are rebuilt on the next hook run (`pre-commit clean` forces it) |
| `pnpm-store` | review | prefer `pnpm store prune`; deleting the store is riskier because `node_modules` may be hard-linked into it |
| `vscode-vsix-cache` | review | extensions are downloaded again from the marketplace on demand |
| `agent-worktrees` | opt-in | none — may contain uncommitted work |
| `agent-session-state` | opt-in | none — may contain live session state |

`opt-in` categories are never scanned by any risk profile; they are considered
only when explicitly listed with `--include-category`.

## reclaimit vs ncdu, gdu, dust, and dua

[`ncdu`](https://dev.yorhel.nl/ncdu),
[`gdu`](https://github.com/dundee/gdu),
[`dust`](https://github.com/bootandy/dust), and
[`dua`](https://github.com/Byron/dua-cli) are general disk usage analyzers.
`reclaimit` is narrower: it recognizes developer artifacts and adds a guarded,
project-aware cleanup workflow. It is a companion for these tools, not a
drop-in replacement.

| Capability | reclaimit | General disk analyzer |
| --- | --- | --- |
| Primary signal | Regenerable artifact category | File and directory size |
| Project context | Git repository or path grouping | Filesystem hierarchy |
| Automation output | JSON, Markdown, plain text | Tool-dependent |
| Cleanup guard | Dry run plus pre-delete revalidation | Tool-dependent/manual selection |

The tools complement each other: use a general analyzer to understand the whole disk and `reclaimit` to review known developer cleanup candidates.

## Commands and important flags

| Command | Purpose |
| --- | --- |
| `analyze` | Scan and produce a report |
| `classify` | Classify git worktrees and clones by git safety |
| `tui` | Review results in an interactive terminal tree |
| `clean` | Preview or delete selected candidates |
| `doctor` | Check the local installation and runtime environment |

- `--root PATH`: directory to scan; defaults to the current directory.
- `--format plain|markdown|json`: report format. JSON candidates include
  `description` and `safety_note` fields for automation.
- `--group-mode repo|depth`: group by Git repository or path depth.
- `--max-depth N`: traversal limit; `0` means unlimited.
- `--workers N`: global scanner concurrency ceiling; defaults to `8`.
- `--include-category VALUE`: include one category; repeatable.
- `--exclude-category VALUE`: exclude one category; repeatable.
- `--exclude-group PATH`: exclude a path prefix; repeatable.
- `--exclude-path PATH`: exclude one exact candidate path; repeatable.
- `--ignore-file FILE`: read excluded paths from a file, one per line.
- `--older-than DURATION`: keep only candidates older than a duration such as `30d`.
- `--risk-profile conservative|balanced|expanded`: choose how broad candidate
  detection should be. `balanced` is the default and preserves the standard
  category set; `conservative` keeps only low-risk regenerable artifacts.
  Categories with the `opt-in` risk level are never included by any profile;
  they appear only when explicitly enabled with `--include-category`.
- `--export-selection FILE`: write a versioned JSON manifest of the reviewed selection.
- `--import-selection FILE`: validate a manifest; it never bypasses `--dry-run` or `--yes`.
- `--export-plan FILE`: write an explicit, owner-only cleanup plan containing the
  reviewed candidates and their identity snapshot.
- `--plan FILE`: validate a cleanup plan before `clean`; any root, traversal,
  category, type, size, or modification mismatch stops the operation.
- `--out FILE`: write the report to a file.
- `--dry-run`: run cleanup preflight without deleting.
- `--yes`: confirm destructive cleanup.
- `--anonymous`: redact root, path, group, mismatch, and cleanup recovery paths
  in generated reports.
- `--inactive-projects DURATION`: report projects with old relevant activity and
  regenerable artifacts as review-only findings.

`reclaimit diff BEFORE.json AFTER.json` compares selected bytes, category totals,
and candidate drift between two versioned JSON reports. Anonymous reports keep
aggregate comparisons, while path-level candidate changes are intentionally
omitted. JSON reports include `schema_version`; `diff` rejects missing or newer
schemas instead of guessing how to interpret them.

`--inactive-projects` is deliberately opt-in. It requires a recognized project
marker, old relevant marker or source activity, and at least one generated
artifact. Findings are reported separately with `review_only: true`; they are
never cleanup candidates and never enter selection manifests.

`reclaimit classify --root PATH` inspects git worktrees and clones under PATH
and reports each one with a verdict, path, and size. It is read-only: it never
deletes, moves, or modifies anything.

| Verdict | Meaning |
| --- | --- |
| `merged-safe` | `--verify-remote` confirmed HEAD is reachable from an advertised remote branch and local checks found no protected data |
| `cached-reachable-review` | HEAD is reachable from a local remote-tracking ref; the remote was not checked, so the ref may be stale |
| `unpushed-keep` | local commits exist on no verified remote branch, or HEAD has no reachable advertised remote branch |
| `orphan-review` | no valid git metadata; remaining data may be user work and its provenance is unknown |
| `unknown` | state cannot be verified (for example Git or remote verification failed); report only |

Classification checks each clone or linked worktree independently, including detached HEADs and worktrees that share repository metadata. Staged, unstaged, untracked, and ignored data prevent a safe verdict. Submodules and index entries that can hide local changes are also protected. Git errors or malformed evidence yield `unknown`. By default classification makes no network requests and reads local remote-tracking refs as cached evidence only. `--verify-remote` explicitly queries configured remotes with `git ls-remote` and checks commit ancestry locally; it does not fetch or update refs. A remote/authentication failure yields `unknown`, and transport error details are omitted from the report to avoid exposing credential-bearing URLs.

Migration: older versions emitted `merged-safe` from cached remote-tracking refs and `orphan-safe` when `.git` metadata was absent. Those verdicts did not prove current remote reachability or that remaining files were disposable. New classifications emit `cached-reachable-review` and `orphan-review` for those cases. The legacy `orphan-safe` Go constant remains for source compatibility but is never emitted. Consumers of JSON reports should treat the new verdicts as review-only and must not infer deletion safety from historical verdict values.

Classification is fail-closed: cached reachability, missing metadata, and anything
that cannot be verified are review-only and never reported as safe to delete. Accepts
`--format plain|json` (markdown is not supported), `--workers N`, and
`--out FILE`. Remote verification is opt-in with `--verify-remote`.

Run `reclaimit help analyze`, `reclaimit help classify`, `reclaimit help tui`, `reclaimit help clean`, or `reclaimit help doctor` for the complete help text.

## Safety model

`analyze`, `tui`, and `classify` are read-only. `clean` requires either `--dry-run` or `--yes`.

Each reported cleanup candidate includes a safety note that explains why the
matched artifact is reviewable, for example because it is a cache, build output,
or dependency directory that can be regenerated. Candidates also carry a
`risk_level`; use `--risk-profile conservative` to exclude categories that need
broader manual review. `opt-in` categories (see
[docs/category-safety-contract.md](docs/category-safety-contract.md) and
[docs/field-evidence-2026-11-25.md](docs/field-evidence-2026-11-25.md)), such as
AI agent worktrees and session state, are excluded from every profile and are
considered only when explicitly listed with `--include-category`.

Use `--anonymous` when sharing a report publicly. It preserves aggregate sizes,
category counts, risk levels, and safety notes, while replacing local roots,
groups, candidate paths, mismatch paths, and cleanup recovery paths with
`<redacted>`. Cleanup previews and TUI reproduction commands are also redacted.
Selection manifests remain operational and contain real paths, so do not share
them publicly.

Cleanup plans are also operational files and contain real paths. A plan is never
applied implicitly: `clean --plan FILE` still requires `--dry-run` or `--yes`,
and any mismatch stops the entire plan before deletion begins. Review the plan
and its dry-run output before using `--yes`.

Before deleting, `reclaimit` collapses nested selections and checks that each
path still exists and matches the type, identity, size, and modification
snapshot observed by the scan. It then atomically renames each verified item
into a private same-filesystem quarantine, checks it again, and only deletes the
quarantined object. Changed data is preserved and its recovery path is included
in plain-text, Markdown, and JSON cleanup results.

Deletion is still irreversible and cannot be transactional on a normal filesystem. Review the dry run, keep backups for valuable data, and avoid running cleanup against paths you do not understand.

## Agent skill

Install the portable ReclaimIt end-user skill manually for Copilot, Codex, Claude, or a compatible agent. It guides read-only inspection and reviewed cleanup plans; installing it does not install or run ReclaimIt. See [manual installation and removal](docs/user-skill-installation.md) and the [synthetic prompt evaluations](skills/reclaimit/evals.md).

## Build and contribute

```bash
git clone https://github.com/svg153/reclaimit.git
cd reclaimit

go test ./...
go test -race ./...
go vet ./...
go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.1.6 run ./...
go build -o ./bin/reclaimit ./cmd/reclaimit
```

The optional [Task](https://taskfile.dev/) shortcuts are documented in `Taskfile.yml`. See [CONTRIBUTING.md](CONTRIBUTING.md) for contribution guidelines and [docs/architecture.md](docs/architecture.md) for the design, scanner limits, and cleanup contract.

Performance measurements include their fixture, environment, raw command, and
interpretation limits in [docs/benchmarks.md](docs/benchmarks.md). Growth is
tracked without product telemetry in [docs/growth.md](docs/growth.md).

## Roadmap

- Expand cleanup categories only with explicit safety descriptions and tests.
- Keep behavioral coverage above 90% overall and in every production package
  and source file.
- Expand the documented selection-manifest workflow and add new safe categories with tests.
- Review release acquisition after 30 days and select new cleanup categories
  from opt-in, privacy-preserving evidence.

Focused pull requests, bug reports, category proposals, and documentation improvements are welcome.

## License

MIT — see [LICENSE](LICENSE).

[![CI](https://github.com/svg153/reclaimit/actions/workflows/ci.yml/badge.svg)](https://github.com/svg153/reclaimit/actions/workflows/ci.yml)

## Architecture

```mermaid
flowchart LR
  S[Sources] --> C[reclaimit collectors]
  C --> Q[Quality gates] --> R[Reports / PRs]
```
