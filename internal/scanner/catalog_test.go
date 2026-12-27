package scanner

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestLoadUserRulePackRejectsInvalidPackWithoutPartialRules(t *testing.T) {
	cases := map[string]string{
		"invalid json":             `{`,
		"trailing json":            `{"version":1,"rules":[{}]} {}`,
		"unknown fields":           `{"version":1,"unexpected":true,"rules":[{}]}`,
		"unsupported schema":       `{"version":2,"rules":[{"id":"user-cache"}]}`,
		"empty pack":               `{"version":1,"rules":[]}`,
		"duplicate IDs":            `{"version":1,"rules":[{"id":"user-cache"},{"id":"user-cache"}]}`,
		"built-in collision":       `{"version":1,"rules":[{"id":"rust-target"}]}`,
		"unsafe glob":              `{"version":1,"rules":[{"id":"user-cache","display":"cache","description":"cache","safety_note":"review first","risk_level":"review","cost":"medium","regeneration":"tool recreates it","provenance":"local pack","match":{"directory_names":["cache*"],"parent_any":["package.json"]}}]}`,
		"file extension matcher":   `{"version":1,"rules":[{"id":"user-cache","display":"cache","description":"cache","safety_note":"review first","risk_level":"review","cost":"medium","regeneration":"tool recreates it","provenance":"local pack","match":{"file_extensions":[".cache"]},"evidence":{"parent_any":["package.json"]}}]}`,
		"risk downgrade":           `{"version":1,"rules":[{"id":"user-cache","display":"cache","description":"cache","safety_note":"review first","risk_level":"low","cost":"medium","regeneration":"tool recreates it","provenance":"local pack","match":{"directory_names":["cache"]},"evidence":{"parent_any":["package.json"]}}]}`,
		"missing evidence":         `{"version":1,"rules":[{"id":"user-cache","display":"cache","description":"cache","safety_note":"review first","risk_level":"review","cost":"medium","regeneration":"tool recreates it","provenance":"local pack","match":{"directory_names":["cache"]}}]}`,
		"unsafe project marker":    `{"version":1,"rules":[{"id":"user-cache","display":"cache","description":"cache","safety_note":"review first","risk_level":"review","cost":"medium","regeneration":"tool recreates it","provenance":"local pack","match":{"directory_names":["cache"]},"evidence":{"parent_any":["id_rsa"]}}]}`,
		"unsafe project extension": `{"version":1,"rules":[{"id":"user-cache","display":"cache","description":"cache","safety_note":"review first","risk_level":"review","cost":"medium","regeneration":"tool recreates it","provenance":"local pack","match":{"directory_names":["cache"]},"evidence":{"parent_file_extensions":[".secret"]}}]}`,
		"child marker only":        `{"version":1,"rules":[{"id":"user-cache","display":"cache","description":"cache","safety_note":"review first","risk_level":"review","cost":"medium","regeneration":"tool recreates it","provenance":"local pack","match":{"directory_names":["cache"]},"evidence":{"child_any":["CACHEDIR.TAG"]}}]}`,
		"invalid metadata":         `{"version":1,"rules":[{"id":"bad/id","display":"cache","description":"cache","safety_note":"review first","risk_level":"review","cost":"medium","regeneration":"tool recreates it","provenance":"local pack","match":{"directory_names":["cache"]},"evidence":{"parent_any":["package.json"]}}]}`,
	}
	for name, contents := range cases {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "rules.json")
			if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
				t.Fatal(err)
			}
			_, err := LoadUserRulePack(path)
			if err == nil {
				t.Fatal("LoadUserRulePack() accepted invalid pack")
			}
		})
	}
}

func TestLoadUserRulePackReportsMissingFile(t *testing.T) {
	if _, err := LoadUserRulePack(filepath.Join(t.TempDir(), "missing.json")); err == nil {
		t.Fatal("LoadUserRulePack() on missing file should fail")
	}
}

func TestLoadUserRulePackAddsReviewOnlyLiteralRules(t *testing.T) {
	pack := UserRulePack{Version: UserRulePackVersion, Rules: []Rule{{
		ID: "team-cache", Display: "Team cache", Description: "Tool cache", SafetyNote: "Review before removal",
		RiskLevel: RiskReview, Cost: "medium", Regeneration: "Recreated by the tool", Provenance: "local rule pack",
		Match:    RuleMatch{DirectoryNames: []string{"tool-cache"}},
		Evidence: RuleEvidence{ParentFileExtensions: []string{".csproj"}, RequireUntracked: true, ExcludeIgnored: true},
	}}}
	contents, err := json.Marshal(pack)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "rules.json")
	if err := os.WriteFile(path, contents, 0o600); err != nil {
		t.Fatal(err)
	}
	catalog, err := LoadUserRulePack(path)
	if err != nil {
		t.Fatalf("LoadUserRulePack() error = %v", err)
	}
	if catalog.Version != RuleCatalogVersion || len(catalog.Rules) != len(BuiltInRuleCatalog().Rules)+1 {
		t.Fatalf("effective catalog version/rule count = %d/%d", catalog.Version, len(catalog.Rules))
	}
	rule, ok := ruleByID(catalog, "team-cache")
	if !ok || rule.RiskLevel != RiskReview || !rule.Evidence.RequireUntracked || !rule.Evidence.ExcludeIgnored || !slices.Contains(rule.Evidence.ParentFileExtensions, ".csproj") {
		t.Fatalf("custom rule did not retain review/evidence floor: %+v", rule)
	}
}

func TestValidateRuleCatalogRejectsUnsafeRules(t *testing.T) {
	cases := map[string]func(*RuleCatalog){
		"malformed ID":   func(c *RuleCatalog) { c.Rules[0].ID = "../node-modules" },
		"duplicate ID":   func(c *RuleCatalog) { c.Rules = append(c.Rules, c.Rules[0]) },
		"unsafe glob":    func(c *RuleCatalog) { c.Rules[0].Match.Globs = []string{"**/node_modules/**"} },
		"path traversal": func(c *RuleCatalog) { c.Rules[0].Match.PathSuffixes = []RulePath{{OS: "any", Path: "../node_modules"}} },
		"risk downgrade": func(c *RuleCatalog) {
			for i := range c.Rules {
				if c.Rules[i].ID == "agent-worktrees" {
					c.Rules[i].RiskLevel = RiskLow
				}
			}
		},
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			catalog := BuiltInRuleCatalog()
			mutate(&catalog)
			if err := validateRuleCatalog(catalog, immutableRiskFloor); err == nil {
				t.Fatal("expected catalog validation error")
			}
		})
	}
}

func TestValidateRuleCatalogRejectsInvalidMetadataAndPaths(t *testing.T) {
	cases := map[string]func(*Rule){
		"unsafe absolute path":       func(r *Rule) { r.Match = RuleMatch{ExactPaths: []RulePath{{OS: "windows", Path: `C:\Users\..\cache`}}} },
		"invalid OS selector":        func(r *Rule) { r.Match = RuleMatch{PathSuffixes: []RulePath{{OS: "plan9", Path: "cache"}}} },
		"malformed extension":        func(r *Rule) { r.Match = RuleMatch{FileExtensions: []string{"*.tmp"}} },
		"unsafe artifact name":       func(r *Rule) { r.Match = RuleMatch{DirectoryNames: []string{"../cache"}} },
		"malformed parent extension": func(r *Rule) { r.Evidence.ParentFileExtensions = []string{"csproj"} },
		"missing matcher":            func(r *Rule) { r.Match = RuleMatch{} },
		"unsupported risk":           func(r *Rule) { r.RiskLevel = "delete" },
		"unsupported cost":           func(r *Rule) { r.Cost = "unknown" },
		"missing provenance":         func(r *Rule) { r.Provenance = "" },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			rule := validFixtureRule()
			mutate(&rule)
			if err := validateRuleCatalog(RuleCatalog{Version: RuleCatalogVersion, Rules: []Rule{rule}}, nil); err == nil {
				t.Fatal("expected invalid rule rejection")
			}
		})
	}
}

func TestValidateRuleCatalogRejectsInvalidVersionsAndEmptyCatalog(t *testing.T) {
	for _, catalog := range []RuleCatalog{
		{Version: RuleCatalogVersion + 1, Rules: []Rule{validFixtureRule()}},
		{Version: RuleCatalogVersion},
	} {
		if err := validateRuleCatalog(catalog, nil); err == nil {
			t.Fatalf("expected invalid catalog rejection: %+v", catalog)
		}
	}
}

func TestValidateRuleCatalogAcceptsSupportedPathAndEvidenceSchema(t *testing.T) {
	catalog := BuiltInRuleCatalog()
	if err := validateRuleCatalog(catalog, immutableRiskFloor); err != nil {
		t.Fatalf("built-in catalog is invalid: %v", err)
	}
	pythonVenv, ok := ruleByID(catalog, "python-venv")
	if !ok {
		t.Fatal("python-venv rule is missing")
	}
	if !slices.Contains(pythonVenv.Evidence.ChildAny, "pyvenv.cfg") || len(pythonVenv.Evidence.ParentAny) == 0 || !pythonVenv.Evidence.RequireUntracked || !pythonVenv.Evidence.ExcludeIgnored {
		t.Fatalf("python-venv evidence contract = %+v", pythonVenv.Evidence)
	}
	if len(pythonVenv.Match.ExactPaths) != 0 || pythonVenv.Cost == "" || pythonVenv.Regeneration == "" || pythonVenv.Provenance == "" {
		t.Fatalf("python-venv schema metadata is incomplete: %+v", pythonVenv)
	}
	validExactPath := Rule{ID: "absolute-cache", Display: "cache", Description: "cache", SafetyNote: "cache", RiskLevel: RiskLow, Cost: "low", Regeneration: "rebuild", Provenance: "fixture", Match: RuleMatch{ExactPaths: []RulePath{{OS: "windows", Path: `C:\Users\sample\cache`}}}}
	if err := validateRuleCatalog(RuleCatalog{Version: RuleCatalogVersion, Rules: []Rule{validExactPath}}, nil); err != nil {
		t.Fatalf("valid exact OS path was rejected: %v", err)
	}
}

func validFixtureRule() Rule {
	return Rule{ID: "absolute-cache", Display: "cache", Description: "cache", SafetyNote: "cache", RiskLevel: RiskLow, Cost: "low", Regeneration: "rebuild", Provenance: "fixture", Match: RuleMatch{DirectoryNames: []string{"cache"}}}
}

func TestBuiltInRuleCatalogReturnsIndependentCopy(t *testing.T) {
	first := BuiltInRuleCatalog()
	first.Rules[0].ID = "changed"
	if BuiltInRuleCatalog().Rules[0].ID == "changed" {
		t.Fatal("mutating returned catalog changed built-in catalog")
	}
}
