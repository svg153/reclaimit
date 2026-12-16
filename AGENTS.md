# Code Review Rules — reclaimit (Go CLI)

## Go

- Use `var` for package-level vars, `:=` for local
- Prefer `errors.Is`/`errors.As` over raw comparison
- Prefer specific types; use `any` when it is the appropriate generic constraint
- Keep functions cohesive and split them when it improves the API or testability
- Exported names: short, clear, no abbreviations (except standard: ID, URL, API)
- Errors should be wrapped with `fmt.Errorf("...: %w", err)`
- `init()` functions discouraged — use explicit setup

## Testing

- Table-driven tests preferred over single-test functions
- Test names: `TestFunctionName/TestCaseDescription`
- Use `t.TempDir()` and simulation adapters for filesystem and terminal tests
- Coverage floor: 90% overall and in every production package with executable behavior
- **Per-file coverage**: The coverage gate also enforces 90% for each individual source file, not just packages
- Error-path testing: Use `selectiveFailWriter` pattern to cover post-flush write errors (see `internal/artifacts/render_error_test.go`)
- Tabwriter: Error checks on `Fprintln`/`Fprintf` to `tabwriter` are unreachable because tabwriter buffers and only flushes at the end

## CLI

- Use `flag` or `cobra` consistently
- `--help` should be clear and actionable
- Exit codes: 0 = success, 1 = error
- Never panic in production code — return errors

## File Structure

- `cmd/reclaimit/main.go` — entrypoint only
- `internal/` — all business logic
- `*_test.go` — co-located with source files
- Keep packages focused: one responsibility per package

## Windows Development Notes

### CRLF/gofmt Issues

With `core.autocrlf=true` on Windows, Go files may be checked out with CRLF line endings, causing persistent gofmt failures in CI:

- **Symptom**: `gofmt -l` reports nearly every file as "File is not properly formatted"
- **Fix**: Convert files to LF and run `gofmt -w` on all of them
- **Prevention**: Add `*.go text eol=lf` to `.gitattributes` or use `git config core.autocrlf input` locally

### Pre-existing Windows Test Failures

These tests may fail on Windows but are NOT regressions from new code:

- `TestRunAnalyzeOlderThanFiltersCandidates` — path-related timing issues
- `TestParseConfigRootAbsPath` — Windows path parsing
- `TestJoinPath` — Windows path separator differences
- `internal/test` tests — curl 404 when downloading release assets

Verify with `git stash` if in doubt whether a failure is pre-existing.

## Git-Aware Artifact Classification

The `internal/artifacts` package classifies worktrees/clones by their git state to determine safe deletion:

### Safety Rules

**NEVER delete** if any of these conditions are true:
- Clone has unpushed commits (`git log --branches --not --remotes`)
- HEAD is not contained in a remotely verified branch
- Git verification fails (no remote, git command error)
- Remote-tracking refs are only cached evidence; do not treat them as current remote state
- `.git` metadata is missing, malformed, or dangling while user files remain

**Safe to delete** when:
- **merged-safe**: explicit remote verification confirms HEAD is reachable from an advertised remote branch (e.g., `origin/main`) and local checks find no protected data
- **unknown**: Cannot verify git state — report but do not delete

Cached remote reachability and missing git metadata are review-only. Default
classification must not use the network; `--verify-remote` is an explicit,
read-only query. No metadata never proves remaining data is disposable.

### Testing Patterns

Git fixture setup requires careful initialization:

```go
// Create a parent repo with remote
git.InitRepo(t.TempDir())
git.CreateRemote(t.TempDir(), "origin")
git.Commit(t.TempDir(), "initial")
git.Push(t.TempDir(), "origin", "main")

// Create worktree/clone
git.CreateWorktree(parentDir, worktreePath, "feature-branch")
git.Commit(worktreePath, "feature work")
git.Push(worktreePath, "origin", "feature-branch") // Candidate for merged-safe only when Classify uses VerifyRemote: true
```

### Key Functions

- `Classify(path)` — Returns `MergedSafe` only after explicit remote verification; default cached reachability and missing metadata remain review-only
- `git branch -r --contains <head>` — Check if HEAD is in remote branches
- `git log --branches --not --remotes` — Check for unpushed commits
