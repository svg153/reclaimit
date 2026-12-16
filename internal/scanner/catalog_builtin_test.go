package scanner

import (
	"slices"
	"testing"
)

func TestBuiltInRuleCatalogPreservesCategoryIDsAndFixtures(t *testing.T) {
	catalog := BuiltInRuleCatalog()
	if catalog.Version != RuleCatalogVersion {
		t.Fatalf("catalog version = %d, want %d", catalog.Version, RuleCatalogVersion)
	}
	ids := make([]string, 0, len(catalog.Rules))
	for _, rule := range catalog.Rules {
		ids = append(ids, rule.ID)
	}
	slices.Sort(ids)
	if !slices.Equal(ids, CategoryKeys()) {
		t.Fatalf("catalog IDs = %v, category keys = %v", ids, CategoryKeys())
	}
	for _, fixture := range []struct {
		path string
		want string
	}{
		{path: "node_modules", want: "node-modules"},
		{path: ".cache/pip", want: "pip-cache"},
		{path: "go/pkg/mod", want: "go-mod-cache"},
		{path: ".copilot/copilot-worktrees", want: "agent-worktrees"},
	} {
		category, ok := MatchDirectory(fixture.path)
		if !ok || category.Key != fixture.want {
			t.Errorf("MatchDirectory(%q) = (%q, %v), want %q", fixture.path, category.Key, ok, fixture.want)
		}
	}
}

func TestRuleDirectoryMatchersSupportExactOSPaths(t *testing.T) {
	rule := validFixtureRule()
	rule.Match = RuleMatch{ExactPaths: []RulePath{{OS: "any", Path: "/tmp/reclaimit-cache"}}}
	if !matchesDirectoryRule(rule, "/tmp/reclaimit-cache") {
		t.Fatal("exact OS path did not match")
	}
	if matchesDirectoryRule(rule, "/tmp/reclaimit-cache-child") {
		t.Fatal("exact path matched a prefix")
	}
	rule.Match = RuleMatch{PathSuffixes: []RulePath{{OS: "any", Path: "cache"}}}
	if !matchesDirectoryRule(rule, "/tmp/reclaimit/cache") {
		t.Fatal("path suffix did not match")
	}
	if matchesDirectoryRule(rule, "/tmp/reclaimit/cache-copy") {
		t.Fatal("path suffix matched a partial component")
	}
	if categoryForRule("missing").Key != "" {
		t.Fatal("unknown rule returned a category")
	}
}
