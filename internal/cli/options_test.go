package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestParseConfigDefaults validates all default values.
func TestParseConfigDefaults(t *testing.T) {
	cfg, err := ParseConfig([]string{})
	if err != nil {
		t.Fatalf("ParseConfig([]) returned error: %v", err)
	}
	if cfg.Command != "analyze" {
		t.Fatalf("expected command 'analyze', got %q", cfg.Command)
	}
	if cfg.Format != "plain" {
		t.Fatalf("expected format 'plain', got %q", cfg.Format)
	}
	if cfg.GroupMode != "repo" {
		t.Fatalf("expected groupMode 'repo', got %q", cfg.GroupMode)
	}
	if cfg.GroupDepth != 1 {
		t.Fatalf("expected groupDepth 1, got %d", cfg.GroupDepth)
	}
	if cfg.TopFiles != 20 {
		t.Fatalf("expected topFiles 20, got %d", cfg.TopFiles)
	}
	if cfg.TopGroups != 20 {
		t.Fatalf("expected topGroups 20, got %d", cfg.TopGroups)
	}
	if cfg.TopEntries != 15 {
		t.Fatalf("expected topEntries 15, got %d", cfg.TopEntries)
	}
	if cfg.MinCandidateSize != 1<<20 {
		t.Fatalf("expected minCandidateSize 1MB, got %d", cfg.MinCandidateSize)
	}
	if cfg.RiskProfile != "balanced" {
		t.Fatalf("expected riskProfile 'balanced', got %q", cfg.RiskProfile)
	}
	if cfg.LogLevel != "warn" {
		t.Fatalf("expected logLevel 'warn', got %q", cfg.LogLevel)
	}
	if cfg.DryRun {
		t.Fatalf("expected dryRun false by default")
	}
	if cfg.Anonymous {
		t.Fatalf("expected anonymous false by default")
	}
	if cfg.Yes {
		t.Fatalf("expected yes false by default")
	}
}

// TestParseConfigCleanCommand validates clean command parsing.
func TestParseConfigCleanCommand(t *testing.T) {
	cfg, err := ParseConfig([]string{"clean", "--yes"})
	if err != nil {
		t.Fatalf("ParseConfig clean: %v", err)
	}
	if cfg.Command != "clean" {
		t.Fatalf("expected command 'clean', got %q", cfg.Command)
	}
	if !cfg.Yes {
		t.Fatalf("expected yes=true")
	}
}

// TestParseConfigDryRunFlag validates --dry-run flag parsing.
func TestParseConfigDryRunFlag(t *testing.T) {
	cfg, err := ParseConfig([]string{"clean", "--dry-run"})
	if err != nil {
		t.Fatalf("ParseConfig dry-run: %v", err)
	}
	if cfg.Command != "clean" {
		t.Fatalf("expected command 'clean', got %q", cfg.Command)
	}
	if !cfg.DryRun {
		t.Fatalf("expected dryRun=true")
	}
}

func TestParseConfigRiskProfile(t *testing.T) {
	cfg, err := ParseConfig([]string{"analyze", "--risk-profile", "conservative"})
	if err != nil {
		t.Fatalf("ParseConfig risk-profile: %v", err)
	}
	if cfg.RiskProfile != "conservative" {
		t.Fatalf("expected conservative risk profile, got %q", cfg.RiskProfile)
	}

	if _, err := ParseConfig([]string{"analyze", "--risk-profile", "reckless"}); err == nil ||
		!strings.Contains(err.Error(), "unsupported risk profile") {
		t.Fatalf("expected unsupported risk profile error, got %v", err)
	}
}

func TestParseConfigAnonymousFlag(t *testing.T) {
	cfg, err := ParseConfig([]string{"analyze", "--anonymous"})
	if err != nil {
		t.Fatalf("ParseConfig anonymous: %v", err)
	}
	if !cfg.Anonymous {
		t.Fatal("expected anonymous flag")
	}
}

func TestParseConfigInactiveProjects(t *testing.T) {
	cfg, err := ParseConfig([]string{"analyze", "--inactive-projects", "90d"})
	if err != nil {
		t.Fatalf("ParseConfig inactive-projects: %v", err)
	}
	if cfg.InactiveProjects != 90*24*time.Hour {
		t.Fatalf("expected 90 day threshold, got %s", cfg.InactiveProjects)
	}
	if _, err := ParseConfig([]string{"analyze", "--inactive-projects", "not-a-duration"}); err == nil {
		t.Fatal("expected invalid inactive-projects duration error")
	}
}

func TestParseConfigDiffCommand(t *testing.T) {
	cfg, err := ParseConfig([]string{"diff", "before.json", "after.json"})
	if err != nil {
		t.Fatalf("ParseConfig diff: %v", err)
	}
	if cfg.Command != "diff" || cfg.DiffBefore != "before.json" || cfg.DiffAfter != "after.json" {
		t.Fatalf("unexpected diff config: %+v", cfg)
	}
	if _, err := ParseConfig([]string{"diff", "only-one.json"}); err == nil {
		t.Fatal("expected diff arity error")
	}
	help, err := ParseConfig([]string{"diff", "--help"})
	if err != nil || help.Command != "help" || help.HelpTopic != "diff" {
		t.Fatalf("unexpected diff help config: %+v, %v", help, err)
	}
}

// TestParseConfigDryRunAndYes validates both flags together.
func TestParseConfigDryRunAndYes(t *testing.T) {
	cfg, err := ParseConfig([]string{"clean", "--dry-run", "--yes"})
	if err != nil {
		t.Fatalf("ParseConfig dry-run+yes: %v", err)
	}
	if !cfg.DryRun || !cfg.Yes {
		t.Fatalf("expected both dryRun and yes to be true")
	}
}

// TestParseConfigTUICommand validates tui command parsing.
func TestParseConfigTUICommand(t *testing.T) {
	cfg, err := ParseConfig([]string{"tui", "--format", "markdown"})
	if err != nil {
		t.Fatalf("ParseConfig tui: %v", err)
	}
	if cfg.Command != "tui" {
		t.Fatalf("expected command 'tui', got %q", cfg.Command)
	}
	if cfg.Format != "markdown" {
		t.Fatalf("expected format 'markdown', got %q", cfg.Format)
	}
}

func TestParseConfigDoctorCommand(t *testing.T) {
	cfg, err := ParseConfig([]string{"doctor"})
	if err != nil {
		t.Fatalf("ParseConfig doctor: %v", err)
	}
	if cfg.Command != "doctor" {
		t.Fatalf("expected command 'doctor', got %q", cfg.Command)
	}
}

func TestParseConfigRulesValidateRequiresExplicitLocalFile(t *testing.T) {
	cfg, err := ParseConfig([]string{"rules", "validate", "--rules-file", "team-rules.json"})
	if err != nil {
		t.Fatalf("ParseConfig() error = %v", err)
	}
	if cfg.Command != "rules-validate" || cfg.RulesFile != "team-rules.json" {
		t.Fatalf("rules validate config = %+v", cfg)
	}
	if _, err := ParseConfig([]string{"rules", "validate"}); err == nil {
		t.Fatal("rules validate without an explicit file should fail")
	}
}

func TestParseConfigAllowsRulesFileForAnalyzeAndClean(t *testing.T) {
	cfg, err := ParseConfig([]string{"analyze", "--rules-file", "team-rules.json"})
	if err != nil {
		t.Fatalf("ParseConfig analyze with rules file: %v", err)
	}
	if cfg.Command != "analyze" || cfg.RulesFile != "team-rules.json" {
		t.Fatalf("analyze config = %+v", cfg)
	}
	cfg, err = ParseConfig([]string{"clean", "--rules-file", "team-rules.json"})
	if err != nil {
		t.Fatalf("ParseConfig clean with rules file: %v", err)
	}
	if cfg.Command != "clean" || cfg.RulesFile != "team-rules.json" {
		t.Fatalf("clean config = %+v", cfg)
	}
	cfg, err = ParseConfig([]string{"rules", "list", "--rules-file", "team-rules.json"})
	if err != nil || cfg.Command != "rules-list" || cfg.RulesFile != "team-rules.json" {
		t.Fatalf("rules list config = %+v, error=%v", cfg, err)
	}
	cfg, err = ParseConfig([]string{"rules", "explain", "artifact", "--root", "."})
	if err != nil || cfg.Command != "rules-explain" || cfg.RulePath != "artifact" {
		t.Fatalf("rules explain config = %+v, error=%v", cfg, err)
	}
}

func TestParseConfigRulesRejectsMissingOrUnsupportedSubcommands(t *testing.T) {
	for _, args := range [][]string{{"rules"}, {"rules", "unknown"}, {"rules", "explain"}} {
		if _, err := ParseConfig(args); err == nil {
			t.Fatalf("ParseConfig(%q) should fail", args)
		}
	}
}

// TestParseConfigHelpFlags validates help flag parsing.
func TestParseConfigHelpFlags(t *testing.T) {
	cfg, err := ParseConfig([]string{"--help"})
	if err != nil {
		t.Fatalf("ParseConfig --help: %v", err)
	}
	if cfg.Command != "help" {
		t.Fatalf("expected command 'help', got %q", cfg.Command)
	}

	cfg, err = ParseConfig([]string{"clean", "-h"})
	if err != nil {
		t.Fatalf("ParseConfig clean -h: %v", err)
	}
	if cfg.Command != "help" {
		t.Fatalf("expected command 'help', got %q", cfg.Command)
	}
}

// TestParseConfigVersionFlag validates version flag parsing.
func TestParseConfigVersionFlag(t *testing.T) {
	cfg, err := ParseConfig([]string{"--version"})
	if err != nil {
		t.Fatalf("ParseConfig --version: %v", err)
	}
	if cfg.Command != "version" {
		t.Fatalf("expected command 'version', got %q", cfg.Command)
	}
}

func TestParseConfigRejectsUnknownCommandAndUnexpectedArguments(t *testing.T) {
	tests := [][]string{
		{"typo", "--root", t.TempDir()},
		{"analyze", "unexpected"},
		{"version", "unexpected"},
		{"--help", "unexpected"},
		{"help", "analyze", "unexpected"},
	}
	for _, args := range tests {
		if _, err := ParseConfig(args); err == nil {
			t.Fatalf("ParseConfig(%q) should reject unused input", args)
		}
	}
}

func TestParseConfigRejectsUnknownHelpTopic(t *testing.T) {
	_, err := ParseConfig([]string{"help", "nonsense"})
	if err == nil || !strings.Contains(err.Error(), "unknown help topic") {
		t.Fatalf("ParseConfig unknown help topic error = %v", err)
	}
}

// TestParseConfigInvalidFormat validates format validation.
func TestParseConfigInvalidFormat(t *testing.T) {
	_, err := ParseConfig([]string{"--format", "xml"})
	if err == nil {
		t.Fatalf("expected error for unsupported format 'xml'")
	}
	if !strings.Contains(err.Error(), "unsupported format") {
		t.Fatalf("expected 'unsupported format' error, got: %v", err)
	}
}

func TestParseConfigJSONFormat(t *testing.T) {
	cfg, err := ParseConfig([]string{"analyze", "--format", "json"})
	if err != nil {
		t.Fatalf("ParseConfig json: %v", err)
	}
	if cfg.Format != "json" {
		t.Fatalf("expected format 'json', got %q", cfg.Format)
	}
}

func TestParseConfigInvalidGroupMode(t *testing.T) {
	_, err := ParseConfig([]string{"--group-mode", "invalid"})
	if err == nil {
		t.Fatalf("expected error for unsupported group-mode")
	}
	if !strings.Contains(err.Error(), "unsupported group mode") {
		t.Fatalf("expected 'unsupported group mode' error, got: %v", err)
	}
}

// TestParseConfigInvalidGroupDepth validates group-depth >= 1.
func TestParseConfigInvalidGroupDepth(t *testing.T) {
	_, err := ParseConfig([]string{"--group-depth", "0"})
	if err == nil {
		t.Fatalf("expected error for group-depth 0")
	}
	if !strings.Contains(err.Error(), ">= 1") {
		t.Fatalf("expected '>= 1' error, got: %v", err)
	}
}

// TestParseConfigInvalidTopLimits validates top limits >= 1.
func TestParseConfigInvalidTopLimits(t *testing.T) {
	_, err := ParseConfig([]string{"--top-files", "0"})
	if err == nil {
		t.Fatalf("expected error for top-files 0")
	}

	_, err = ParseConfig([]string{"--top-groups", "-1"})
	if err == nil {
		t.Fatalf("expected error for top-groups -1")
	}
}

// TestParseConfigInvalidLogLevel validates log level validation.
func TestParseConfigInvalidLogLevel(t *testing.T) {
	_, err := ParseConfig([]string{"--log-level", "verbose"})
	if err == nil {
		t.Fatalf("expected error for invalid log level 'verbose'")
	}
	if !strings.Contains(err.Error(), "unsupported log level") {
		t.Fatalf("expected 'unsupported log level' error, got: %v", err)
	}
}

// TestParseConfigValidLogLevels validates all accepted log levels.
func TestParseConfigValidLogLevels(t *testing.T) {
	for _, level := range []string{"debug", "info", "warn", "error"} {
		cfg, err := ParseConfig([]string{"--log-level", level})
		if err != nil {
			t.Fatalf("log level %q: %v", level, err)
		}
		if cfg.LogLevel != level {
			t.Fatalf("log level %q: expected %q, got %q", level, level, cfg.LogLevel)
		}
	}
}

// TestParseConfigIncludeExcludeCategories validates category flags.
func TestParseConfigIncludeExcludeCategories(t *testing.T) {
	cfg, err := ParseConfig([]string{
		"--include-category", "node-modules",
		"--include-category", "python-venv",
		"--exclude-category", "__pycache__",
	})
	if err != nil {
		t.Fatalf("ParseConfig categories: %v", err)
	}
	if len(cfg.IncludeCategories) != 2 {
		t.Fatalf("expected 2 include categories, got %d", len(cfg.IncludeCategories))
	}
	if len(cfg.ExcludeCategories) != 1 {
		t.Fatalf("expected 1 exclude category, got %d", len(cfg.ExcludeCategories))
	}
}

// TestParseConfigExcludeGroupsAndPaths validates group and path exclusion flags.
func TestParseConfigExcludeGroupsAndPaths(t *testing.T) {
	cfg, err := ParseConfig([]string{
		"--exclude-group", "/tmp/foo",
		"--exclude-group", "/tmp/bar",
		"--exclude-path", "/tmp/foo/node_modules",
	})
	if err != nil {
		t.Fatalf("ParseConfig exclude: %v", err)
	}
	if len(cfg.ExcludeGroups) != 2 {
		t.Fatalf("expected 2 exclude groups, got %d", len(cfg.ExcludeGroups))
	}
	if len(cfg.ExcludePaths) != 1 {
		t.Fatalf("expected 1 exclude path, got %d", len(cfg.ExcludePaths))
	}
}

// TestParseConfigRootAbsPath validates root is converted to absolute path.
func TestParseConfigRootAbsPath(t *testing.T) {
	cfg, err := ParseConfig([]string{"--root", "."})
	if err != nil {
		t.Fatalf("ParseConfig root: %v", err)
	}
	if !filepathIsAbs(cfg.Root) {
		t.Fatalf("expected absolute root path, got %q", cfg.Root)
	}
}

// TestParseConfigOutFile validates --out flag.
func TestParseConfigOutFile(t *testing.T) {
	cfg, err := ParseConfig([]string{"--out", "/tmp/report.md"})
	if err != nil {
		t.Fatalf("ParseConfig out: %v", err)
	}
	if cfg.OutFile != "/tmp/report.md" {
		t.Fatalf("expected outFile '/tmp/report.md', got %q", cfg.OutFile)
	}
}

// TestParseConfigMinCandidateSize validates --min-candidate-size flag.
func TestParseConfigMinCandidateSize(t *testing.T) {
	cfg, err := ParseConfig([]string{"--min-candidate-size", "1024"})
	if err != nil {
		t.Fatalf("ParseConfig min-candidate-size: %v", err)
	}
	if cfg.MinCandidateSize != 1024 {
		t.Fatalf("expected minCandidateSize 1024, got %d", cfg.MinCandidateSize)
	}
}

func TestParseConfigRejectsNegativeMinCandidateSize(t *testing.T) {
	_, err := ParseConfig([]string{"--min-candidate-size", "-1"})
	if err == nil || !strings.Contains(err.Error(), "min-candidate-size must be >= 0") {
		t.Fatalf("ParseConfig negative min-candidate-size error = %v", err)
	}
}

// TestParseConfigHelpTopic validates help topic extraction.
func TestParseConfigHelpTopic(t *testing.T) {
	cfg, err := ParseConfig([]string{"help", "doctor"})
	if err != nil {
		t.Fatalf("ParseConfig help doctor: %v", err)
	}
	if cfg.HelpTopic != "doctor" {
		t.Fatalf("expected helpTopic 'doctor', got %q", cfg.HelpTopic)
	}
}

func TestParseConfigDiffHelpTopic(t *testing.T) {
	cfg, err := ParseConfig([]string{"help", "diff"})
	if err != nil {
		t.Fatalf("ParseConfig help diff: %v", err)
	}
	if cfg.Command != "help" || cfg.HelpTopic != "diff" {
		t.Fatalf("unexpected help config: %+v", cfg)
	}
}

// filepathIsAbs is a local copy of filepath.IsAbs for testing.
func filepathIsAbs(path string) bool {
	return len(path) > 0 && path[0] == '/'
}

// TestParseConfigQuietFlag validates --quiet flag parsing.
func TestParseConfigQuietFlag(t *testing.T) {
	cfg, err := ParseConfig([]string{"--quiet"})
	if err != nil {
		t.Fatalf("ParseConfig --quiet: %v", err)
	}
	if !cfg.Quiet {
		t.Fatalf("expected quiet=true")
	}
	if cfg.LogLevel != "warn" {
		t.Fatalf("expected logLevel 'warn' by default (quiet override happens in main.go)")
	}
}

// TestParseConfigQuietOverridesLogLevel validates that --quiet + --log-level debug
// results in quiet being set (logLevel override to error happens in main.go).
func TestParseConfigQuietOverridesLogLevel(t *testing.T) {
	cfg, err := ParseConfig([]string{"--quiet", "--log-level", "debug"})
	if err != nil {
		t.Fatalf("ParseConfig quiet+debug: %v", err)
	}
	if !cfg.Quiet {
		t.Fatalf("expected quiet=true")
	}
	if cfg.LogLevel != "debug" {
		t.Fatalf("expected logLevel 'debug' (quiet override happens in main.go)")
	}
}

func TestStringListValidationAndFormatting(t *testing.T) {
	var values stringList
	if err := values.Set(""); err == nil {
		t.Fatal("empty stringList value should fail")
	}
	if err := values.Set("one"); err != nil {
		t.Fatalf("Set: %v", err)
	}
	if err := values.Set("two"); err != nil {
		t.Fatalf("Set: %v", err)
	}
	if got := values.String(); got != "one,two" {
		t.Fatalf("String = %q", got)
	}
}

func TestParseConfigIgnoreFile(t *testing.T) {
	root := t.TempDir()
	ignore := filepath.Join(root, ".reclaimitignore")
	if err := os.WriteFile(ignore, []byte("# comment\ncache\n\nnode_modules\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := ParseConfig([]string{"--root", root, "--ignore-file", ignore})
	if err != nil {
		t.Fatalf("ParseConfig: %v", err)
	}
	want := []string{filepath.Join(root, "cache"), filepath.Join(root, "node_modules")}
	if len(cfg.ExcludePaths) != len(want) {
		t.Fatalf("ExcludePaths = %#v", cfg.ExcludePaths)
	}
	for i := range want {
		if cfg.ExcludePaths[i] != want[i] {
			t.Fatalf("ExcludePaths[%d] = %q, want %q", i, cfg.ExcludePaths[i], want[i])
		}
	}
}

func TestParseConfigMissingIgnoreFile(t *testing.T) {
	_, err := ParseConfig([]string{"--ignore-file", filepath.Join(t.TempDir(), "missing")})
	if err == nil || !strings.Contains(err.Error(), "loading ignore file") {
		t.Fatalf("expected ignore-file error, got %v", err)
	}
}

func TestParseConfigRejectsRemainingInvalidNumbers(t *testing.T) {
	for _, args := range [][]string{
		{"--top-entries", "0"},
		{"--max-depth", "-1"},
		{"--workers", "0"},
	} {
		if _, err := ParseConfig(args); err == nil {
			t.Fatalf("expected error for %v", args)
		}
	}
}

func TestParseConfigSelectionManifestFlags(t *testing.T) {
	cfg, err := ParseConfig([]string{"--export-selection", "selection.json", "--import-selection", "reviewed.json"})
	if err != nil {
		t.Fatalf("ParseConfig selection flags: %v", err)
	}
	if cfg.SelectionExport != "selection.json" || cfg.SelectionImport != "reviewed.json" {
		t.Fatalf("unexpected selection paths: export=%q import=%q", cfg.SelectionExport, cfg.SelectionImport)
	}
}

func TestParseConfigCleanupPlanFlags(t *testing.T) {
	cfg, err := ParseConfig([]string{"clean", "--export-plan", "plan.json", "--plan", "reviewed.json", "--dry-run"})
	if err != nil {
		t.Fatalf("ParseConfig cleanup plan flags: %v", err)
	}
	if cfg.PlanExport != "plan.json" || cfg.PlanImport != "reviewed.json" || !cfg.DryRun {
		t.Fatalf("unexpected cleanup plan options: export=%q import=%q dry_run=%t", cfg.PlanExport, cfg.PlanImport, cfg.DryRun)
	}
	if _, err := ParseConfig([]string{"clean", "--plan", "plan.json", "--import-selection", "selection.json"}); err == nil {
		t.Fatal("expected --plan and --import-selection conflict")
	}
	if _, err := ParseConfig([]string{"analyze", "--plan", "plan.json"}); err == nil {
		t.Fatal("expected --plan to require clean")
	}
}

func TestParseConfigTargetFreeBytes(t *testing.T) {
	cfg, err := ParseConfig([]string{"analyze", "--target-free-bytes", "0", "--export-plan", "target-plan.json"})
	if err != nil {
		t.Fatalf("ParseConfig target plan flags: %v", err)
	}
	if !cfg.TargetFreeSet || cfg.TargetFreeBytes != 0 || cfg.PlanExport != "target-plan.json" {
		t.Fatalf("unexpected target plan options: %+v", cfg)
	}
	for _, args := range [][]string{
		{"analyze", "--target-free-bytes", "1"},
		{"clean", "--target-free-bytes", "1", "--export-plan", "target-plan.json"},
		{"analyze", "--target-free-bytes", "-1", "--export-plan", "target-plan.json"},
	} {
		if _, err := ParseConfig(args); err == nil {
			t.Errorf("ParseConfig(%v) unexpectedly succeeded", args)
		}
	}
}

// TestParseConfigClassifyCommand validates classify command parsing.
func TestParseConfigClassifyCommand(t *testing.T) {
	root := t.TempDir()
	cfg, err := ParseConfig([]string{"classify", "--root", root, "--format", "json", "--workers", "4", "--out", "report.json"})
	if err != nil {
		t.Fatalf("ParseConfig classify: %v", err)
	}
	if cfg.Command != "classify" || cfg.Format != "json" || cfg.Workers != 4 || cfg.OutFile != "report.json" {
		t.Fatalf("unexpected classify config: %+v", cfg)
	}
	if cfg.VerifyRemote {
		t.Fatal("remote verification must be opt-in")
	}
	verified, err := ParseConfig([]string{"classify", "--verify-remote"})
	if err != nil || !verified.VerifyRemote {
		t.Fatalf("explicit remote verification config = %+v, %v", verified, err)
	}
	help, err := ParseConfig([]string{"classify", "--help"})
	if err != nil || help.Command != "help" || help.HelpTopic != "classify" {
		t.Fatalf("unexpected classify help config: %+v, %v", help, err)
	}
}

func TestParseHistoryCommandsAndHelp(t *testing.T) {
	tests := []struct {
		name      string
		args      string
		command   string
		topic     string
		wantError bool
	}{
		{"list", "history list", "history-list", "", false},
		{"show", "history show --id abc-123", "history-show", "", false},
		{"restore", "history restore --id op --item-id item --destination /tmp/dest", "history-restore", "", false},
		{"restore requires fields", "history restore --id op", "", "", true},
		{"restore help", "history restore --help", "help", "history-restore", false},
		{"show requires id", "history show", "", "", true},
		{"list rejects id", "history list --id abc", "", "", true},
		{"reject markdown", "history list --format markdown", "", "", true},
		{"restore rejects json", "history restore --id op --item-id item --destination /tmp/dest --format json", "", "", true},
		{"missing subcommand", "history", "", "", true},
		{"unknown subcommand", "history delete", "", "", true},
		{"help topic", "help history", "help", "history", false},
		{"history help", "history --help", "help", "history", false},
		{"list help", "history list --help", "help", "history-list", false},
		{"show help", "history show --help", "help", "history-show", false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			cfg, err := ParseConfig(strings.Fields(test.args))
			if test.wantError {
				if err == nil {
					t.Fatalf("ParseConfig(%q) unexpectedly succeeded", test.args)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseConfig(%q): %v", test.args, err)
			}
			if cfg.Command != test.command || cfg.HelpTopic != test.topic {
				t.Fatalf("command/topic = %q/%q, want %q/%q", cfg.Command, cfg.HelpTopic, test.command, test.topic)
			}
		})
	}
}

func TestHistoryUsageTopics(t *testing.T) {
	usage := UsageText("history")
	if !strings.Contains(usage, "reclaimit history list") ||
		!strings.Contains(usage, "reclaimit history show --id ID") ||
		!strings.Contains(usage, "--anonymous") || !strings.Contains(usage, "history restore") {
		t.Fatalf("history usage is incomplete: %s", usage)
	}
}
