package scanner

import (
	"context"
	"os"
	"path/filepath"
)

type RuleListReport struct {
	RuleCatalogVersion int    `json:"rule_catalog_version"`
	Rules              []Rule `json:"rules"`
}

type RuleExplanation struct {
	RuleCatalogVersion int          `json:"rule_catalog_version"`
	Path               string       `json:"path"`
	RuleID             string       `json:"rule_id,omitempty"`
	Display            string       `json:"display,omitempty"`
	RiskLevel          string       `json:"risk_level,omitempty"`
	Matched            bool         `json:"matched"`
	EvidenceSatisfied  bool         `json:"evidence_satisfied"`
	Evidence           RuleEvidence `json:"evidence,omitempty"`
	Outcome            string       `json:"outcome"`
	Reason             string       `json:"reason"`
}

func ListRules(catalog RuleCatalog) RuleListReport {
	if catalog.Version == 0 {
		catalog = BuiltInRuleCatalog()
	}
	rules := make([]Rule, len(catalog.Rules))
	for i, rule := range catalog.Rules {
		rules[i] = cloneRule(rule)
	}
	return RuleListReport{RuleCatalogVersion: catalog.Version, Rules: rules}
}

func ExplainRulePath(ctx context.Context, path, root string, catalog RuleCatalog) (RuleExplanation, error) {
	if err := ctx.Err(); err != nil {
		return RuleExplanation{}, err
	}
	if catalog.Version == 0 {
		catalog = BuiltInRuleCatalog()
	}
	canonicalRoot, err := canonicalPath(root)
	if err != nil {
		return RuleExplanation{}, err
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(canonicalRoot, path)
	}
	canonicalTarget, err := canonicalPath(path)
	if err != nil {
		return RuleExplanation{}, err
	}
	result := RuleExplanation{RuleCatalogVersion: catalog.Version, Path: canonicalTarget, Outcome: "excluded"}
	if !pathWithinRoot(canonicalTarget, canonicalRoot) {
		result.Reason = "outside-scan-root"
		return result, nil
	}
	if issue := validateCandidateScope(Candidate{Path: canonicalTarget}, canonicalRoot); issue != nil {
		result.Reason = "unsafe-path-scope"
		return result, nil
	}
	info, err := os.Lstat(canonicalTarget)
	if err != nil {
		result.Reason = "path-unavailable"
		return result, nil
	}
	var category Category
	var matched bool
	if info.IsDir() {
		category, matched = MatchDirectoryWithEvidence(canonicalTarget, canonicalRoot, catalog)
	} else if info.Mode().IsRegular() {
		category, matched = MatchFileForCatalog(canonicalTarget, catalog)
	}
	if !matched {
		result.Reason = "no-matching-rule"
		return result, nil
	}
	rule, _ := ruleByID(catalog, category.Key)
	result.Matched = true
	result.RuleID = rule.ID
	result.Display = rule.Display
	result.RiskLevel = rule.RiskLevel
	result.Evidence = cloneRule(rule).Evidence
	if isProtectedUserDataPath(canonicalTarget) || hasProtectedMetadataComponent(canonicalTarget) {
		result.Reason = "protected-path"
		return result, nil
	}
	result.EvidenceSatisfied = hasCategoryEvidenceInCatalog(ctx, canonicalTarget, rule.ID, canonicalRoot, catalog)
	if !result.EvidenceSatisfied {
		result.Reason = "project-or-git-evidence-not-satisfied"
		return result, nil
	}
	if !IncludeCandidate(category, nil, nil, "balanced") {
		result.Reason = "requires-explicit-risk-opt-in"
		return result, nil
	}
	result.Outcome = "candidate"
	result.Reason = "rule-and-evidence-satisfied"
	return result, nil
}
