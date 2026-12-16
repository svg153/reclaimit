// Package artifacts classifies git clones and worktrees created by coding
// agents so users can tell safe leftovers from directories holding the only
// copy of work. Classification is read-only: the package never deletes,
// moves, or modifies anything.
package artifacts

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

// Verdicts describe the safety state of a candidate directory. Anything that
// cannot be verified resolves to unpushed-keep or unknown, never to a safe
// verdict.
const (
	// VerdictMergedSafe means an explicit remote check confirmed HEAD is
	// reachable from an advertised remote branch and no protected local data exists.
	VerdictMergedSafe = "merged-safe"
	// VerdictUnpushedKeep means commits exist on no remote, or HEAD is
	// contained in no remote branch; this is the only copy of the work.
	VerdictUnpushedKeep = "unpushed-keep"
	// VerdictOrphanSafe means the directory has no valid git metadata: a
	// legacy verdict retained for source compatibility. It is no longer emitted
	// because missing metadata does not prove that the remaining data is safe.
	VerdictOrphanSafe = "orphan-safe"
	// VerdictOrphanReview means no valid git metadata was found; inspect data
	// manually because its provenance cannot be established.
	VerdictOrphanReview = "orphan-review"
	// VerdictCachedReachableReview means HEAD is reachable from a local remote-
	// tracking ref, but the ref may be stale because the remote was not checked.
	VerdictCachedReachableReview = "cached-reachable-review"
	// VerdictUnknown means the state cannot be verified (git failing, no
	// remote configured, no commits); report only.
	VerdictUnknown = "unknown"
)

var verdictOrder = []string{VerdictMergedSafe, VerdictUnpushedKeep, VerdictCachedReachableReview, VerdictOrphanReview, VerdictUnknown}

const defaultWorkers = 8

// Entry is one classified candidate directory.
type Entry struct {
	Path    string `json:"path"`
	Bytes   int64  `json:"bytes"`
	Verdict string `json:"verdict"`
	Reason  string `json:"reason"`
}

// VerdictSummary aggregates candidates per verdict.
type VerdictSummary struct {
	Verdict string `json:"verdict"`
	Count   int    `json:"count"`
	Bytes   int64  `json:"bytes"`
}

// Report is the result of classifying one target directory.
type Report struct {
	Root      string           `json:"root"`
	Entries   []Entry          `json:"entries"`
	Summaries []VerdictSummary `json:"summaries"`
}

// Options configure a classification run. Git defaults to the real git
// binary; tests inject a simulated runner. Workers bounds concurrent
// classification of direct children of Root.
type Options struct {
	Root         string
	Workers      int
	VerifyRemote bool
	Git          GitRunner
	MaxEntries   int64
}

// Classify scans the direct children of opts.Root and classifies each git
// clone or worktree candidate. A child without git metadata that contains no
// git artifacts below it is reported as orphan-review because its remaining
// data may be user work; a child that only contains nested artifacts is
// treated as a container and skipped in favor of its classified descendants.
func Classify(ctx context.Context, opts Options) (Report, error) {
	if err := ctx.Err(); err != nil {
		return Report{}, err
	}
	if opts.Git == nil {
		opts.Git = ExecGit
	}
	if opts.Workers <= 0 {
		opts.Workers = defaultWorkers
	}
	budget := newEntryBudget(opts.MaxEntries)
	rootInfo, err := os.Stat(opts.Root)
	if err != nil {
		return Report{}, fmt.Errorf("classify root: %w", err)
	}
	if !rootInfo.IsDir() {
		return Report{}, fmt.Errorf("%s is not a directory", opts.Root)
	}
	entries, err := budget.readDir(opts.Root)
	if err != nil {
		if errors.Is(err, ErrTraversalBudgetExceeded) { return Report{}, err }
		return Report{}, fmt.Errorf("reading classify root: %w", err)
	}

	var mu sync.Mutex
	classified := make([]Entry, 0, len(entries))
	var wg sync.WaitGroup
	limits := make(chan struct{}, opts.Workers)
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		if err := ctx.Err(); err != nil {
			break
		}
		wg.Add(1)
		path := filepath.Join(opts.Root, entry.Name())
		go func() {
			defer wg.Done()
			limits <- struct{}{}
			defer func() { <-limits }()
			found := scanDir(ctx, opts.Git, path, opts.VerifyRemote, budget)
			mu.Lock()
			defer mu.Unlock()
			classified = append(classified, found...)
		}()
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return Report{}, err
	}
	if budget.exceeded { return Report{}, ErrTraversalBudgetExceeded }

	sort.Slice(classified, func(i, j int) bool { return classified[i].Path < classified[j].Path })
	return Report{Root: opts.Root, Entries: classified, Summaries: summarize(classified)}, nil
}

// scanDir classifies dir itself when it carries git metadata, otherwise it
// descends into dir's children and reports it as an orphan when no artifact
// is found below it.
func scanDir(ctx context.Context, git GitRunner, dir string, verifyRemote bool, budget *entryBudget) []Entry {
	switch gitMetadataKind(dir) {
	case metadataDangling:
		return []Entry{orphanEntryWithBudget(dir, danglingReason(dir), budget)}
	case metadataRepo, metadataWorktree:
		return []Entry{classifyRepoWithBudget(ctx, git, dir, verifyRemote, budget)}
	}

	entries, err := budget.readDir(dir)
	if err != nil {
		if errors.Is(err, ErrTraversalBudgetExceeded) { return nil }
		return []Entry{{Path: dir, Verdict: VerdictUnknown, Reason: fmt.Sprintf("unreadable directory: %v", err)}}
	}
	found := make([]Entry, 0, len(entries))
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return found
		}
		if !entry.IsDir() {
			continue
		}
		found = append(found, scanDir(ctx, git, filepath.Join(dir, entry.Name()), verifyRemote, budget)...)
	}
	if len(found) == 0 {
		return []Entry{orphanEntryWithBudget(dir, "no git metadata found; leftover of a pruned worktree or deleted clone", budget)}
	}
	return found
}

type metadataKind int

const (
	metadataNone metadataKind = iota
	metadataRepo
	metadataWorktree
	metadataDangling
)

// gitMetadataKind inspects the .git marker of a candidate directory.
func gitMetadataKind(path string) metadataKind {
	info, err := os.Stat(filepath.Join(path, ".git"))
	if err != nil {
		return metadataNone
	}
	if info.IsDir() {
		return metadataRepo
	}
	if !info.Mode().IsRegular() {
		return metadataNone
	}
	target, ok := worktreeGitdir(path)
	if !ok {
		return metadataDangling
	}
	if _, err := os.Lstat(target); err != nil {
		return metadataDangling
	}
	return metadataWorktree
}

// worktreeGitdir resolves the gitdir: pointer stored in a worktree's .git
// file. It reports false when the file is malformed.
func worktreeGitdir(path string) (string, bool) {
	data, err := os.ReadFile(filepath.Join(path, ".git"))
	if err != nil {
		return "", false
	}
	content := strings.TrimSpace(string(data))
	const prefix = "gitdir:"
	if !strings.HasPrefix(content, prefix) {
		return "", false
	}
	target := strings.TrimSpace(strings.TrimPrefix(content, prefix))
	if target == "" {
		return "", false
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(path, target)
	}
	return filepath.Clean(target), true
}

func danglingReason(path string) string {
	if target, ok := worktreeGitdir(path); ok {
		return fmt.Sprintf("worktree git metadata no longer exists at %s", target)
	}
	return "unreadable or malformed .git pointer file"
}

func orphanEntry(path, reason string) Entry {
	return orphanEntryWithBudget(path, reason, newEntryBudget(defaultMaxEntries))
}

func orphanEntryWithBudget(path, reason string, budget *entryBudget) Entry {
	size, _ := dirSizeWithBudget(path, budget)
	return Entry{Path: path, Bytes: size, Verdict: VerdictOrphanReview, Reason: reason}
}

// classifyRepo decides the git-based verdict of a directory with valid git
// metadata.
func classifyRepo(ctx context.Context, git GitRunner, path string) Entry {
	return classifyRepoWithOptions(ctx, git, path, false)
}

func classifyRepoWithOptions(ctx context.Context, git GitRunner, path string, verifyRemote bool) Entry {
	return classifyRepoWithBudget(ctx, git, path, verifyRemote, newEntryBudget(defaultMaxEntries))
}

func classifyRepoWithBudget(ctx context.Context, git GitRunner, path string, verifyRemote bool, budget *entryBudget) Entry {
	bytes, _ := dirSizeWithBudget(path, budget)
	entry := Entry{Path: path, Bytes: bytes}

	remotes, err := git(ctx, path, "remote")
	if err != nil {
		entry.Verdict = VerdictUnknown
		entry.Reason = fmt.Sprintf("git remote listing failed: %v", err)
		return entry
	}
	if strings.TrimSpace(remotes) == "" {
		entry.Verdict = VerdictUnknown
		entry.Reason = "no remote configured; work cannot be verified against a remote"
		return entry
	}

	head, err := git(ctx, path, "rev-parse", "HEAD")
	if err != nil {
		entry.Verdict = VerdictUnknown
		entry.Reason = fmt.Sprintf("git rev-parse HEAD failed; the repository may have no commits: %v", err)
		return entry
	}
	head = strings.TrimSpace(head)

	unpushed, err := git(ctx, path, "log", "--branches", "--not", "--remotes", "--format=%H")
	if err != nil {
		entry.Verdict = VerdictUnknown
		entry.Reason = fmt.Sprintf("git unpushed-commit check failed: %v", err)
		return entry
	}
	if strings.TrimSpace(unpushed) != "" {
		entry.Verdict = VerdictUnpushedKeep
		entry.Reason = "local branches contain commits that exist on no remote"
		return entry
	}

	contains, err := git(ctx, path, "branch", "-r", "--contains", head)
	if err != nil {
		entry.Verdict = VerdictUnknown
		entry.Reason = fmt.Sprintf("git remote-branch containment check failed: %v", err)
		return entry
	}
	branch := firstRemoteBranch(contains)
	headRef, err := git(ctx, path, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		entry.Verdict = VerdictUnknown
		entry.Reason = fmt.Sprintf("git HEAD state check failed: %v", err)
		return entry
	}
	detached := strings.TrimSpace(headRef) == "HEAD"
	if verifyRemote {
		verifiedBranch, verified, verifyErr := verifyRemoteContainsHead(ctx, git, path, remotes, head)
		if verifyErr != nil {
			entry.Verdict = VerdictUnknown
			entry.Reason = "explicit remote verification failed; remote state is unknown"
			return entry
		}
		if !verified {
			entry.Verdict = VerdictUnpushedKeep
			entry.Reason = fmt.Sprintf("%sHEAD %s is not reachable from an advertised remote branch", detachedPrefix(detached), shortSHA(head))
			return entry
		}
		branch = verifiedBranch
	} else if branch == "" {
		entry.Verdict = VerdictUnpushedKeep
		entry.Reason = fmt.Sprintf("%sHEAD %s is contained in no cached remote-tracking branch; remote state was not checked", detachedPrefix(detached), shortSHA(head))
		return entry
	}
	evidence, err := inspectWorktree(ctx, git, path)
	if err != nil {
		entry.Verdict = VerdictUnknown
		entry.Reason = fmt.Sprintf("local worktree verification failed: %v", err)
		return entry
	}
	if evidence != worktreeClean {
		entry.Verdict = VerdictUnknown
		entry.Reason = string(evidence)
		return entry
	}
	if !verifyRemote {
		entry.Verdict = VerdictCachedReachableReview
		entry.Reason = fmt.Sprintf("%sHEAD %s is contained in cached remote-tracking ref %s; remote state was not checked; local worktree is clean", detachedPrefix(detached), shortSHA(head), branch)
		return entry
	}
	entry.Verdict = VerdictMergedSafe
	entry.Reason = fmt.Sprintf("%sHEAD %s is reachable from an explicitly verified remote branch %s; local worktree is clean", detachedPrefix(detached), shortSHA(head), branch)
	return entry
}

func detachedPrefix(detached bool) string {
	if detached {
		return "detached HEAD; "
	}
	return ""
}

// verifyRemoteContainsHead performs an opt-in, read-only remote query. It uses
// advertised branch tips and local ancestry checks; it never fetches or updates
// refs. Errors are returned without their text so URLs and credential-bearing
// transport details cannot escape into a report.
func verifyRemoteContainsHead(ctx context.Context, git GitRunner, path, remotes, head string) (string, bool, error) {
	for _, remote := range strings.Fields(remotes) {
		output, err := git(ctx, path, "ls-remote", "--heads", "--", remote)
		if err != nil {
			return "", false, errors.New("remote query failed")
		}
		for _, line := range strings.Split(output, "\n") {
			fields := strings.Fields(line)
			if len(fields) != 2 {
				continue
			}
			mergeBase, err := git(ctx, path, "merge-base", "--", head, fields[0])
			if err != nil {
				return "", false, errors.New("local ancestry check failed")
			}
			if strings.TrimSpace(mergeBase) == head {
				return remote + "/" + strings.TrimPrefix(fields[1], "refs/heads/"), true, nil
			}
		}
	}
	return "", false, nil
}

// firstRemoteBranch extracts a branch name from "git branch -r --contains"
// output such as "  origin/main" or "  origin/HEAD -> origin/main".
func firstRemoteBranch(output string) string {
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		if len(fields) > 1 && fields[1] == "->" {
			continue
		}
		return fields[0]
	}
	return ""
}

func shortSHA(sha string) string {
	if len(sha) > 12 {
		return sha[:12]
	}
	return sha
}

func summarize(entries []Entry) []VerdictSummary {
	summaries := make([]VerdictSummary, 0, len(verdictOrder))
	for _, verdict := range verdictOrder {
		summary := VerdictSummary{Verdict: verdict}
		for _, entry := range entries {
			if entry.Verdict == verdict {
				summary.Count++
				summary.Bytes += entry.Bytes
			}
		}
		summaries = append(summaries, summary)
	}
	return summaries
}
