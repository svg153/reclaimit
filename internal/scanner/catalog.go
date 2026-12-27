package scanner

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
)

const RuleCatalogVersion = 2

type RuleCatalog struct {
	Version int    `json:"version"`
	Rules   []Rule `json:"rules"`
}

type Rule struct {
	ID           string       `json:"id"`
	Display      string       `json:"display"`
	Description  string       `json:"description"`
	SafetyNote   string       `json:"safety_note"`
	RiskLevel    string       `json:"risk_level"`
	Cost         string       `json:"cost"`
	Regeneration string       `json:"regeneration"`
	Provenance   string       `json:"provenance"`
	Match        RuleMatch    `json:"match"`
	Evidence     RuleEvidence `json:"evidence"`
}

type RuleMatch struct {
	DirectoryNames []string   `json:"directory_names,omitempty"`
	FileNames      []string   `json:"file_names,omitempty"`
	FileExtensions []string   `json:"file_extensions,omitempty"`
	ExactPaths     []RulePath `json:"exact_paths,omitempty"`
	PathSuffixes   []RulePath `json:"path_suffixes,omitempty"`
	Globs          []string   `json:"globs,omitempty"`
}

type RulePath struct {
	OS   string `json:"os"`
	Path string `json:"path"`
}

type RuleEvidence struct {
	ParentAny            []string `json:"parent_any,omitempty"`
	ParentAll            []string `json:"parent_all,omitempty"`
	ParentNone           []string `json:"parent_none,omitempty"`
	ParentFileExtensions []string `json:"parent_file_extensions,omitempty"`
	ChildAny             []string `json:"child_any,omitempty"`
	ChildAll             []string `json:"child_all,omitempty"`
	ChildNone            []string `json:"child_none,omitempty"`
	RequireUntracked     bool     `json:"require_untracked,omitempty"`
	ExcludeIgnored       bool     `json:"exclude_ignored,omitempty"`
}

var ruleIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// immutableRiskFloor records the minimum risk for existing rules. Rule data
// may raise a risk level but cannot lower this safety floor.
var immutableRiskFloor = map[string]string{
	"js-build": RiskReview, "generic-cache": RiskReview, "pipx-data": RiskReview,
	"macos-trash": RiskReview, "pnpm-store": RiskReview, "vscode-vsix-cache": RiskReview,
	"agent-plugin-cache": RiskReview, "agent-tool-cache": RiskReview,
	"agent-worktrees": RiskOptIn, "agent-session-state": RiskOptIn,
}

var builtInCatalogData = RuleCatalog{Version: RuleCatalogVersion, Rules: []Rule{
	withEvidence(dirRule("node-modules", "node_modules", "JavaScript dependencies that are safe to reinstall from lockfiles.", RiskLow, "low", "Reinstall dependencies from the project lockfile.", "Built-in ReclaimIt category catalog.", "node_modules"), RuleEvidence{ParentAny: []string{"package.json", "package-lock.json", "npm-shrinkwrap.json", "yarn.lock", "pnpm-lock.yaml", "bun.lock", "bun.lockb"}, RequireUntracked: true, ExcludeIgnored: true}),
	withEvidence(dirRule("python-venv", ".venv / venv", "Python virtual environments that can usually be recreated from requirements or pyproject files.", RiskLow, "medium", "Recreate the environment from a project manifest.", "Built-in ReclaimIt category catalog.", ".venv", "venv"), RuleEvidence{ParentAny: []string{"pyproject.toml", "requirements.txt", "Pipfile", "environment.yml"}, ChildAny: []string{"pyvenv.cfg"}, RequireUntracked: true, ExcludeIgnored: true}),
	dirRule("python-cache", "__pycache__", "Compiled Python caches that are regenerated automatically.", RiskLow, "low", "Python regenerates bytecode when modules are imported.", "Built-in ReclaimIt category catalog.", "__pycache__"),
	fileRule("python-bytecode", "*.pyc", "Compiled Python bytecode files regenerated on demand.", RiskLow, "low", "Python regenerates bytecode when modules are imported.", "Built-in ReclaimIt category catalog.", ".pyc", ".pyo"),
	dirRule("pytest-cache", ".pytest_cache", "Pytest execution cache that is safe to remove.", RiskLow, "low", "Pytest recreates its cache during test runs.", "Built-in ReclaimIt category catalog.", ".pytest_cache"),
	dirRule("mypy-cache", ".mypy_cache", "Mypy cache that is safe to remove.", RiskLow, "low", "Mypy recreates its cache during type checks.", "Built-in ReclaimIt category catalog.", ".mypy_cache"),
	dirRule("tox", ".tox", "Tox virtualenvs that can be recreated.", RiskLow, "medium", "Recreate environments with the project tox configuration.", "Built-in ReclaimIt category catalog.", ".tox"),
	withEvidence(dirRule("js-build", "dist / build", "Build artifacts that can be regenerated from source.", RiskReview, "medium", "Rebuild from the project source and build configuration.", "Built-in ReclaimIt category catalog.", "dist", "build"), RuleEvidence{ParentAny: []string{"package.json", "go.mod", "pyproject.toml", "pom.xml", "build.gradle", "build.gradle.kts", "Makefile", "CMakeLists.txt"}, RequireUntracked: true, ExcludeIgnored: true}),
	withEvidence(dirRule("dotnet-build-output", ".NET bin / obj output", "Generated .NET build and intermediate output; inspect before removal because builds may be costly.", RiskReview, "medium", "Rebuild from the project file; `dotnet clean` removes generated build output.", ".NET CLI reference (`dotnet clean`); see docs/poo-rule-catalog-research.md.", "bin", "obj"), RuleEvidence{ParentFileExtensions: []string{".csproj", ".fsproj", ".vbproj", ".sln", ".slnx"}, RequireUntracked: true, ExcludeIgnored: true}),
	withEvidence(dirRule("cmake-generated-metadata", "CMake generated metadata", "CMakeFiles contains generated build-system metadata rather than the complete build output.", RiskReview, "medium", "Regenerate by configuring the build directory with CMake from its source tree.", "CMake command-line manual; see docs/poo-rule-catalog-research.md.", "CMakeFiles"), RuleEvidence{ParentAny: []string{"CMakeCache.txt"}, RequireUntracked: true, ExcludeIgnored: true}),
	withEvidence(suffixRule("terraform-provider-cache", "Terraform provider plugins", "Downloaded provider binaries in Terraform's initialized working directory; module source and state are excluded.", RiskReview, "high", "Re-run `terraform init` with the committed dependency lock file to install providers.", "Terraform init and dependency lock file documentation; see docs/poo-rule-catalog-research.md.", ".terraform/providers"), RuleEvidence{ParentAll: []string{".terraform.lock.hcl"}, ParentFileExtensions: []string{".tf"}, RequireUntracked: true, ExcludeIgnored: true}),
	withEvidence(dirRule("rust-target", "target", "Rust build output that cargo rebuilds.", RiskLow, "medium", "Cargo rebuilds target output from source.", "Built-in ReclaimIt category catalog.", "target"), RuleEvidence{ParentAny: []string{"Cargo.toml"}, RequireUntracked: true, ExcludeIgnored: true}),
	withEvidence(dirRule("maven-target", "Maven target output", "Maven project output, which may contain generated classes, test reports, and packaged artifacts.", RiskReview, "medium", "Regenerate with the project build; `mvn clean` removes target output.", "Apache Maven CLI reference (`mvn clean`); see docs/poo-rule-catalog-research.md.", "target"), RuleEvidence{ParentAny: []string{"pom.xml"}, RequireUntracked: true, ExcludeIgnored: true}),
	dirRule("next-cache", ".next / .nuxt", "Frontend framework build caches.", RiskLow, "medium", "Rebuild with the project's frontend framework.", "Built-in ReclaimIt category catalog.", ".next", ".nuxt"),
	dirRule("generic-cache", ".cache", "Generic caches. Review first because some tools keep useful offline assets here.", RiskReview, "high", "Regeneration depends on the application; offline assets may need to be downloaded again.", "Built-in ReclaimIt category catalog.", ".cache"),
	suffixRule("bun-cache", "~/.bun/install/cache", "Bun download cache. Packages are downloaded again when needed.", RiskLow, "medium", "Bun downloads packages again when needed.", "Built-in ReclaimIt category catalog.", ".bun/install/cache"),
	suffixRule("pip-cache", "~/.cache/pip", "pip download and wheel cache. Packages are downloaded again when needed.", RiskLow, "medium", "pip downloads packages again when needed.", "Built-in ReclaimIt category catalog.", ".cache/pip"),
	suffixRule("pipx-data", "~/.local/pipx", "pipx-managed applications and environments. Removing this requires reinstalling those applications.", RiskReview, "high", "Reinstall the applications and environments with pipx.", "Built-in ReclaimIt category catalog.", ".local/pipx"),
	fileNameRule("ds-store", ".DS_Store", "macOS desktop storage file that is regenerated automatically.", RiskLow, "low", "macOS recreates desktop metadata as needed.", "Built-in ReclaimIt category catalog.", ".DS_Store"),
	dirRule("spotlight-index", ".Spotlight-V100", "macOS Spotlight indexing database.", RiskLow, "high", "Spotlight rebuilds the index over time.", "Built-in ReclaimIt category catalog.", ".Spotlight-V100"),
	dirRule("macos-trash", ".Trashes", "macOS trash folder.", RiskReview, "high", "Restore or empty items through Finder before removing trash data.", "Built-in ReclaimIt category catalog.", ".Trashes"),
	suffixRule("npm-cache", "npm cache", "npm download and npx cache. Packages are downloaded again when needed.", RiskLow, "medium", "npm downloads packages again when needed.", "Field evidence (2026-11-25), docs/field-evidence-2026-11-25.md.", "AppData/Local/npm-cache", ".npm/_cacache", ".npm/_npx"),
	suffixRule("go-mod-cache", "Go module cache", "Go module download cache. Modules are downloaded again by go commands and removed with `go clean -modcache`.", RiskLow, "medium", "Go downloads modules again; `go clean -modcache` removes this cache.", "Field evidence (2026-11-25), docs/field-evidence-2026-11-25.md.", "go/pkg/mod"),
	suffixRule("uv-cache", "uv cache", "uv package cache. Packages are downloaded again on the next sync or install.", RiskLow, "medium", "uv downloads packages again on the next sync or install.", "Field evidence (2026-11-25), docs/field-evidence-2026-11-25.md.", ".cache/uv", "AppData/Local/uv/cache"),
	suffixRule("playwright-browsers", "Playwright browsers", "Browser binaries installed by Playwright. Reinstall with `npx playwright install`.", RiskLow, "high", "Reinstall browsers with Playwright's installer.", "Field evidence (2026-11-25), docs/field-evidence-2026-11-25.md.", ".cache/ms-playwright", "AppData/Local/ms-playwright"),
	suffixRule("puppeteer-cache", "Puppeteer browsers", "Browser binaries downloaded by Puppeteer. Downloaded again on demand.", RiskLow, "high", "Puppeteer downloads browser binaries again on demand.", "Field evidence (2026-11-25), docs/field-evidence-2026-11-25.md.", ".cache/puppeteer"),
	suffixRule("pre-commit-cache", "pre-commit cache", "pre-commit hook environments. Cloned and rebuilt automatically on the next hook run.", RiskLow, "medium", "pre-commit clones and rebuilds hook environments on demand.", "Field evidence (2026-11-25), docs/field-evidence-2026-11-25.md.", ".cache/pre-commit"),
	suffixRule("pnpm-store", "pnpm store", "pnpm content-addressable store. node_modules directories may be hard-linked into it; prefer `pnpm store prune` over deleting the store.", RiskReview, "high", "Prefer `pnpm store prune` to reclaim unreferenced package content.", "Field evidence (2026-11-25), docs/field-evidence-2026-11-25.md.", ".local/share/pnpm/store", "Library/pnpm/store", "AppData/Local/pnpm/store"),
	suffixRule("vscode-vsix-cache", "VS Code extension VSIX cache", "Downloaded extension packages cached by VS Code-family editors. Downloaded again from the marketplace when needed.", RiskReview, "high", "Editors download extension packages again from the marketplace.", "Field evidence (2026-11-25), docs/field-evidence-2026-11-25.md; pinned R05 path inventory in docs/poo-rule-catalog-research.md.", "Code/CachedExtensionVSIXs", "Code - Insiders/CachedExtensionVSIXs", "Code - OSS/CachedExtensionVSIXs", "Cursor/CachedExtensionVSIXs"),
	suffixRule("agent-worktrees", "AI agent git worktrees", "Git worktrees created by AI coding agents. They may contain uncommitted work; use the read-only classify command and explicitly opt in before any cleanup.", RiskOptIn, "high", "Recreate only after the classifier and remote verification confirm all work is preserved.", "Built-in ReclaimIt category catalog; paths cross-checked against the pinned R05 inventory in docs/poo-rule-catalog-research.md; explicitly opt-in due to user work risk.", ".copilot/copilot-worktrees", ".codex/worktrees", ".claude/worktrees", ".cursor/worktrees", ".opencode/worktrees", ".local/share/opencode/worktree"),
	suffixRule("agent-session-state", "AI agent session state", "Conversation, plan, and artifact state kept by AI coding agents. It may include active sessions, prompts, history, or user data; enable explicitly and review before any cleanup.", RiskOptIn, "high", "Session state may not be reproducible; preserve or back it up before removal.", "Built-in ReclaimIt category catalog; paths cross-checked against the pinned R05 inventory in docs/poo-rule-catalog-research.md; explicitly opt-in due to user data risk.", ".copilot/session-state", ".copilot/history-session-state", ".codex/sessions", ".codex/archived_sessions", ".claude/projects", ".claude/file-history", ".cursor/chats", ".cursor/projects", ".cursor/ai-tracking", ".local/share/opencode/storage", ".local/share/opencode/snapshot"),
	suffixRule("agent-plugin-cache", "AI agent plugin caches", "Downloaded plugin payloads for Claude Code and Codex. They may contain user-installed plugin code and remain review-only.", RiskReview, "high", "Reinstall plugins through the owning agent after reviewing local configuration.", "Pinned R05 path inventory in docs/poo-rule-catalog-research.md; plugin payloads remain review-only.", ".claude/plugins/cache", ".codex/plugins/cache"),
	suffixRule("agent-tool-cache", "AI agent tool caches", "Downloaded package and model metadata cache used by OpenCode and Codex; offline use may depend on cached data.", RiskReview, "high", "The owning agent may download cache data again; offline reuse can be lost.", "Pinned R05 path inventory in docs/poo-rule-catalog-research.md; agent cache remains review-only.", ".cache/opencode", ".codex/cache"),
}}

func dirRule(id, display, description, risk, cost, regeneration, provenance string, names ...string) Rule {
	return baseRule(id, display, description, risk, cost, regeneration, provenance, RuleMatch{DirectoryNames: names})
}

func suffixRule(id, display, description, risk, cost, regeneration, provenance string, suffixes ...string) Rule {
	paths := make([]RulePath, 0, len(suffixes))
	for _, suffix := range suffixes {
		paths = append(paths, RulePath{OS: "any", Path: suffix})
	}
	return baseRule(id, display, description, risk, cost, regeneration, provenance, RuleMatch{PathSuffixes: paths})
}

func fileRule(id, display, description, risk, cost, regeneration, provenance string, extensions ...string) Rule {
	return baseRule(id, display, description, risk, cost, regeneration, provenance, RuleMatch{FileExtensions: extensions})
}

func fileNameRule(id, display, description, risk, cost, regeneration, provenance string, names ...string) Rule {
	return baseRule(id, display, description, risk, cost, regeneration, provenance, RuleMatch{FileNames: names})
}

func baseRule(id, display, description, risk, cost, regeneration, provenance string, match RuleMatch) Rule {
	return Rule{ID: id, Display: display, Description: description, SafetyNote: description, RiskLevel: risk, Cost: cost, Regeneration: regeneration, Provenance: provenance, Match: match}
}

func withEvidence(rule Rule, evidence RuleEvidence) Rule {
	rule.Evidence = evidence
	return rule
}

func BuiltInRuleCatalog() RuleCatalog {
	catalog := RuleCatalog{Version: builtInCatalogData.Version, Rules: make([]Rule, len(builtInCatalogData.Rules))}
	for i, rule := range builtInCatalogData.Rules {
		catalog.Rules[i] = cloneRule(rule)
	}
	return catalog
}

func cloneRule(rule Rule) Rule {
	rule.Match.DirectoryNames = append([]string(nil), rule.Match.DirectoryNames...)
	rule.Match.FileNames = append([]string(nil), rule.Match.FileNames...)
	rule.Match.FileExtensions = append([]string(nil), rule.Match.FileExtensions...)
	rule.Match.ExactPaths = append([]RulePath(nil), rule.Match.ExactPaths...)
	rule.Match.PathSuffixes = append([]RulePath(nil), rule.Match.PathSuffixes...)
	rule.Match.Globs = append([]string(nil), rule.Match.Globs...)
	rule.Evidence.ParentAny = append([]string(nil), rule.Evidence.ParentAny...)
	rule.Evidence.ParentAll = append([]string(nil), rule.Evidence.ParentAll...)
	rule.Evidence.ParentNone = append([]string(nil), rule.Evidence.ParentNone...)
	rule.Evidence.ParentFileExtensions = append([]string(nil), rule.Evidence.ParentFileExtensions...)
	rule.Evidence.ChildAny = append([]string(nil), rule.Evidence.ChildAny...)
	rule.Evidence.ChildAll = append([]string(nil), rule.Evidence.ChildAll...)
	rule.Evidence.ChildNone = append([]string(nil), rule.Evidence.ChildNone...)
	return rule
}

func validateRuleCatalog(catalog RuleCatalog, riskFloor map[string]string) error {
	if catalog.Version != RuleCatalogVersion {
		return fmt.Errorf("unsupported rule catalog version %d", catalog.Version)
	}
	if len(catalog.Rules) == 0 {
		return fmt.Errorf("rule catalog must contain at least one rule")
	}
	seen := make(map[string]struct{}, len(catalog.Rules))
	for _, rule := range catalog.Rules {
		if !ruleIDPattern.MatchString(rule.ID) {
			return fmt.Errorf("malformed rule ID %q", rule.ID)
		}
		if _, ok := seen[rule.ID]; ok {
			return fmt.Errorf("duplicate rule ID %q", rule.ID)
		}
		seen[rule.ID] = struct{}{}
		if rule.Display == "" || rule.Description == "" || rule.SafetyNote == "" || rule.Regeneration == "" || rule.Provenance == "" {
			return fmt.Errorf("rule %q is missing required descriptive metadata", rule.ID)
		}
		if rule.RiskLevel != RiskLow && rule.RiskLevel != RiskReview && rule.RiskLevel != RiskOptIn {
			return fmt.Errorf("rule %q has unsupported risk level %q", rule.ID, rule.RiskLevel)
		}
		if rule.Cost != "low" && rule.Cost != "medium" && rule.Cost != "high" {
			return fmt.Errorf("rule %q has unsupported regeneration cost %q", rule.ID, rule.Cost)
		}
		if riskRank(rule.RiskLevel) < riskRank(riskFloor[rule.ID]) {
			return fmt.Errorf("rule %q lowers immutable risk floor %q", rule.ID, riskFloor[rule.ID])
		}
		if len(rule.Match.Globs) != 0 {
			return fmt.Errorf("rule %q uses unsupported glob matchers", rule.ID)
		}
		if len(rule.Match.DirectoryNames)+len(rule.Match.FileNames)+len(rule.Match.FileExtensions)+len(rule.Match.ExactPaths)+len(rule.Match.PathSuffixes) == 0 {
			return fmt.Errorf("rule %q has no match criteria", rule.ID)
		}
		for _, name := range append(append([]string{}, rule.Match.DirectoryNames...), rule.Match.FileNames...) {
			if !validArtifactName(name) {
				return fmt.Errorf("rule %q has unsafe artifact name %q", rule.ID, name)
			}
		}
		for _, extension := range rule.Match.FileExtensions {
			if !strings.HasPrefix(extension, ".") || !validArtifactName(strings.TrimPrefix(extension, ".")) {
				return fmt.Errorf("rule %q has unsafe file extension %q", rule.ID, extension)
			}
		}
		for _, path := range rule.Match.ExactPaths {
			if err := validateRulePath(path, true); err != nil {
				return fmt.Errorf("rule %q: %w", rule.ID, err)
			}
		}
		for _, path := range rule.Match.PathSuffixes {
			if err := validateRulePath(path, false); err != nil {
				return fmt.Errorf("rule %q: %w", rule.ID, err)
			}
		}
		for _, marker := range append(append(append(append(append(append([]string{}, rule.Evidence.ParentAny...), rule.Evidence.ParentAll...), rule.Evidence.ParentNone...), rule.Evidence.ChildAny...), rule.Evidence.ChildAll...), rule.Evidence.ChildNone...) {
			if !validArtifactName(marker) {
				return fmt.Errorf("rule %q has unsafe evidence marker %q", rule.ID, marker)
			}
		}
		for _, extension := range rule.Evidence.ParentFileExtensions {
			if !strings.HasPrefix(extension, ".") || !validArtifactName(strings.TrimPrefix(extension, ".")) {
				return fmt.Errorf("rule %q has unsafe parent file extension %q", rule.ID, extension)
			}
		}
	}
	return nil
}

func validArtifactName(value string) bool {
	return value != "" && value != "." && value != ".." && filepath.Base(value) == value && !strings.ContainsAny(value, "*?[]{}\\")
}

func validateRulePath(path RulePath, absolute bool) error {
	if path.OS != "any" && path.OS != "windows" && path.OS != "linux" && path.OS != "darwin" {
		return fmt.Errorf("unsupported OS path selector %q", path.OS)
	}
	if path.Path == "" || strings.ContainsAny(path.Path, "*?[]{}") {
		return fmt.Errorf("empty or globbed path %q is unsafe", path.Path)
	}
	for _, segment := range strings.FieldsFunc(strings.ReplaceAll(path.Path, `\`, "/"), func(r rune) bool { return r == '/' }) {
		if segment == ".." {
			return fmt.Errorf("path %q escapes its anchor", path.Path)
		}
	}
	isAbsolute := filepath.IsAbs(path.Path) || (len(path.Path) >= 3 && path.Path[1] == ':' && (path.Path[2] == '\\' || path.Path[2] == '/'))
	if isAbsolute != absolute {
		return fmt.Errorf("path %q has incorrect absolute-path form", path.Path)
	}
	return nil
}

func riskRank(risk string) int {
	switch risk {
	case RiskLow:
		return 1
	case RiskReview:
		return 2
	case RiskOptIn:
		return 3
	default:
		return 0
	}
}

func ruleByID(catalog RuleCatalog, id string) (Rule, bool) {
	for _, rule := range catalog.Rules {
		if rule.ID == id {
			return rule, true
		}
	}
	return Rule{}, false
}

func ruleFingerprint(rule Rule) string {
	encoded, _ := json.Marshal(rule)
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:])
}
