package scanner

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/svg153/reclaimit/internal/history"
	"github.com/svg153/reclaimit/internal/process"
)

func TestHistoryItemIndexFindsExactPathAndReportsMissing(t *testing.T) {
	items := []history.Item{
		{ID: "first", Path: "/workspace/first"},
		{ID: "second", Path: "/workspace/second"},
	}
	if got := historyItemIndex(items, "/workspace/second"); got != 1 {
		t.Fatalf("historyItemIndex() = %d, want 1", got)
	}
	if got := historyItemIndex(items, "/workspace/missing"); got != -1 {
		t.Fatalf("historyItemIndex() for missing path = %d, want -1", got)
	}
}

func inactiveCleanOptions(options CleanOptions) CleanOptions {
	if options.ProcessAdapter == nil {
		options.ProcessAdapter = fixedProcessAdapter{evidence: process.Evidence{State: process.StateInactive}}
	}
	return options
}

func verifiedInactiveCandidate(item verifiedCandidate) verifiedCandidate {
	if item.root == "" {
		item.root = item.candidate.root
	}
	if item.root == "" {
		item.root = filepath.Dir(item.candidate.Path)
	}
	if item.processRoot == "" {
		item.processRoot = item.candidate.Group
	}
	if item.processRoot == "" {
		item.processRoot = item.root
	}
	item.processAdapter = fixedProcessAdapter{evidence: process.Evidence{State: process.StateInactive}}
	return item
}

func TestCleanDeletesCustomCandidateFromFreshRulePackScan(t *testing.T) {
	root, _, path, catalog, candidates := customCleanCandidate(t)
	if len(candidates) != 1 || candidates[0].CategoryKey != "custom-generated" {
		t.Fatalf("custom clean analysis candidates = %+v", candidates)
	}
	result, err := CleanWithOptions(candidates, inactiveCleanOptions(CleanOptions{Root: root, Catalog: catalog}))
	if err != nil {
		t.Fatalf("CleanWithOptions returned error: %v", err)
	}
	if result.DeletedCandidates != 1 {
		t.Fatalf("deleted candidates = %d, want 1; result=%+v", result.DeletedCandidates, result)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("fresh custom candidate was not deleted, stat error=%v", err)
	}
}

func TestCleanRejectsChangedCustomRulePolicy(t *testing.T) {
	root, _, path, catalog, candidates := customCleanCandidate(t)
	changed := cloneRuleCatalog(catalog)
	for i := range changed.Rules {
		if changed.Rules[i].ID == "custom-generated" {
			changed.Rules[i].Description = "Changed after review."
		}
	}
	result, err := CleanWithOptions(candidates, inactiveCleanOptions(CleanOptions{Root: root, Catalog: changed}))
	if err != nil {
		t.Fatalf("CleanWithOptions returned error: %v", err)
	}
	if result.DeletedCandidates != 0 || result.SkippedCandidates != 1 {
		t.Fatalf("changed policy should be rejected: %+v", result)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("policy-changed candidate data was removed: %v", err)
	}
}

func TestCleanKeepsDataWhenPolicyFingerprintChanged(t *testing.T) {
	root, _, path, catalog, candidates := customCleanCandidate(t)
	candidates[0].policySnapshot = "stale-policy"
	result, err := CleanWithOptions(candidates, inactiveCleanOptions(CleanOptions{Root: root, Catalog: catalog}))
	if err != nil {
		t.Fatal(err)
	}
	if result.DeletedCandidates != 0 || result.SkippedCandidates != 1 {
		t.Fatalf("stale policy was not rejected before cleanup: %+v", result)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("policy mismatch removed candidate data: %v", err)
	}
}

func TestCleanRechecksProcessActivityAndKeepsUnverifiedCandidates(t *testing.T) {
	for _, test := range []struct {
		name     string
		evidence process.Evidence
		err      error
		outside  bool
	}{
		{
			name: "active build",
			evidence: process.Evidence{
				State:   process.StateActive,
				Matches: []process.ProcessContext{{Tool: process.ToolGo}},
			},
		},
		{name: "unknown activity", evidence: process.Evidence{State: process.StateUnknown}},
		{name: "adapter error", err: errors.New("private process context")},
		{name: "project outside scan root", evidence: process.Evidence{State: process.StateInactive}, outside: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			root, project, path, catalog, candidates := customCleanCandidate(t)
			if test.outside {
				candidates[0].Group = filepath.Dir(root)
			}
			if test.evidence.State == process.StateActive {
				test.evidence.Matches[0].WorkingDirectory = project
			}
			result, err := CleanWithOptions(candidates, CleanOptions{
				Root: root, Catalog: catalog,
				ProcessAdapter: fixedProcessAdapter{evidence: test.evidence, err: test.err},
			})
			if err != nil {
				t.Fatalf("CleanWithOptions returned error: %v", err)
			}
			if result.DeletedCandidates != 0 || result.SkippedCandidates != 1 {
				t.Fatalf("unsafe activity was not skipped: %+v", result)
			}
			if _, err := os.Stat(path); err != nil {
				t.Fatalf("unverified project candidate was removed: %v", err)
			}
			if strings.Contains(result.Issues[0].Reason, "private process context") {
				t.Fatalf("adapter error leaked into clean result: %+v", result.Issues[0])
			}
		})
	}
}

type cancelAfterProcessAdapter struct{ cancel context.CancelFunc }

func (adapter cancelAfterProcessAdapter) Inspect(context.Context, string) (process.Evidence, error) {
	adapter.cancel()
	return process.Evidence{State: process.StateInactive}, nil
}

func TestCleanStopsWhenProcessRecheckIsCanceled(t *testing.T) {
	root, _, path, catalog, candidates := customCleanCandidate(t)
	ctx, cancel := context.WithCancel(context.Background())
	directory := filepath.Join(t.TempDir(), "history")
	result, err := CleanWithContext(ctx, candidates, CleanOptions{
		Root: root, Catalog: catalog, HistoryDirectory: directory, ProcessAdapter: cancelAfterProcessAdapter{cancel: cancel},
	})
	if !errors.Is(err, context.Canceled) || result.DeletedCandidates != 0 {
		t.Fatalf("canceled activity recheck = (%+v, %v), want no deletion and cancellation", result, err)
	}
	operation, historyErr := (history.Store{Directory: directory}).Load(result.OperationID)
	if historyErr != nil || operation.Status != history.StatusInterrupted {
		t.Fatalf("canceled cleanup history = %+v, %v", operation, historyErr)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("canceled process recheck removed candidate data: %v", err)
	}
}

func TestSelectionManifestRejectsChangedCustomRulePolicy(t *testing.T) {
	root, _, _, catalog, candidates := customCleanCandidate(t)
	manifest, err := NewSelectionManifest(root, candidates, SelectionExclusions{})
	if err != nil {
		t.Fatal(err)
	}
	changed := cloneRuleCatalog(catalog)
	for i := range changed.Rules {
		if changed.Rules[i].ID == "custom-generated" {
			changed.Rules[i].Description = "Changed after review."
		}
	}
	report, err := AnalyzeWithOptions("clean", AnalyzeOptions{
		Root: root, GroupMode: "depth", GroupDepth: 1, TopFiles: 10, TopGroups: 10,
		TopEntries: 10, MinCandidateSize: 1, Catalog: changed,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	selected, mismatches, err := ValidateSelectionManifest(manifest, root, report.Candidates)
	if err != nil {
		t.Fatal(err)
	}
	if len(selected) != 0 || len(mismatches) != 1 || mismatches[0].Status != "changed" {
		t.Fatalf("changed custom policy was not rejected by manifest validation: selected=%+v mismatches=%+v", selected, mismatches)
	}
}

func TestCleanRejectsChangedCustomRuleEvidence(t *testing.T) {
	for _, test := range []struct {
		name   string
		mutate func(t *testing.T, repo, path string)
	}{
		{name: "tracked", mutate: func(t *testing.T, repo, path string) {
			gitRun(t, repo, "add", "generated-data")
		}},
		{name: "ignored", mutate: func(t *testing.T, repo, path string) {
			mustWriteFile(t, filepath.Join(repo, ".gitignore"), "generated-data/\n")
		}},
		{name: "unknown Git state", mutate: func(t *testing.T, repo, path string) {
			if err := os.RemoveAll(filepath.Join(repo, ".git")); err != nil {
				t.Fatal(err)
			}
			mustWriteFile(t, filepath.Join(repo, ".git"), "not valid git metadata")
		}},
		{name: "missing project marker", mutate: func(t *testing.T, repo, path string) {
			if err := os.Remove(filepath.Join(repo, "go.mod")); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			root, repo, path, catalog, candidates := customCleanCandidate(t)
			test.mutate(t, repo, path)
			result, err := CleanWithOptions(candidates, inactiveCleanOptions(CleanOptions{Root: root, Catalog: catalog}))
			if err != nil {
				t.Fatalf("CleanWithOptions returned error: %v", err)
			}
			if result.DeletedCandidates != 0 || result.SkippedCandidates != 1 {
				t.Fatalf("changed evidence should be rejected: %+v", result)
			}
			if _, err := os.Stat(path); err != nil {
				t.Fatalf("evidence-changed candidate data was removed: %v", err)
			}
		})
	}
}

func TestCleanHonorsCanceledContextDuringCustomEvidenceCheck(t *testing.T) {
	root, _, path, catalog, candidates := customCleanCandidate(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	result, err := CleanWithContext(ctx, candidates, inactiveCleanOptions(CleanOptions{Root: root, Catalog: catalog}))
	if err == nil || result.DeletedCandidates != 0 {
		t.Fatalf("canceled custom clean = (%+v, %v), want no deletion and cancellation error", result, err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("canceled clean removed candidate data: %v", err)
	}
}

func customCleanCandidate(t *testing.T) (root, repo, path string, catalog RuleCatalog, candidates []Candidate) {
	t.Helper()
	root = t.TempDir()
	repo = filepath.Join(root, "project")
	mustMkdir(t, filepath.Join(repo, ".git"))
	gitRun(t, repo, "init")
	mustWriteFile(t, filepath.Join(repo, "go.mod"), "module fixture\n")
	path = filepath.Join(repo, "generated-data")
	mustMkdir(t, path)
	mustWriteFile(t, filepath.Join(path, "data.bin"), "candidate data")
	pack := UserRulePack{Version: UserRulePackVersion, Rules: []Rule{{
		ID: "custom-generated", Display: "Generated data", Description: "Locally generated project data.",
		SafetyNote: "Inspect before removal.", RiskLevel: RiskReview, Cost: "high",
		Regeneration: "Inspect and regenerate manually.", Provenance: "test fixture",
		Match:    RuleMatch{DirectoryNames: []string{"generated-data"}},
		Evidence: RuleEvidence{ParentAny: []string{"go.mod"}},
	}}}
	data, err := json.Marshal(pack)
	if err != nil {
		t.Fatal(err)
	}
	packPath := filepath.Join(root, "rules.json")
	if err := os.WriteFile(packPath, data, 0o600); err != nil {
		t.Fatal(err)
	}
	catalog, err = LoadUserRulePack(packPath)
	if err != nil {
		t.Fatal(err)
	}
	report, err := AnalyzeWithOptions("clean", AnalyzeOptions{
		Root: root, GroupMode: "depth", GroupDepth: 1, TopFiles: 10, TopGroups: 10,
		TopEntries: 10, MinCandidateSize: 1, Catalog: catalog,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	candidates = report.SelectedCandidates
	return
}

func cloneRuleCatalog(catalog RuleCatalog) RuleCatalog {
	cloned := RuleCatalog{Version: catalog.Version, Rules: make([]Rule, len(catalog.Rules))}
	for i, rule := range catalog.Rules {
		cloned.Rules[i] = cloneRule(rule)
	}
	return cloned
}

func TestCleanRemovesCandidates(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "repo", "node_modules")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(target, "dep.js"), []byte("x"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	result, err := CleanWithOptions([]Candidate{{root: root, Path: target, Bytes: 1, IsDir: true}}, inactiveCleanOptions(CleanOptions{Root: root}))
	if err != nil {
		t.Fatalf("CleanWithOptions returned error: %v", err)
	}
	if result.DeletedBytes != 1 {
		t.Fatalf("expected deleted bytes 1, got %d", result.DeletedBytes)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("expected target to be deleted, stat err=%v", err)
	}
}

func TestCleanWithoutVerifiedActivityKeepsCandidate(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "node_modules")
	mustMkdir(t, target)
	mustWriteFile(t, filepath.Join(target, "dep.js"), "user data")
	deleted, err := Clean([]Candidate{{root: root, Path: target, Bytes: 9, IsDir: true}})
	if err != nil {
		t.Fatal(err)
	}
	if deleted != 0 {
		t.Fatalf("clean deleted %d bytes without verified inactive activity", deleted)
	}
	if _, err := os.Stat(target); err != nil {
		t.Fatalf("candidate data was removed without verified inactive activity: %v", err)
	}
}

func TestQuarantineWithoutAdapterFailsClosed(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "candidate.bin")
	if err := os.WriteFile(path, []byte("user data"), 0o600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	deleted, issue := quarantineAndDelete(verifiedCandidate{
		candidate:   Candidate{Path: path, Bytes: int64(len("user data"))},
		actualBytes: int64(len("user data")), info: info, root: root,
	}, defaultCleanOperations)
	if deleted || issue == nil || issue.Status != "skipped" || !strings.Contains(issue.Reason, "process activity could not be verified") {
		t.Fatalf("quarantine without process adapter = (%v, %+v), want fail-closed skip", deleted, issue)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("candidate was removed without verified inactive activity: %v", err)
	}
}

func TestCleanSkipsChangedCandidateAndContinues(t *testing.T) {
	root := t.TempDir()
	changed := filepath.Join(root, "changed.bin")
	unchanged := filepath.Join(root, "unchanged.bin")
	if err := os.WriteFile(changed, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(unchanged, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(changed, []byte("changed"), 0o644); err != nil {
		t.Fatal(err)
	}

	result, err := CleanWithOptions([]Candidate{
		{Path: changed, Bytes: 3},
		{Path: unchanged, Bytes: 1},
	}, inactiveCleanOptions(CleanOptions{Root: root}))
	if err != nil {
		t.Fatalf("CleanWithOptions returned error: %v", err)
	}
	if result.SkippedCandidates != 1 || result.DeletedCandidates != 1 {
		t.Fatalf("unexpected result: %#v", result)
	}
	if result.DeletedBytes != 1 {
		t.Fatalf("DeletedBytes = %d, want 1", result.DeletedBytes)
	}
	if _, err := os.Stat(changed); err != nil {
		t.Fatalf("changed candidate should remain: %v", err)
	}
	if _, err := os.Stat(unchanged); !os.IsNotExist(err) {
		t.Fatalf("unchanged candidate should be deleted, stat err=%v", err)
	}
}

func TestCleanCollapsesNestedCandidates(t *testing.T) {
	root := t.TempDir()
	parent := filepath.Join(root, "node_modules")
	child := filepath.Join(parent, "package")
	if err := os.MkdirAll(child, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(child, "dep.js"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	result, err := CleanWithOptions([]Candidate{
		{Path: parent, Bytes: 1, IsDir: true},
		{Path: child, Bytes: 1, IsDir: true},
	}, inactiveCleanOptions(CleanOptions{Root: root}))
	if err != nil {
		t.Fatalf("CleanWithOptions returned error: %v", err)
	}
	if result.Candidates != 1 || result.DeletedCandidates != 1 || result.DeletedBytes != 1 {
		t.Fatalf("unexpected result: %#v", result)
	}
}

func TestCleanDryRunDoesNotDeleteVerifiedCandidates(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "node_modules")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "dep.js"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	result, err := CleanWithOptions([]Candidate{{root: root, Path: target, Bytes: 1, IsDir: true}}, inactiveCleanOptions(CleanOptions{DryRun: true, Root: root}))
	if err != nil {
		t.Fatalf("CleanWithOptions dry-run returned error: %v", err)
	}
	if result.VerifiedBytes != 1 || result.DeletedBytes != 0 {
		t.Fatalf("unexpected dry-run result: %#v", result)
	}
	if _, err := os.Stat(target); err != nil {
		t.Fatalf("dry-run deleted target: %v", err)
	}
}

func TestCleanSkipsMissingAndTypeChangedCandidates(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "file")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	result, err := CleanWithOptions([]Candidate{
		{Path: filepath.Join(root, "missing"), Bytes: 1},
		{Path: file, Bytes: 1, IsDir: true},
	}, inactiveCleanOptions(CleanOptions{Root: root}))
	if err != nil {
		t.Fatalf("CleanWithOptions returned error: %v", err)
	}
	if result.SkippedCandidates != 2 || result.DeletedCandidates != 0 {
		t.Fatalf("unexpected result: %#v", result)
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatalf("type-changed candidate should remain: %v", err)
	}
}

func TestCleanQuarantinesReplacementInsteadOfDeletingIt(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "candidate.bin")
	stashed := filepath.Join(root, "candidate-before-swap.bin")
	if err := os.WriteFile(target, []byte("safe"), 0o644); err != nil {
		t.Fatal(err)
	}

	operations := defaultCleanOperations
	operations.rename = func(oldPath, quarantinePath string) error {
		if err := os.Rename(oldPath, stashed); err != nil {
			return err
		}
		if err := os.WriteFile(oldPath, []byte("replacement"), 0o644); err != nil {
			return err
		}
		return os.Rename(oldPath, quarantinePath)
	}

	result, err := cleanWithOperations([]Candidate{{root: root, Path: target, Bytes: 4}}, inactiveCleanOptions(CleanOptions{Root: root}), operations)
	if err != nil {
		t.Fatal(err)
	}
	if result.DeletedCandidates != 0 || result.FailedCandidates != 1 || len(result.Issues) != 1 {
		t.Fatalf("unexpected result: %#v", result)
	}
	issue := result.Issues[0]
	if issue.QuarantinePath == "" || !strings.Contains(issue.Reason, "identity changed") {
		t.Fatalf("replacement quarantine was not reported: %#v", issue)
	}
	data, err := os.ReadFile(issue.QuarantinePath)
	if err != nil {
		t.Fatalf("replacement was not preserved: %v", err)
	}
	if string(data) != "replacement" {
		t.Fatalf("quarantined content = %q", data)
	}
	if data, err := os.ReadFile(stashed); err != nil || string(data) != "safe" {
		t.Fatalf("original object was lost: data=%q err=%v", data, err)
	}
}

func TestCleanPreservesCandidateChangedInsideQuarantine(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "node_modules")
	if err := os.Mkdir(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "dep.js"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	operations := defaultCleanOperations
	operations.rename = func(oldPath, quarantinePath string) error {
		if err := os.Rename(oldPath, quarantinePath); err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(quarantinePath, "new.js"), []byte("changed"), 0o644)
	}
	result, err := cleanWithOperations([]Candidate{{root: root, Path: target, Bytes: 1, IsDir: true}}, inactiveCleanOptions(CleanOptions{Root: root}), operations)
	if err != nil {
		t.Fatal(err)
	}
	if result.FailedCandidates != 1 || result.DeletedCandidates != 0 {
		t.Fatalf("unexpected result: %#v", result)
	}
	issue := result.Issues[0]
	if issue.QuarantinePath == "" || !strings.Contains(issue.Reason, "contents changed") {
		t.Fatalf("changed quarantine was not reported: %#v", issue)
	}
	if _, err := os.Stat(filepath.Join(issue.QuarantinePath, "new.js")); err != nil {
		t.Fatalf("changed data was deleted: %v", err)
	}
}

func TestCleanReportsQuarantineFailureAndContinues(t *testing.T) {
	root := t.TempDir()
	blocked := filepath.Join(root, "blocked.bin")
	deletable := filepath.Join(root, "deletable.bin")
	for _, path := range []string{blocked, deletable} {
		if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	operations := defaultCleanOperations
	operations.rename = func(oldPath, quarantinePath string) error {
		if oldPath == blocked {
			return errors.New("rename denied")
		}
		return os.Rename(oldPath, quarantinePath)
	}
	result, err := cleanWithOperations([]Candidate{{root: root, Path: blocked, Bytes: 1}, {root: root, Path: deletable, Bytes: 1}}, inactiveCleanOptions(CleanOptions{Root: root}), operations)
	if err != nil {
		t.Fatal(err)
	}
	if result.FailedCandidates != 1 || result.DeletedCandidates != 1 {
		t.Fatalf("unexpected result: %#v", result)
	}
	if _, err := os.Stat(blocked); err != nil {
		t.Fatalf("failed candidate should remain: %v", err)
	}
	if _, err := os.Stat(deletable); !os.IsNotExist(err) {
		t.Fatalf("remaining candidate was not deleted: %v", err)
	}
}

func TestCleanPermissionDeniedRenameFailsClosed(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "candidate.bin")
	if err := os.WriteFile(path, []byte("user data"), 0o600); err != nil {
		t.Fatal(err)
	}
	operations := defaultCleanOperations
	operations.rename = func(string, string) error { return os.ErrPermission }
	result, err := cleanWithOperations([]Candidate{{root: root, Path: path, Bytes: 9}}, inactiveCleanOptions(CleanOptions{Root: root}), operations)
	if err != nil {
		t.Fatalf("cleanWithOperations returned error: %v", err)
	}
	if result.FailedCandidates != 1 || result.DeletedCandidates != 0 {
		t.Fatalf("permission-denied quarantine result = %#v", result)
	}
	if !strings.Contains(result.Issues[0].Reason, os.ErrPermission.Error()) {
		t.Fatalf("permission failure reason = %q", result.Issues[0].Reason)
	}
	contents, err := os.ReadFile(path)
	if err != nil || string(contents) != "user data" {
		t.Fatalf("permission-denied candidate changed: content=%q err=%v", contents, err)
	}
}

func TestCleanReportsRecoverableDeleteFailure(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "candidate.bin")
	if err := os.WriteFile(target, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	operations := defaultCleanOperations
	operations.removeAll = func(string) error { return errors.New("delete denied") }
	result, err := cleanWithOperations([]Candidate{{root: root, Path: target, Bytes: 1}}, inactiveCleanOptions(CleanOptions{Root: root}), operations)
	if err != nil {
		t.Fatal(err)
	}
	issue := result.Issues[0]
	if result.FailedCandidates != 1 || issue.QuarantinePath == "" {
		t.Fatalf("unexpected result: %#v", result)
	}
	if _, err := os.Stat(issue.QuarantinePath); err != nil {
		t.Fatalf("failed deletion should remain recoverable: %v", err)
	}
}

func TestCleanJournalMakesInterruptedQuarantineDiscoverableAfterRestart(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "candidate.bin")
	if err := os.WriteFile(target, []byte("recoverable data"), 0o600); err != nil {
		t.Fatal(err)
	}
	journalDir := filepath.Join(t.TempDir(), "history")
	operations := defaultCleanOperations
	operations.removeAll = func(string) error { return errors.New("simulated interrupted deletion") }
	result, err := cleanWithOperations([]Candidate{{root: root, Path: target, Bytes: int64(len("recoverable data"))}}, inactiveCleanOptions(CleanOptions{
		Root: root, HistoryDirectory: journalDir, PlanID: "plan-42",
	}), operations)
	if err != nil {
		t.Fatalf("cleanWithOperations: %v", err)
	}
	if result.OperationID == "" || len(result.Issues) != 1 || result.Issues[0].QuarantinePath == "" {
		t.Fatalf("interrupted cleanup did not report operation and quarantine: %+v", result)
	}
	store := history.Store{Directory: journalDir}
	operation, err := store.Load(result.OperationID)
	if err != nil {
		t.Fatalf("reload history after process restart: %v", err)
	}
	if operation.PlanID != "plan-42" || len(operation.Items) != 1 || operation.Items[0].QuarantinePath != result.Issues[0].QuarantinePath || operation.Items[0].Status != "failed" {
		t.Fatalf("persisted operation does not identify retained quarantine: %+v", operation)
	}
	if _, err := os.Stat(operation.Items[0].QuarantinePath); err != nil {
		t.Fatalf("quarantine was not retained: %v", err)
	}
}

func TestStartHistoryUsesCandidateRootAndRequiresRoot(t *testing.T) {
	root := t.TempDir()
	directory := filepath.Join(t.TempDir(), "history")
	candidate := Candidate{root: root, Path: filepath.Join(root, "candidate"), Bytes: 1}
	_, operation, err := startHistory(CleanOptions{HistoryDirectory: directory}, CleanResult{}, []Candidate{candidate}, nil)
	if err != nil || operation.Root != root || operation.PlanID != operation.ID {
		t.Fatalf("startHistory fallback = %+v, %v", operation, err)
	}
	if _, _, err := startHistory(CleanOptions{HistoryDirectory: directory}, CleanResult{}, nil, nil); err == nil {
		t.Fatal("startHistory accepted missing root")
	}
}

func TestCleanHistoryTracksDeletedAndSkippedCandidates(t *testing.T) {
	for _, missing := range []bool{false, true} {
		root, _, path, catalog, candidates := customCleanCandidate(t)
		if missing {
			if err := os.RemoveAll(path); err != nil {
				t.Fatal(err)
			}
		}
		directory := filepath.Join(t.TempDir(), "history")
		result, err := CleanWithOptions(candidates, inactiveCleanOptions(CleanOptions{
			Root: root, Catalog: catalog, HistoryDirectory: directory,
		}))
		if err != nil {
			t.Fatal(err)
		}
		operation, err := (history.Store{Directory: directory}).Load(result.OperationID)
		if err != nil {
			t.Fatal(err)
		}
		wantItem, wantOperation := history.StatusDeleted, history.StatusComplete
		if missing {
			wantItem, wantOperation = history.StatusSkipped, history.StatusFailed
		}
		if operation.Status != wantOperation || len(operation.Items) != 1 || operation.Items[0].Status != wantItem {
			t.Fatalf("cleanup history mismatch: %+v", operation)
		}
	}
}
func TestCleanHistoryWriteFailuresPreserveCandidateData(t *testing.T) {
	for _, stage := range []string{"prepared", "quarantined", "deleted"} {
		t.Run(stage, func(t *testing.T) {
			root, _, path, catalog, candidates := customCleanCandidate(t)
			directory := filepath.Join(t.TempDir(), "history")
			operations := defaultCleanOperations
			switch stage {
			case "prepared":
				operations.mkdirTemp = func(parent, pattern string) (string, error) {
					if err := os.RemoveAll(directory); err != nil {
						return "", err
					}
					if err := os.WriteFile(directory, []byte("block"), 0o600); err != nil {
						return "", err
					}
					return os.MkdirTemp(parent, pattern)
				}
			case "quarantined":
				operations.rename = func(oldPath, newPath string) error {
					if err := os.Rename(oldPath, newPath); err != nil {
						return err
					}
					if err := os.RemoveAll(directory); err != nil {
						return err
					}
					return os.WriteFile(directory, []byte("block"), 0o600)
				}
			case "deleted":
				operations.removeAll = func(quarantinePath string) error {
					if err := os.RemoveAll(quarantinePath); err != nil {
						return err
					}
					if err := os.RemoveAll(directory); err != nil {
						return err
					}
					return os.WriteFile(directory, []byte("block"), 0o600)
				}
			}
			result, err := cleanWithOperations(candidates, inactiveCleanOptions(CleanOptions{
				Root: root, Catalog: catalog, HistoryDirectory: directory,
			}), operations)
			if err != nil || len(result.Issues) != 1 {
				t.Fatalf("history failure result = %+v, %v", result, err)
			}
			switch stage {
			case "prepared":
				if result.Issues[0].Status != "failed" {
					t.Fatalf("prepared history failure = %+v", result.Issues[0])
				}
				if _, err := os.Stat(path); err != nil {
					t.Fatalf("candidate was changed before history was durable: %v", err)
				}
			case "quarantined":
				quarantine := result.Issues[0].QuarantinePath
				if result.Issues[0].Status != "failed" || quarantine == "" {
					t.Fatalf("quarantined history failure = %+v", result.Issues[0])
				}
				if _, err := os.Stat(quarantine); err != nil {
					t.Fatalf("quarantined data was not preserved: %v", err)
				}
			case "deleted":
				if result.DeletedCandidates != 1 || result.Issues[0].Status != "warning" {
					t.Fatalf("deleted candidate history warning was not reported: %+v", result)
				}
				if _, err := os.Stat(path); !os.IsNotExist(err) {
					t.Fatalf("candidate should be deleted before history warning: %v", err)
				}
			}
		})
	}
}

func TestCleanHistoryFailureStopsBeforeQuarantine(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "candidate.bin")
	if err := os.WriteFile(target, []byte("keep me"), 0o600); err != nil {
		t.Fatal(err)
	}
	blockedHistory := filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(blockedHistory, []byte("block"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := CleanWithOptions([]Candidate{{root: root, Path: target, Bytes: 7}}, inactiveCleanOptions(CleanOptions{
		Root: root, HistoryDirectory: blockedHistory,
	}))
	if err == nil {
		t.Fatal("clean proceeded without writable cleanup history")
	}
	if _, err := os.Stat(target); err != nil {
		t.Fatalf("history failure mutated candidate: %v", err)
	}
}

func TestCleanSkipsSymbolicLinks(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "target.bin")
	link := filepath.Join(root, "candidate-link")
	if err := os.WriteFile(target, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symbolic links are unavailable: %v", err)
	}
	result, err := CleanWithOptions([]Candidate{{root: root, Path: link}}, inactiveCleanOptions(CleanOptions{Root: root}))
	if err != nil {
		t.Fatal(err)
	}
	if result.SkippedCandidates != 1 || !strings.Contains(result.Issues[0].Reason, "symbolic links") {
		t.Fatalf("unexpected result: %#v", result)
	}
	if _, err := os.Lstat(link); err != nil {
		t.Fatalf("symbolic link was removed: %v", err)
	}
	if _, _, issue := verifyCandidate(Candidate{Path: link}); issue == nil || !strings.Contains(issue.Reason, "symbolic links") {
		t.Fatalf("direct candidate validation accepted a symlink: %#v", issue)
	}
}

func TestCleanRejectsCandidateBehindSymlinkedParent(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "artifact.bin"), []byte("user data"), 0o600); err != nil {
		t.Fatal(err)
	}
	linkedParent := createDirectoryLinkFixture(t, root, outside)
	candidatePath := filepath.Join(linkedParent, "artifact.bin")
	info, err := os.Stat(candidatePath)
	if err != nil {
		t.Fatal(err)
	}
	result, err := CleanWithOptions([]Candidate{{Path: candidatePath, Bytes: info.Size(), ModifiedAt: info.ModTime()}}, inactiveCleanOptions(CleanOptions{Root: root}))
	if err != nil {
		t.Fatal(err)
	}
	if result.DeletedCandidates != 0 {
		t.Fatalf("candidate behind symlinked parent was deleted: %#v", result)
	}
	if _, err := os.Stat(filepath.Join(outside, "artifact.bin")); err != nil {
		t.Fatalf("outside fixture data was changed: %v", err)
	}
}

func TestCleanRejectsCandidateOutsideScanRoot(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	candidatePath := filepath.Join(outside, "artifact.bin")
	if err := os.WriteFile(candidatePath, []byte("outside"), 0o600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(candidatePath)
	if err != nil {
		t.Fatal(err)
	}
	result, err := CleanWithOptions([]Candidate{{Path: candidatePath, Bytes: info.Size()}}, inactiveCleanOptions(CleanOptions{Root: root}))
	if err != nil {
		t.Fatal(err)
	}
	if result.DeletedCandidates != 0 {
		t.Fatalf("candidate outside scan root was deleted: %#v", result)
	}
	if _, err := os.Stat(candidatePath); err != nil {
		t.Fatalf("outside fixture data was changed: %v", err)
	}
}

func TestCleanRejectsChangedScanRootAndMissingParent(t *testing.T) {
	scannedRoot := t.TempDir()
	otherRoot := t.TempDir()
	path := filepath.Join(scannedRoot, "artifact.bin")
	if err := os.WriteFile(path, []byte("safe"), 0o600); err != nil {
		t.Fatal(err)
	}
	result, err := CleanWithOptions([]Candidate{{root: scannedRoot, Path: path, Bytes: 4}}, inactiveCleanOptions(CleanOptions{Root: otherRoot}))
	if err != nil {
		t.Fatal(err)
	}
	if result.DeletedCandidates != 0 {
		t.Fatalf("candidate was accepted under a different scan root: %#v", result)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("candidate changed after root mismatch: %v", err)
	}

	missingParent := filepath.Join(scannedRoot, "missing", "artifact.bin")
	result, err = CleanWithOptions([]Candidate{{Path: missingParent, Bytes: 1}}, inactiveCleanOptions(CleanOptions{Root: scannedRoot}))
	if err != nil {
		t.Fatal(err)
	}
	if result.FailedCandidates != 1 {
		t.Fatalf("missing parent state did not fail closed: %#v", result)
	}
}

func TestQuarantineSkipsChangedIdentityAndSize(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "candidate.bin")
	other := filepath.Join(root, "other.bin")
	for _, file := range []string{path, other} {
		if err := os.WriteFile(file, []byte("same"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	info, err := os.Lstat(other)
	if err != nil {
		t.Fatal(err)
	}
	deleted, issue := quarantineAndDelete(verifiedInactiveCandidate(verifiedCandidate{
		candidate: Candidate{Path: path, Bytes: 4}, actualBytes: 4, info: info,
	}), defaultCleanOperations)
	if deleted || issue == nil || !strings.Contains(issue.Reason, "identity changed") {
		t.Fatalf("changed identity outcome = (%v, %#v)", deleted, issue)
	}
	info, err = os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	deleted, issue = quarantineAndDelete(verifiedInactiveCandidate(verifiedCandidate{
		candidate: Candidate{Path: path, Bytes: 4}, actualBytes: 1, info: info,
	}), defaultCleanOperations)
	if deleted || issue == nil || !strings.Contains(issue.Reason, "contents changed") {
		t.Fatalf("changed size outcome = (%v, %#v)", deleted, issue)
	}
}

func TestQuarantineRejectsUnsafePathAndReportsVerificationFailures(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	path := filepath.Join(root, "candidate.bin")
	if err := os.WriteFile(path, []byte("safe"), 0o600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	item := verifiedInactiveCandidate(verifiedCandidate{candidate: Candidate{Path: path, Bytes: 4}, actualBytes: 4, info: info, root: root})
	operations := defaultCleanOperations
	operations.mkdirTemp = func(string, string) (string, error) { return outside, nil }
	deleted, issue := quarantineAndDelete(item, operations)
	if deleted || issue == nil || !strings.Contains(issue.Reason, "unsafe quarantine path") {
		t.Fatalf("unsafe quarantine outcome = (%v, %#v)", deleted, issue)
	}

	operations = defaultCleanOperations
	operations.lstat = func(path string) (os.FileInfo, error) {
		if strings.Contains(filepath.Base(filepath.Dir(path)), ".reclaimit-quarantine-") {
			return nil, errors.New("inspection denied")
		}
		return os.Lstat(path)
	}
	deleted, issue = quarantineAndDelete(item, operations)
	if deleted || issue == nil || !strings.Contains(issue.Reason, "inspect quarantined candidate") || issue.QuarantinePath == "" {
		t.Fatalf("quarantine inspection failure = (%v, %#v)", deleted, issue)
	}
}

func TestQuarantineReportsPathStillPresentAfterRemoval(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "candidate.bin")
	if err := os.WriteFile(path, []byte("safe"), 0o600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	operations := defaultCleanOperations
	operations.removeAll = func(string) error { return nil }
	deleted, issue := quarantineAndDelete(verifiedInactiveCandidate(verifiedCandidate{
		candidate: Candidate{Path: path, Bytes: 4}, actualBytes: 4, info: info,
	}), operations)
	if deleted || issue == nil || !strings.Contains(issue.Reason, "path still exists") {
		t.Fatalf("existing quarantine after deletion outcome = (%v, %#v)", deleted, issue)
	}
}

func TestPathUsageDoesNotFollowSymlinkChildren(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "user-data"), []byte("outside"), 0o600); err != nil {
		t.Fatal(err)
	}
	candidate := filepath.Join(root, "candidate")
	if err := os.Mkdir(candidate, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(candidate, "external")); err != nil {
		t.Skipf("symlink creation is unavailable: %v", err)
	}
	info, err := os.Lstat(candidate)
	if err != nil {
		t.Fatal(err)
	}
	bytes, _, err := pathUsage(candidate, info)
	if err != nil || bytes != 0 {
		t.Fatalf("pathUsage followed a symlink: bytes=%d err=%v", bytes, err)
	}
}

func TestCleanProtectsVersionControlMetadata(t *testing.T) {
	for _, metadata := range []string{".git", ".hg", ".svn"} {
		t.Run(metadata, func(t *testing.T) {
			root := t.TempDir()
			dataPath := filepath.Join(root, "repo", metadata, "objects", "pack.bin")
			if err := os.MkdirAll(filepath.Dir(dataPath), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(dataPath, []byte("repository data"), 0o600); err != nil {
				t.Fatal(err)
			}
			info, err := os.Stat(dataPath)
			if err != nil {
				t.Fatal(err)
			}
			result, err := CleanWithOptions([]Candidate{{Path: dataPath, Bytes: info.Size()}}, inactiveCleanOptions(CleanOptions{Root: root}))
			if err != nil {
				t.Fatal(err)
			}
			if result.DeletedCandidates != 0 {
				t.Fatalf("protected version-control metadata was deleted: %#v", result)
			}
			if _, err := os.Stat(dataPath); err != nil {
				t.Fatalf("version-control fixture data was changed: %v", err)
			}
		})
	}
}

func TestCleanRevalidatesTrackedAndIgnoredGenericArtifacts(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git unavailable")
	}
	for _, tc := range []struct {
		name        string
		artifact    string
		category    string
		marker      string
		contentPath string
		content     string
		track       bool
		ignore      bool
	}{
		{name: "tracked Rust source", artifact: "target", category: "rust-target", marker: "Cargo.toml", contentPath: "source.rs", content: "fn main() {}", track: true},
		{name: "ignored JavaScript output", artifact: "build", category: "js-build", marker: "package.json", contentPath: "output.js", content: "generated", ignore: true},
		{name: "tracked Python environment", artifact: ".venv", category: "python-venv", marker: "pyvenv.cfg", contentPath: "bin/python", content: "python", track: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			runGitFixture(t, root, "init", "-q")
			markerContents := "{}"
			if tc.marker == "Cargo.toml" {
				markerContents = "[package]\nname = \"fixture\"\nversion = \"0.1.0\"\n"
			}
			if err := os.WriteFile(filepath.Join(root, tc.marker), []byte(markerContents), 0o600); err != nil {
				t.Fatal(err)
			}
			artifact := filepath.Join(root, tc.artifact)
			contentPath := filepath.Join(artifact, tc.contentPath)
			if err := os.MkdirAll(filepath.Dir(contentPath), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(contentPath, []byte(tc.content), 0o600); err != nil {
				t.Fatal(err)
			}
			if tc.ignore {
				if err := os.WriteFile(filepath.Join(root, ".gitignore"), []byte(tc.artifact+"/\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			candidate := Candidate{Path: artifact, CategoryKey: tc.category, Bytes: int64(len(tc.content)), IsDir: true}
			if tc.track {
				relative, err := filepath.Rel(root, contentPath)
				if err != nil {
					t.Fatal(err)
				}
				relative = filepath.ToSlash(relative)
				runGitFixture(t, root, "add", relative)
			}
			result, err := CleanWithOptions([]Candidate{candidate}, inactiveCleanOptions(CleanOptions{Root: root}))
			if err != nil {
				t.Fatal(err)
			}
			if result.DeletedCandidates != 0 {
				t.Fatalf("tracked or ignored artifact was deleted: %#v", result)
			}
			if _, err := os.Stat(contentPath); err != nil {
				t.Fatalf("tracked or ignored content was changed: %v", err)
			}
		})
	}
}

func TestCleanRevalidatesIgnoreStateBeforeQuarantine(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git unavailable")
	}
	root := t.TempDir()
	runGitFixture(t, root, "init", "-q")
	if err := os.WriteFile(filepath.Join(root, "package.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	artifact := filepath.Join(root, "build")
	file := filepath.Join(artifact, "bundle.js")
	if err := os.Mkdir(artifact, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("generated"), 0o600); err != nil {
		t.Fatal(err)
	}
	operations := defaultCleanOperations
	operations.mkdirTemp = func(parent, pattern string) (string, error) {
		path, err := os.MkdirTemp(parent, pattern)
		if err != nil {
			return "", err
		}
		if err := os.WriteFile(filepath.Join(root, ".gitignore"), []byte("build/\n"), 0o600); err != nil {
			return "", err
		}
		return path, nil
	}
	result, err := cleanWithOperations([]Candidate{{Path: artifact, CategoryKey: "js-build", Bytes: 9, IsDir: true}}, inactiveCleanOptions(CleanOptions{Root: root}), operations)
	if err != nil {
		t.Fatal(err)
	}
	if result.DeletedCandidates != 0 || result.SkippedCandidates != 1 {
		t.Fatalf("changed ignore state was not rejected before quarantine: %#v", result)
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatalf("artifact changed after ignore rule update: %v", err)
	}
}

func TestCleanRevalidatesProjectMarkerBeforeQuarantine(t *testing.T) {
	root := t.TempDir()
	marker := filepath.Join(root, "Cargo.toml")
	if err := os.WriteFile(marker, []byte("[package]\nname = \"fixture\"\nversion = \"0.1.0\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	artifact := filepath.Join(root, "target")
	file := filepath.Join(artifact, "object.o")
	if err := os.Mkdir(artifact, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("object"), 0o600); err != nil {
		t.Fatal(err)
	}
	operations := defaultCleanOperations
	operations.mkdirTemp = func(parent, pattern string) (string, error) {
		path, err := os.MkdirTemp(parent, pattern)
		if err != nil {
			return "", err
		}
		if err := os.Remove(marker); err != nil {
			return "", err
		}
		return path, nil
	}
	result, err := cleanWithOperations([]Candidate{{Path: artifact, CategoryKey: "rust-target", Bytes: 6, IsDir: true}}, inactiveCleanOptions(CleanOptions{Root: root}), operations)
	if err != nil {
		t.Fatal(err)
	}
	if result.DeletedCandidates != 0 || result.SkippedCandidates != 1 {
		t.Fatalf("changed project marker was not rejected before quarantine: %#v", result)
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatalf("artifact changed after project marker removal: %v", err)
	}
}

func TestCleanProtectsFilesystemRootsAndEmptyPaths(t *testing.T) {
	for _, path := range []string{"", ".", string(filepath.Separator)} {
		_, _, issue := verifyCandidate(Candidate{Path: path})
		if issue == nil || issue.Status != "skipped" || !strings.Contains(issue.Reason, "protected") {
			t.Fatalf("path %q was not protected: %#v", path, issue)
		}
	}
}

func TestCleanReportsEmptyQuarantineCleanupWarning(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "candidate.bin")
	if err := os.WriteFile(target, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	operations := defaultCleanOperations
	operations.remove = func(string) error { return errors.New("directory busy") }
	result, err := cleanWithOperations([]Candidate{{root: root, Path: target, Bytes: 1}}, inactiveCleanOptions(CleanOptions{Root: root}), operations)
	if err != nil {
		t.Fatal(err)
	}
	if result.DeletedCandidates != 1 || result.FailedCandidates != 0 || len(result.Issues) != 1 {
		t.Fatalf("unexpected result: %#v", result)
	}
	if result.Issues[0].Status != "warning" || result.Issues[0].QuarantinePath == "" {
		t.Fatalf("cleanup warning was not reported: %#v", result.Issues[0])
	}
}

func TestLegacyCleanAndDryRunSurfaceCandidateFailures(t *testing.T) {
	root := t.TempDir()
	invalid := Candidate{root: root, Path: filepath.Join(root, "invalid\x00path"), Bytes: 1}
	if _, err := Clean([]Candidate{invalid}); err == nil || !strings.Contains(err.Error(), "clean failed") {
		t.Fatalf("Clean error = %v", err)
	}
	if _, err := DryRun([]Candidate{invalid}); err == nil || !strings.Contains(err.Error(), "dry-run failed") {
		t.Fatalf("DryRun error = %v", err)
	}
}

func TestQuarantineReportsPreDeleteAndSetupFailures(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing")
	deleted, issue := quarantineAndDelete(verifiedInactiveCandidate(verifiedCandidate{
		candidate:   Candidate{Path: missing, Bytes: 1},
		actualBytes: 1,
	}), defaultCleanOperations)
	if deleted || issue == nil || issue.Status != "skipped" {
		t.Fatalf("missing candidate outcome = (%v, %#v)", deleted, issue)
	}

	root := t.TempDir()
	target := filepath.Join(root, "candidate.bin")
	if err := os.WriteFile(target, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(target)
	if err != nil {
		t.Fatal(err)
	}
	item := verifiedInactiveCandidate(verifiedCandidate{candidate: Candidate{Path: target, Bytes: 1}, actualBytes: 1, info: info, root: root})
	operations := defaultCleanOperations
	operations.mkdirTemp = func(string, string) (string, error) {
		return "", errors.New("quarantine unavailable")
	}
	deleted, issue = quarantineAndDelete(item, operations)
	if deleted || issue == nil || !strings.Contains(issue.Reason, "create quarantine") {
		t.Fatalf("mkdir failure outcome = (%v, %#v)", deleted, issue)
	}

	operations = defaultCleanOperations
	operations.rename = func(string, string) error { return errors.New("rename denied") }
	operations.remove = func(string) error { return errors.New("cleanup denied") }
	deleted, issue = quarantineAndDelete(item, operations)
	if deleted || issue == nil || !strings.Contains(issue.Reason, "empty quarantine cleanup") {
		t.Fatalf("rename cleanup outcome = (%v, %#v)", deleted, issue)
	}
}
