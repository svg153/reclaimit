package scanner

import (
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAnalyzeFindsCandidatesAndGroupsByRepo(t *testing.T) {
	root := t.TempDir()
	repo := filepath.Join(root, "project")
	mustMkdir(t, filepath.Join(repo, ".git"))
	mustWriteFile(t, filepath.Join(repo, "package.json"), "{}")
	mustMkdir(t, filepath.Join(repo, "node_modules", "pkg"))
	mustMkdir(t, filepath.Join(repo, ".venv", "bin"))
	mustWriteFile(t, filepath.Join(repo, ".venv", "pyvenv.cfg"), "home = python\n")
	mustMkdir(t, filepath.Join(repo, "src", "__pycache__"))
	mustWriteFile(t, filepath.Join(repo, "node_modules", "pkg", "bundle.js"), strings.Repeat("a", 3<<20))
	mustWriteFile(t, filepath.Join(repo, ".venv", "bin", "python"), strings.Repeat("b", 2<<20))
	mustWriteFile(t, filepath.Join(repo, "src", "__pycache__", "main.cpython-311.pyc"), strings.Repeat("c", 128))

	report, err := AnalyzeWithOptions("analyze", AnalyzeOptions{
		Root:             root,
		GroupMode:        "repo",
		GroupDepth:       1,
		TopFiles:         10,
		TopGroups:        10,
		TopEntries:       10,
		MinCandidateSize: 1,
	}, nil)
	if err != nil {
		t.Fatalf("Analyze returned error: %v", err)
	}

	if len(report.Candidates) != 3 {
		t.Fatalf("expected 3 candidates, got %d", len(report.Candidates))
	}

	for _, candidate := range report.Candidates {
		if candidate.Group != repo {
			t.Fatalf("expected candidate group %s, got %s", repo, candidate.Group)
		}
		if candidate.SafetyNote == "" {
			t.Fatalf("candidate has empty safety note: %+v", candidate)
		}
	}
}

func TestExcludeGroupSkipsNestedCandidates(t *testing.T) {
	root := t.TempDir()
	workspace := filepath.Join(root, "workspace")
	repo := filepath.Join(workspace, "repo-a")
	mustMkdir(t, filepath.Join(repo, ".git"))
	mustWriteFile(t, filepath.Join(repo, "package.json"), "{}")
	mustMkdir(t, filepath.Join(repo, "node_modules"))
	mustWriteFile(t, filepath.Join(repo, "node_modules", "dep.js"), strings.Repeat("x", 1024))

	report, err := AnalyzeWithOptions("analyze", AnalyzeOptions{
		Root:             workspace,
		GroupMode:        "repo",
		GroupDepth:       1,
		TopFiles:         10,
		TopGroups:        10,
		TopEntries:       10,
		MinCandidateSize: 1,
		ExcludeGroups:    []string{workspace},
	}, nil)
	if err != nil {
		t.Fatalf("Analyze returned error: %v", err)
	}
	if report.RuleCatalogVersion != RuleCatalogVersion {
		t.Fatalf("report catalog version = %d, want %d", report.RuleCatalogVersion, RuleCatalogVersion)
	}

	if len(report.Candidates) != 1 {
		t.Fatalf("expected one detected candidate, got %d", len(report.Candidates))
	}
	if len(report.SelectedCandidates) != 0 {
		t.Fatalf("expected excluded group to drop selected candidates, got %d", len(report.SelectedCandidates))
	}
}

func TestAnalyzeRiskProfileConservativeSkipsReviewCategories(t *testing.T) {
	root := t.TempDir()
	mustMkdir(t, filepath.Join(root, "node_modules"))
	mustWriteFile(t, filepath.Join(root, "package.json"), "{}")
	mustMkdir(t, filepath.Join(root, ".cache"))
	mustWriteFile(t, filepath.Join(root, "node_modules", "dep.js"), strings.Repeat("x", 1024))
	mustWriteFile(t, filepath.Join(root, ".cache", "artifact"), strings.Repeat("x", 1024))

	report, err := AnalyzeWithOptions("analyze", AnalyzeOptions{
		Root:             root,
		GroupMode:        "depth",
		GroupDepth:       1,
		TopFiles:         10,
		TopGroups:        10,
		TopEntries:       10,
		MinCandidateSize: 1,
		RiskProfile:      "conservative",
	}, nil)
	if err != nil {
		t.Fatalf("Analyze returned error: %v", err)
	}

	if len(report.Candidates) != 1 {
		t.Fatalf("expected only low-risk candidate, got %+v", report.Candidates)
	}
	if report.Candidates[0].CategoryKey != "node-modules" || report.Candidates[0].RiskLevel != RiskLow {
		t.Fatalf("unexpected candidate for conservative profile: %+v", report.Candidates[0])
	}
}

func TestAnalyzeTotalBytesIncludesEntriesOutsideTopList(t *testing.T) {
	root := t.TempDir()
	mustWriteFile(t, filepath.Join(root, "largest.bin"), strings.Repeat("a", 30))
	mustWriteFile(t, filepath.Join(root, "second.bin"), strings.Repeat("b", 20))
	mustWriteFile(t, filepath.Join(root, "third.bin"), strings.Repeat("c", 10))

	report, err := AnalyzeWithOptions("analyze", AnalyzeOptions{
		Root: root, GroupMode: "depth", GroupDepth: 1,
		TopFiles: 10, TopGroups: 10, TopEntries: 1, MinCandidateSize: 1,
	}, nil)
	if err != nil {
		t.Fatalf("Analyze returned error: %v", err)
	}
	if report.TotalBytes != 60 {
		t.Fatalf("expected all 60 bytes in total, got %d", report.TotalBytes)
	}
	if len(report.TopEntries) != 1 || report.TopEntries[0].Bytes != 30 {
		t.Fatalf("unexpected top entries: %#v", report.TopEntries)
	}
}

func TestMatchHelpersAndSummaries(t *testing.T) {
	if _, ok := MatchDirectory("node_modules"); !ok {
		t.Fatalf("expected node_modules to match directory category")
	}
	if _, ok := MatchFile("/tmp/demo/main.pyc"); !ok {
		t.Fatalf("expected .pyc to match file category")
	}

	modified := time.Date(2026, 5, 21, 10, 0, 0, 0, time.UTC)
	candidates := []Candidate{
		{CategoryKey: "node-modules", Category: "node_modules", Group: "/tmp/a", Bytes: 10, ModifiedAt: modified},
		{CategoryKey: "node-modules", Category: "node_modules", Group: "/tmp/a", Bytes: 20, ModifiedAt: modified.Add(1 * time.Hour)},
		{CategoryKey: "python-venv", Category: ".venv", Group: "/tmp/b", Bytes: 30, ModifiedAt: modified.Add(2 * time.Hour)},
	}

	cat := SummarizeCategories(candidates)
	if len(cat) != 2 || cat[0].Bytes != 30 {
		t.Fatalf("unexpected category summaries: %#v", cat)
	}
	groups := SummarizeGroups(candidates, 10)
	if len(groups) != 2 || groups[0].ModifiedAt.IsZero() {
		t.Fatalf("unexpected group summaries: %#v", groups)
	}
}

func TestPrefixAndSetHelpers(t *testing.T) {
	if !HasPathPrefix("/tmp/root/repo", "/tmp/root") {
		t.Fatalf("expected prefix match")
	}
	if HasPathPrefix("/tmp/other", "/tmp/root") {
		t.Fatalf("did not expect unrelated prefix match")
	}
	set := ListToSet([]string{"a", "b"})
	if _, ok := set["a"]; !ok {
		t.Fatalf("expected set entry")
	}
	if IncludeCategory("node-modules", ListToSet([]string{"node-modules"}), nil) != true {
		t.Fatalf("expected included category to pass")
	}
	if IncludeCategory("node-modules", nil, ListToSet([]string{"node-modules"})) != false {
		t.Fatalf("expected excluded category to fail")
	}
}

func TestAnalyzeRejectsInvalidRootAndDepth(t *testing.T) {
	if _, err := AnalyzeWithOptions("analyze", AnalyzeOptions{Root: t.TempDir(), MaxDepth: -1}, nil); err == nil {
		t.Fatal("negative max depth should fail")
	}
	file := filepath.Join(t.TempDir(), "file")
	mustWriteFile(t, file, "x")
	if _, err := AnalyzeWithOptions("analyze", AnalyzeOptions{Root: file}, nil); err == nil {
		t.Fatal("file root should fail")
	}
}

func TestScanContextSkipRecordsMetric(t *testing.T) {
	ctx := &scanContext{logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	ctx.skip("/tmp/unreadable", os.ErrPermission)
	if got := ctx.entriesSkipped.Load(); got != 1 {
		t.Fatalf("entriesSkipped = %d", got)
	}
}

func TestCleanupPathHelpersEdgeCases(t *testing.T) {
	if isDescendant("/tmp/a", "/tmp/a") || isDescendant("/tmp/a", "/tmp/a/b") {
		t.Fatal("equal and parent paths are not descendants")
	}
	if pathDepth(string(filepath.Separator)) != 0 || pathDepth(".") != 0 {
		t.Fatal("root-like paths should have depth zero")
	}
	items := collapseNestedCandidates([]Candidate{{Path: ""}, {Path: "/tmp/a"}, {Path: "/tmp/a/b"}})
	if len(items) != 2 {
		t.Fatalf("unexpected collapsed candidates: %#v", items)
	}
}

func mustMkdir(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", path, err)
	}
	if filepath.Base(path) == ".git" {
		t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
		t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
		// #nosec G204 -- test helper invokes the fixed git executable to initialize fixtures.
		cmd := exec.Command("git", "-C", filepath.Dir(path), "init", "-q")
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("initialize Git fixture: %v\n%s", err, output)
		}
	}
}

func mustWriteFile(t *testing.T, path string, contents string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir parent %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}
