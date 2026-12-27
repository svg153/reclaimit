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

func TestBuiltInEcosystemRulesAreNarrowAndReviewOnly(t *testing.T) {
	catalog := BuiltInRuleCatalog()
	for _, id := range []string{"maven-target", "dotnet-build-output", "cmake-generated-metadata", "terraform-provider-cache"} {
		rule, ok := ruleByID(catalog, id)
		if !ok {
			t.Errorf("catalog is missing %q", id)
			continue
		}
		if rule.RiskLevel != RiskReview || !rule.Evidence.RequireUntracked || !rule.Evidence.ExcludeIgnored {
			t.Errorf("%s safety contract = risk %q, evidence %+v", id, rule.RiskLevel, rule.Evidence)
		}
		if rule.Provenance == "" || rule.Regeneration == "" || rule.Cost == "" {
			t.Errorf("%s is missing provenance or regeneration metadata: %+v", id, rule)
		}
	}
	terraform, _ := ruleByID(catalog, "terraform-provider-cache")
	if len(terraform.Match.PathSuffixes) != 1 || terraform.Match.PathSuffixes[0].Path != ".terraform/providers" {
		t.Fatalf("Terraform matcher must stay scoped to .terraform/providers: %+v", terraform.Match)
	}
	if category, ok := MatchDirectory("generic/build"); !ok || category.Key != "js-build" {
		t.Fatalf("existing build category changed: (%+v, %v)", category, ok)
	}
}

func TestAgentArtifactPathsAreExactAndOptIn(t *testing.T) {
	catalog := BuiltInRuleCatalog()
	paths := []struct {
		category string
		path     string
	}{
		{category: "agent-worktrees", path: "/home/user/.copilot/copilot-worktrees"},
		{category: "agent-worktrees", path: "/home/user/.codex/worktrees"},
		{category: "agent-worktrees", path: "/home/user/.claude/worktrees"},
		{category: "agent-worktrees", path: "/home/user/.cursor/worktrees"},
		{category: "agent-worktrees", path: "/home/user/.opencode/worktrees"},
		{category: "agent-worktrees", path: "/home/user/.local/share/opencode/worktree"},
		{category: "agent-session-state", path: "/home/user/.copilot/history-session-state"},
		{category: "agent-session-state", path: "/home/user/.claude/projects"},
		{category: "agent-session-state", path: "/home/user/.claude/file-history"},
		{category: "agent-session-state", path: "/home/user/.cursor/chats"},
		{category: "agent-session-state", path: "/home/user/.cursor/ai-tracking"},
		{category: "agent-session-state", path: "/home/user/.local/share/opencode/storage"},
		{category: "agent-session-state", path: "/home/user/.local/share/opencode/snapshot"},
		{category: "agent-plugin-cache", path: "/home/user/.claude/plugins/cache"},
		{category: "agent-plugin-cache", path: "/home/user/.codex/plugins/cache"},
		{category: "agent-tool-cache", path: "/home/user/.cache/opencode"},
		{category: "agent-tool-cache", path: "/home/user/.codex/cache"},
		{category: "vscode-vsix-cache", path: "/home/user/Library/Application Support/Cursor/CachedExtensionVSIXs"},
	}
	for _, fixture := range paths {
		category, matched := MatchDirectoryForCatalog(fixture.path, catalog)
		if !matched || category.Key != fixture.category {
			t.Errorf("MatchDirectoryForCatalog(%q) = (%q, %v), want %q", fixture.path, category.Key, matched, fixture.category)
			continue
		}
		wantDefault := fixture.category != "agent-worktrees" && fixture.category != "agent-session-state"
		if got := IncludeCandidate(category, nil, nil, "balanced"); got != wantDefault {
			t.Errorf("default inclusion for %q = %v, want %v", fixture.path, got, wantDefault)
		}
	}
	for _, path := range []string{
		"/home/user/.claude/projects-copy",
		"/home/user/.cursor/worktree-copy",
		"/home/user/.opencode/other",
		"/home/user/.claude",
		"/home/user/.local/share/claude/versions",
		"/home/user/.local/share/cursor-agent/versions",
		"/home/user/.copilot/pkg/universal",
	} {
		if _, matched := MatchDirectoryForCatalog(path, catalog); matched {
			t.Errorf("unrelated path %q matched an agent rule", path)
		}
	}
}

func TestBuiltInRuleCatalogVersionTracksNewPolicies(t *testing.T) {
	if RuleCatalogVersion != 2 || BuiltInRuleCatalog().Version != 2 {
		t.Fatalf("built-in catalog version = constant %d, catalog %d, want 2 after ecosystem/agent rules", RuleCatalogVersion, BuiltInRuleCatalog().Version)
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
