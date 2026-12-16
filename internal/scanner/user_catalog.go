package scanner

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"
)

const UserRulePackVersion = 1

// UserRulePack is an explicitly selected, local-only set of additive rules.
type UserRulePack struct {
	Version int    `json:"version"`
	Rules   []Rule `json:"rules"`
}

// LoadUserRulePack validates the complete pack before returning an effective
// catalog. Built-ins remain first and authoritative; custom rules are review-only.
func LoadUserRulePack(path string) (RuleCatalog, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return RuleCatalog{}, fmt.Errorf("read rule pack: %w", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var pack UserRulePack
	if err := decoder.Decode(&pack); err != nil {
		return RuleCatalog{}, fmt.Errorf("decode rule pack: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return RuleCatalog{}, fmt.Errorf("decode rule pack: expected one JSON value")
	}
	if pack.Version != UserRulePackVersion {
		return RuleCatalog{}, fmt.Errorf("unsupported user rule pack version %d", pack.Version)
	}
	if len(pack.Rules) == 0 {
		return RuleCatalog{}, fmt.Errorf("user rule pack must contain at least one rule")
	}
	seen := make(map[string]struct{}, len(pack.Rules))
	for i := range pack.Rules {
		rule := &pack.Rules[i]
		if _, exists := seen[rule.ID]; exists {
			return RuleCatalog{}, fmt.Errorf("duplicate user rule ID %q", rule.ID)
		}
		seen[rule.ID] = struct{}{}
		if _, exists := ruleByID(builtInCatalogData, rule.ID); exists {
			return RuleCatalog{}, fmt.Errorf("user rule ID %q conflicts with a built-in rule", rule.ID)
		}
		if rule.RiskLevel != RiskReview {
			return RuleCatalog{}, fmt.Errorf("user rule %q must use review risk", rule.ID)
		}
		if len(rule.Match.FileExtensions)+len(rule.Match.ExactPaths)+len(rule.Match.PathSuffixes)+len(rule.Match.Globs) > 0 {
			return RuleCatalog{}, fmt.Errorf("user rule %q may only match literal directory and file names", rule.ID)
		}
		if !hasSafeProjectMarker(rule.Evidence.ParentAny, rule.Evidence.ParentAll, rule.Evidence.ParentFileExtensions) {
			return RuleCatalog{}, fmt.Errorf("user rule %q requires a recognized project manifest marker", rule.ID)
		}
		rule.Evidence.RequireUntracked = true
		rule.Evidence.ExcludeIgnored = true
		rule.Provenance = "local user rule pack"
	}
	sort.Slice(pack.Rules, func(i, j int) bool { return pack.Rules[i].ID < pack.Rules[j].ID })
	custom := RuleCatalog{Version: RuleCatalogVersion, Rules: pack.Rules}
	if err := validateRuleCatalog(custom, nil); err != nil {
		return RuleCatalog{}, fmt.Errorf("validate user rule pack: %w", err)
	}
	effective := BuiltInRuleCatalog()
	for _, rule := range pack.Rules {
		effective.Rules = append(effective.Rules, cloneRule(rule))
	}
	return effective, nil
}

func hasSafeProjectMarker(parentAny, parentAll, parentFileExtensions []string) bool {
	for _, marker := range append(append([]string(nil), parentAny...), parentAll...) {
		if isProjectMarker(marker) {
			return true
		}
	}
	for _, extension := range parentFileExtensions {
		switch extension {
		case ".csproj", ".fsproj", ".vbproj", ".sln", ".slnx", ".tf":
			return true
		}
	}
	return false
}
