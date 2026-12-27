# Category safety contract

This document defines the evidence and risk rules used before adding or widening a cleanup category. It is intentionally conservative: a large directory is not proof that it is safe to delete.

## Contract

Every category must document:

| Field | Requirement |
| --- | --- |
| Matcher | Exact path or filename rule; avoid a broad basename unless evidence is available. |
| Evidence | Project or tool marker that makes regeneration plausible. |
| Risk | low, review, or opt-in. |
| Regeneration | The command or tool operation that recreates the data, when known. |
| Never delete | User data, source files, credentials, lockfiles, or tool state that is not disposable. |
| Fixtures | Positive and negative examples on supported operating systems. |

## Versioned rule catalog

The built-in catalog is compiled into reclaimit as typed rule data and has a
version independent of the JSON report schema. Rules describe exact artifact
names, exact OS paths or path suffixes, evidence markers, Git tracking and
ignore requirements, regeneration cost, risk, regeneration guidance, and
provenance. Matchers are literal; glob patterns and executable providers are
not part of the schema. Rule validation rejects malformed or duplicate IDs,
unsafe names and paths, unsupported glob matchers, invalid metadata, and any
risk value below the immutable safety floor.

Evidence may also require one or more exact parent-file extensions (for
example, a variable-named `.csproj`). This checks regular files in a project
ancestor and does not permit glob syntax. Evidence requirements remain
additive to Git tracking and ignored-path checks.

Existing category IDs and their supported fixtures remain stable during
migration. Catalog version is included in JSON reports and reviewable cleanup
plans. Cleanup plan schema version 3 records the catalog and policy versions
plus the policy fingerprint; earlier plans are rejected and must be regenerated
from a fresh scan. Reports record the policy version and fingerprint. Selection
manifests retain their own schema and include per-candidate policy identity;
they are revalidated against the current scan before use. Regeneration guidance
is descriptive metadata and is never run by reclaimit.

Built-in catalog version 2 records the R04 ecosystem-policy additions and R05
agent-path rules. Cleanup plans carrying catalog version 1 are rejected; scan
and export a fresh plan before cleanup.

### Risk levels

- low: an exact, tool-owned disposable cache with strong evidence. It can appear in normal analysis.
- review: regenerable output that can be expensive or surprising to recreate. It appears with an explanation and remains subject to review.
- opt-in: broad or ambiguous matches. It is excluded from normal cleanup unless the user explicitly enables the category.

Risk is a product-safety decision, not a size threshold. The CLI must never infer safety from bytes alone.

### Typed policy evaluation

Policy evaluation keeps risk (`low`, `review`, `opt-in`, `protected`), activity
(`active`, `inactive`), regeneration cost (`low`, `medium`, `high`), and the
legacy risk profile as separate typed inputs. Unknown or invalid values fail
closed: they remain kept and review-only, and never become inactive or
automatically eligible. The compatibility mapping retains the existing
conservative, balanced, and expanded profile meanings. Protected resources and
the explicit hard-deny floor cannot be admitted by a profile or explicit
selection. A positive policy decision only describes report eligibility; it
does not authorize deletion or replace later user approval.

### Local rule packs, explanations, and privacy

Rule packs are loaded only when selected with `--rules-file`; `rules list` shows the effective catalog, and `rules explain PATH` reports matching and evidence decisions. Both commands inspect only local filesystem and Git state and never fetch rules or execute guidance. With `--anonymous`, paths and custom rule identifiers, matchers, evidence, and descriptive metadata are redacted before plain or JSON output is serialized. Errors from pack loading, explanation, and output writing use generic messages without local paths. `rules validate --anonymous` fails closed.

## Current migration rule

Existing category keys are part of the report and CLI contract. New evidence checks must not silently reinterpret an existing key. When behavior changes, document the migration and add fixtures for both:

1. a supported project with the expected marker and disposable artifact;
2. an unrelated directory with the same basename and no marker.

Basename categories for `target`, `build`, and `dist` require a recognized project manifest in the containing project tree. Generic `.cache` remains review only. Unknown or absent evidence excludes the directory from candidates. Until a category has evidence-driven matching, it remains review or opt-in.

## Local project controls

`--project-policy FILE` explicitly loads a local JSON file for `analyze`, `clean`, or `tui`; there is no environment-variable lookup or implicit policy discovery. Version 1 accepts project entries with a root-relative `path` and a `mode` of `keep` or `review`. Each path must resolve to a recognized project inside the scan root. Unknown fields or versions, malformed paths, unresolved paths, and duplicate canonical paths fail closed.

`keep` holds the project's generated candidates out of selection. `review` keeps candidates visible in reports as report-only, but excludes them from selection and cleanup plans. Neither mode can bypass the immutable hard-deny floor, risk-profile restrictions, or explicit opt-in requirement. The policy's canonical contents are included in the report and cleanup-plan fingerprint; changing the file invalidates an earlier plan. Existing users migrate by creating a local version 1 file and passing `--project-policy` explicitly.

## BDD scenarios

### Recognized project artifact

Given a directory containing Cargo.toml and target/
When reclaimit analyzes its parent
Then target/ is classified as a Rust build artifact
And the report explains that it can be regenerated by Cargo.

R04 additions are deliberately narrow: Maven `target` requires `pom.xml`; .NET
`bin`/`obj` requires a project or solution file; CMake admits only `CMakeFiles`
metadata beside `CMakeCache.txt`; Terraform admits only `.terraform/providers`
when Terraform source and `.terraform.lock.hcl` are present. The existing
`js-build` classification for `build` remains stable. Terraform module source,
state, backend metadata, and whole build directories are not candidates.

Agent worktree and session roots are exact-path, opt-in categories. Balanced
analysis excludes them by default; the `classify` command remains a separate,
read-only Git-state check. Session history, prompts, credentials, databases,
and workspace storage are user data. Versioned agent installations are not
cleanup candidates until a read-only inventory can resolve and keep the active
pointer. The inventory is informational and never authorizes deletion; only an
explicit symlink to one direct version directory identifies the active target.
Missing, dangling, unsupported, out-of-root, or ambiguous pointers keep every
version review-only.

### Generic artifact name without project evidence

Given a directory named `target`, `build`, or `dist` without a supported project manifest in its parent tree
When reclaimit analyzes its parent
Then it is not emitted as a cleanup candidate.

Given a Rust project with `Cargo.toml` and `target/`
When reclaimit analyzes the project
Then `target/` remains a Rust build candidate.

### Unrelated directory

Given $HOME/build/ without supported project evidence
When reclaimit analyzes $HOME
Then the directory is not a default cleanup candidate.

### Broad cache

Given a project-local .cache/ with no recognized tool marker
When reclaimit analyzes the project
Then the category follows its documented risk level
And cleanup requires the normal review and confirmation flow.

## Implementation checklist

Before merging a category change:

- add the matcher and risk metadata;
- add positive and negative fixtures;
- verify nested-candidate de-duplication and repository grouping;
- document regeneration cost and exclusions;
- keep every production source file above 90% coverage;
- do not add telemetry or treat size as evidence.

For broad generated directory names, a recognized project manifest is necessary but does not override repository evidence. If Git tracks files below a proposed artifact directory, or the directory is excluded by Git ignore rules, analysis omits it. If Git metadata is present but its state cannot be verified, analysis fails closed and omits the candidate.

## Cleanup admission

Cleanup revalidates the scan root and candidate relationship immediately before quarantine. Candidates equal to or outside the scan root, candidates with symbolic-link or reparse-point ancestors, and paths inside `.git`, `.hg`, or `.svn` metadata are skipped. Project markers and Git tracking/ignore state for evidence-based categories are checked again before the candidate is detached. Selection manifests and cleanup plans are compared against a fresh scan, and cleanup repeats admission after import before mutation. If Git or filesystem state cannot be verified, cleanup keeps the data.

Cleanup also rechecks project process activity after filesystem preflight and immediately before quarantine. Only an explicit `inactive` result permits cleanup. Active or recent activity, unknown or ambiguous context, inaccessible proc entries, unsupported platforms, invalid adapter states, and adapter errors keep the candidate. The Linux adapter reads `/proc/<pid>/comm` and resolved `cwd` only; it never reads command arguments or environments, requests privileges, or terminates processes. A process is associated only when its resolved working directory is within the candidate's verified project root. If no active process can be verified, the result remains unknown rather than assuming inactivity. Windows and macOS currently use an explicit unsupported fallback, so cleanup keeps candidates there until a reliable read-only adapter exists. Reports and logs include only generic activity states and reasons, not process names, arguments, or working directories.

## Adversarial regression matrix

The cross-platform CI job runs selected safety tests in the root package
(reviewed plans), `internal/artifacts` (Git provenance), and `internal/scanner`
(candidate admission and quarantine) on Linux, Windows, and macOS. Git fixtures
use local temporary bare repositories and make no network requests. The
following cases define the regression contract:

| Invariant | Regression fixture |
| --- | --- |
| Dirty, staged, untracked, ignored, or nested Git data is never called safe | `TestClassifyPushedWithLocalData` |
| Missing, malformed, or dangling `.git` metadata remains review-only; stale remote refs do not imply live verification | `TestClassify`, `TestClassifyStaleRemoteTrackingRefIsReviewOnly` |
| Tracked or ignored generated directories and generic names without project evidence remain protected | `TestAnalyzeExcludesTrackedAndIgnoredGenericDirectories`, `TestCleanRevalidatesTrackedAndIgnoredGenericArtifacts` |
| Symlink/junction ancestors and paths outside the scan root are rejected | `TestCleanRejectsCandidateBehindSymlinkedParent`, `TestCleanRejectsCandidateOutsideScanRoot`, `TestCleanSkipsSymbolicLinks` |
| Imported plans and selections are compared with current candidate state | `TestSelectionManifestImportReportsChangedCandidate`, `TestCleanupPlanCLIRequiresReviewAndFailsClosed`, `TestCleanupPlanRoundTripAndValidation` |
| Permission failures are reported or skipped without changing protected data | `TestAnalyzeSkipsPermissionDeniedDir`, `TestDryRunPermissionError`, `TestCleanPermissionDeniedRenameFailsClosed`, `TestQuarantineRejectsUnsafePathAndReportsVerificationFailures` |
| Replacement, identity, or content changes at the preflight/quarantine boundary preserve data | `TestCleanQuarantinesReplacementInsteadOfDeletingIt`, `TestCleanPreservesCandidateChangedInsideQuarantine`, `TestQuarantineSkipsChangedIdentityAndSize` |

Permission and link tests report explicit skip reasons when host privileges or
filesystem capabilities prevent a fixture. The Windows suite uses a directory
junction for parent-link coverage. CI output must be reviewed for those skips;
they do not count as evidence that the unsupported platform case passed.
