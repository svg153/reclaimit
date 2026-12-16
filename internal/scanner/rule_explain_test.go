package scanner

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestExplainRulePathMatchesBuiltInDirectoryAndFile(t *testing.T) {
	root := t.TempDir()
	if len(ListRules(RuleCatalog{}).Rules) == 0 {
		t.Fatal("built-in catalog list is empty")
	}
	mustWriteFile(t, filepath.Join(root, "go.mod"), "module fixture\n")
	build := filepath.Join(root, "build")
	mustMkdir(t, build)
	result, err := ExplainRulePath(context.Background(), "build", root, RuleCatalog{})
	if err != nil || result.RuleCatalogVersion != RuleCatalogVersion || result.RuleID != "js-build" || result.Outcome != "candidate" || !result.EvidenceSatisfied {
		t.Fatalf("directory explanation = (%+v, %v)", result, err)
	}
	file := filepath.Join(root, ".DS_Store")
	mustWriteFile(t, file, "metadata")
	result, err = ExplainRulePath(context.Background(), file, root, BuiltInRuleCatalog())
	if err != nil || result.RuleID != "ds-store" || result.Outcome != "candidate" {
		t.Fatalf("file explanation = (%+v, %v)", result, err)
	}
}
func TestExplainRulePathStableExcludedReasons(t *testing.T) {
	root := t.TempDir()
	for _, test := range []struct {
		name   string
		path   string
		setup  func(t *testing.T, path string)
		want   string
		custom bool
	}{
		{name: "path unavailable", path: "missing", want: "path-unavailable"},
		{name: "protected repository metadata", path: ".git", setup: func(t *testing.T, path string) { mustMkdir(t, path) }, want: "unsafe-path-scope"},
		{name: "no matching rule", path: "ordinary", setup: func(t *testing.T, path string) { mustMkdir(t, path) }, want: "no-matching-rule"},
		{name: "protected user data", path: ".ssh", setup: func(t *testing.T, path string) { mustMkdir(t, path) }, want: "protected-path", custom: true},
		{name: "explicit opt-in", path: filepath.Join(".codex", "worktrees"), setup: func(t *testing.T, path string) { mustMkdir(t, path) }, want: "requires-explicit-risk-opt-in"},
	} {
		t.Run(test.name, func(t *testing.T) {
			path := filepath.Join(root, test.path)
			if test.setup != nil {
				test.setup(t, path)
			}
			catalog := BuiltInRuleCatalog()
			if test.custom {
				catalog = customTestCatalog(t)
			}
			explanation, err := ExplainRulePath(context.Background(), path, root, catalog)
			if err != nil {
				t.Fatal(err)
			}
			if explanation.Outcome != "excluded" || explanation.Reason != test.want {
				t.Fatalf("explanation = %+v, want excluded for %q", explanation, test.want)
			}
		})
	}
}
func TestExplainRulePathRejectsOutsideRootAndCanceledContext(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.Mkdir(filepath.Join(outside, "node_modules"), 0o755); err != nil {
		t.Fatal(err)
	}
	explanation, err := ExplainRulePath(context.Background(), filepath.Join(outside, "node_modules"), root, BuiltInRuleCatalog())
	if err != nil || explanation.Reason != "outside-scan-root" {
		t.Fatalf("outside explanation = (%+v, %v)", explanation, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := ExplainRulePath(ctx, "anything", root, BuiltInRuleCatalog()); err == nil {
		t.Fatal("canceled explanation should stop")
	}
}
