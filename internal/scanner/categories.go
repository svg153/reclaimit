package scanner

import (
	"fmt"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

var categories = categoriesFromCatalog(builtInCatalogData)

func categoriesFromCatalog(catalog RuleCatalog) []Category {
	categories := make([]Category, 0, len(catalog.Rules))
	for _, rule := range catalog.Rules {
		category := Category{Key: rule.ID, Display: rule.Display, Description: rule.Description, SafetyNote: rule.SafetyNote, RiskLevel: rule.RiskLevel, DirectoryNames: map[string]struct{}{}, DirectoryPaths: map[string]struct{}{}, FileExtensions: map[string]struct{}{}}
		for _, name := range rule.Match.DirectoryNames {
			category.DirectoryNames[name] = struct{}{}
		}
		for _, path := range append(append([]RulePath{}, rule.Match.ExactPaths...), rule.Match.PathSuffixes...) {
			category.DirectoryPaths[filepath.Clean(filepath.FromSlash(path.Path))] = struct{}{}
		}
		for _, ext := range rule.Match.FileExtensions {
			category.FileExtensions[ext] = struct{}{}
		}
		for _, name := range rule.Match.FileNames {
			category.FileExtensions[name] = struct{}{}
		}
		categories = append(categories, category)
	}
	return categories
}

func IncludeRiskProfile(category Category, profile string) bool {
	return EvaluatePolicy(PolicyInput{Risk: policyRisk(category.RiskLevel), Activity: ActivityUnknown, Cost: CostUnknown, Profile: legacyProfile(profile)}).Included
}

// IncludeCandidate combines the category include/exclude filters with the risk
// profile. Opt-in categories never pass the profile filters on their own; they
// are considered only when explicitly listed in the include set.
func IncludeCandidate(category Category, includeSet, excludeSet map[string]struct{}, profile string) bool {
	if !IncludeCategory(category.Key, includeSet, excludeSet) {
		return false
	}
	_, explicit := includeSet[category.Key]
	decision := EvaluatePolicy(PolicyInput{Risk: policyRisk(category.RiskLevel), Activity: ActivityUnknown, Cost: CostUnknown, Profile: legacyProfile(profile), ExplicitlySelected: explicit})
	return decision.Included
}

func policyRisk(value string) PolicyRisk {
	switch value {
	case RiskLow:
		return PolicyRiskLow
	case RiskReview:
		return PolicyRiskReview
	case RiskOptIn:
		return PolicyRiskOptIn
	default:
		return PolicyRiskUnknown
	}
}

func legacyProfile(value string) PolicyProfile {
	if value == "" {
		return ProfileBalanced
	}
	return PolicyProfile(value)
}

func validateRiskProfile(profile string) error {
	switch profile {
	case "", "conservative", "balanced", "expanded":
		return nil
	default:
		return fmt.Errorf("unknown risk profile %q (supported: conservative, balanced, expanded)", profile)
	}
}

func IncludeCategory(category string, includeSet, excludeSet map[string]struct{}) bool {
	if _, blocked := excludeSet[category]; blocked {
		return false
	}
	if len(includeSet) == 0 {
		return true
	}
	_, allowed := includeSet[category]
	return allowed
}

// CategoryKeys returns the stable, sorted set accepted by category filters.
func CategoryKeys() []string {
	return CategoryKeysForCatalog(builtInCatalogData)
}

func CategoryKeysForCatalog(catalog RuleCatalog) []string {
	categories := categoriesFromCatalog(catalog)
	keys := make([]string, 0, len(categories))
	for _, category := range categories {
		keys = append(keys, category.Key)
	}
	sort.Strings(keys)
	return keys
}

func validateCategoryFilters(include, exclude []string) error {
	return validateCategoryFiltersForCatalog(include, exclude, builtInCatalogData)
}

func validateCategoryFiltersForCatalog(include, exclude []string, catalog RuleCatalog) error {
	keys := CategoryKeysForCatalog(catalog)
	known := ListToSet(keys)
	for _, filter := range append(append([]string{}, include...), exclude...) {
		if _, ok := known[filter]; !ok {
			return fmt.Errorf("unknown category %q (supported: %s)", filter, strings.Join(keys, ", "))
		}
	}
	return nil
}

func MatchDirectory(path string) (Category, bool) {
	return MatchDirectoryForCatalog(path, builtInCatalogData)
}

func MatchDirectoryForCatalog(path string, catalog RuleCatalog) (Category, bool) {
	for _, rule := range catalog.Rules {
		if matchesDirectoryRule(rule, path) {
			return categoryFromRule(rule), true
		}
	}
	return Category{}, false
}

func MatchDirectoryWithEvidence(path, root string, catalog RuleCatalog) (Category, bool) {
	var fallback Category
	fallbackFound := false
	for _, rule := range catalog.Rules {
		if !matchesDirectoryRule(rule, path) {
			continue
		}
		category := categoryFromRule(rule)
		if !fallbackFound {
			fallback = category
			fallbackFound = true
		}
		if !ruleNeedsEvidence(rule.Evidence) || hasProjectMarkerEvidence(path, root, rule.Evidence) {
			return category, true
		}
	}
	return fallback, fallbackFound
}

func categoryFromRule(rule Rule) Category {
	return categoriesFromCatalog(RuleCatalog{Version: RuleCatalogVersion, Rules: []Rule{rule}})[0]
}

func matchesDirectoryRule(rule Rule, path string) bool {
	name := filepath.Base(path)
	for _, directoryName := range rule.Match.DirectoryNames {
		if name == directoryName {
			return true
		}
	}
	for _, exactPath := range rule.Match.ExactPaths {
		if pathMatchesOS(exactPath.OS) && samePath(path, exactPath.Path) {
			return true
		}
	}
	for _, suffix := range rule.Match.PathSuffixes {
		if pathMatchesOS(suffix.OS) && hasPathSuffix(path, suffix.Path) {
			return true
		}
	}
	return false
}

func categoryForRule(id string) Category {
	for _, category := range categories {
		if category.Key == id {
			return category
		}
	}
	return Category{}
}

func samePath(left, right string) bool {
	left = filepath.Clean(left)
	right = filepath.Clean(right)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(left, right)
	}
	return left == right
}

func pathMatchesOS(ruleOS string) bool {
	return ruleOS == "any" || ruleOS == runtime.GOOS
}

func hasPathSuffix(path, suffix string) bool {
	path = filepath.ToSlash(filepath.Clean(path))
	suffix = strings.Trim(filepath.ToSlash(filepath.Clean(suffix)), "/")
	return path == suffix || strings.HasSuffix(path, "/"+suffix)
}

func MatchFile(path string) (Category, bool) {
	return MatchFileForCatalog(path, builtInCatalogData)
}

func MatchFileForCatalog(path string, catalog RuleCatalog) (Category, bool) {
	ext := filepath.Ext(path)
	name := filepath.Base(path)
	for _, rule := range catalog.Rules {
		for _, fileName := range rule.Match.FileNames {
			if name == fileName {
				return categoryFromRule(rule), true
			}
		}
		for _, extension := range rule.Match.FileExtensions {
			if ext != "" && len(ext) > 1 && strings.EqualFold(ext, extension) {
				return categoryFromRule(rule), true
			}
		}
	}

	return Category{}, false
}
