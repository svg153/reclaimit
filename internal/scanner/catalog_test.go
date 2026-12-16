package scanner

import (
	"slices"
	"testing"
)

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
		"unsafe absolute path": func(r *Rule) { r.Match = RuleMatch{ExactPaths: []RulePath{{OS: "windows", Path: `C:\Users\..\cache`}}} },
		"invalid OS selector":  func(r *Rule) { r.Match = RuleMatch{PathSuffixes: []RulePath{{OS: "plan9", Path: "cache"}}} },
		"malformed extension":  func(r *Rule) { r.Match = RuleMatch{FileExtensions: []string{"*.tmp"}} },
		"unsafe artifact name": func(r *Rule) { r.Match = RuleMatch{DirectoryNames: []string{"../cache"}} },
		"missing matcher":      func(r *Rule) { r.Match = RuleMatch{} },
		"unsupported risk":     func(r *Rule) { r.RiskLevel = "delete" },
		"unsupported cost":     func(r *Rule) { r.Cost = "unknown" },
		"missing provenance":   func(r *Rule) { r.Provenance = "" },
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
