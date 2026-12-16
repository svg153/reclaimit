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
