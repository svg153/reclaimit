package scanner

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
)

func builtInRuleByID(id string) (Rule, bool) {
	return ruleByID(builtInCatalogData, id)
}

func hasCategoryEvidence(ctx context.Context, path, category, root string) bool {
	return hasCategoryEvidenceInCatalog(ctx, path, category, root, builtInCatalogData)
}

func hasCategoryEvidenceInCatalog(ctx context.Context, path, category, root string, catalog RuleCatalog) bool {
	rule, ok := ruleByID(catalog, category)
	if !ok || !ruleNeedsEvidence(rule.Evidence) {
		return true
	}
	root = filepath.Clean(root)
	childEvidence := evidenceGroupMatches(path, rule.Evidence.ChildAny, rule.Evidence.ChildAll, rule.Evidence.ChildNone)
	if childEvidence && len(rule.Evidence.ChildAny)+len(rule.Evidence.ChildAll) > 0 {
		return evidenceIsUntracked(ctx, path, filepath.Dir(path), root, rule.Evidence)
	}
	for directory := filepath.Dir(path); ; directory = filepath.Dir(directory) {
		if evidenceGroupMatches(directory, rule.Evidence.ParentAny, rule.Evidence.ParentAll, rule.Evidence.ParentNone) && len(rule.Evidence.ParentAny)+len(rule.Evidence.ParentAll) > 0 {
			return evidenceIsUntracked(ctx, path, directory, root, rule.Evidence)
		}
		if directory == root || filepath.Dir(directory) == directory {
			return false
		}
	}
}

func categoryRequiresEvidence(category string) bool {
	rule, ok := builtInRuleByID(category)
	return ok && ruleNeedsEvidence(rule.Evidence)
}

func ruleNeedsEvidence(evidence RuleEvidence) bool {
	return len(evidence.ParentAny)+len(evidence.ParentAll)+len(evidence.ChildAny)+len(evidence.ChildAll) > 0
}

func evidenceGroupMatches(directory string, any, all, none []string) bool {
	for _, marker := range none {
		if regularFileExists(filepath.Join(directory, marker)) {
			return false
		}
	}
	if len(any) > 0 {
		found := false
		for _, marker := range any {
			if regularFileExists(filepath.Join(directory, marker)) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	for _, marker := range all {
		if !regularFileExists(filepath.Join(directory, marker)) {
			return false
		}
	}
	return len(any)+len(all) > 0
}

func regularFileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func evidenceIsUntracked(ctx context.Context, path, projectDir, root string, evidence RuleEvidence) bool {
	if evidence.RequireUntracked || evidence.ExcludeIgnored {
		return hasUntrackedEvidence(ctx, path, projectDir, root)
	}
	return true
}

// hasUntrackedEvidence excludes paths already tracked or ignored by a Git repository.
// A detected repository that Git cannot inspect is treated as unknown and kept.
func hasUntrackedEvidence(ctx context.Context, path, projectDir, scanRoot string) bool {
	for directory := projectDir; ; directory = filepath.Dir(directory) {
		gitMetadata := filepath.Join(directory, ".git")
		if _, err := os.Lstat(gitMetadata); err == nil {
			relative, err := filepath.Rel(directory, path)
			if err != nil {
				return false
			}
			// #nosec G204 -- fixed git subcommand; -- separates the filesystem path from options.
			tracked := exec.CommandContext(ctx, "git", "-C", directory, "ls-files", "-z", "--", relative)
			trackedOutput, err := tracked.Output()
			if err != nil || len(trackedOutput) > 0 {
				return false
			}
			// #nosec G204 -- fixed git subcommand; -- separates the filesystem path from options.
			ignored := exec.CommandContext(ctx, "git", "-C", directory, "check-ignore", "-q", "--", relative)
			if err := ignored.Run(); err == nil {
				return false
			} else if exitError, ok := err.(*exec.ExitError); !ok || exitError.ExitCode() != 1 {
				return false
			}
			return true
		} else if !os.IsNotExist(err) {
			return false
		}
		if directory == scanRoot || filepath.Dir(directory) == directory {
			return true
		}
	}
}
