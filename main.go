package reclaimit

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/svg153/reclaimit/internal/artifacts"
	"github.com/svg153/reclaimit/internal/cli"
	"github.com/svg153/reclaimit/internal/doctor"
	"github.com/svg153/reclaimit/internal/history"
	"github.com/svg153/reclaimit/internal/logger"
	"github.com/svg153/reclaimit/internal/providers"
	"github.com/svg153/reclaimit/internal/renderer"
	"github.com/svg153/reclaimit/internal/reportdiff"
	"github.com/svg153/reclaimit/internal/scanner"
	"github.com/svg153/reclaimit/internal/tui"
)

var Version = "dev"
var runTUI = tui.Run
var runDockerProvider = func(ctx context.Context) providers.Result {
	return (providers.Docker{}).Inventory(ctx)
}

var readCleanupPlanBytes = os.ReadFile

func Run(args []string, stdout, stderr io.Writer) int {
	return RunContext(context.Background(), args, stdout, stderr)
}

// RunContext executes the CLI and cancels queued scanner work when ctx ends.
func RunContext(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	cfg, err := cli.ParseConfig(args)
	if err != nil {
		return exitf(stderr, "error: %v\n", err)
	}

	if cfg.Command == "help" {
		if err := writeString(stdout, cli.UsageText(cfg.HelpTopic)); err != nil {
			return exitf(stderr, "error: writing help: %v\n", err)
		}
		return 0
	}
	if cfg.Command == "version" {
		if err := writef(stdout, "reclaimit %s\n", Version); err != nil {
			return exitf(stderr, "error: writing version: %v\n", err)
		}
		return 0
	}
	if cfg.Command == "rules-validate" {
		if cfg.Anonymous {
			return exitf(stderr, "error: rules validate does not support --anonymous\n")
		}
		catalog, err := scanner.LoadUserRulePack(cfg.RulesFile)
		if err != nil {
			return exitf(stderr, "error: %v\n", err)
		}
		if err := writef(stdout, "rule pack valid: %d effective rules (catalog v%d)\n", len(catalog.Rules), catalog.Version); err != nil {
			return exitf(stderr, "error: writing validation result: %v\n", err)
		}
		return 0
	}
	if cfg.Command == "rules-list" || cfg.Command == "rules-explain" {
		catalog := scanner.BuiltInRuleCatalog()
		if cfg.RulesFile != "" {
			catalog, err = scanner.LoadUserRulePack(cfg.RulesFile)
			if err != nil {
				if cfg.Anonymous {
					return exitf(stderr, "error: unable to produce anonymous rule output\n")
				}
				return exitf(stderr, "error: %v\n", err)
			}
		}
		var output string
		if cfg.Command == "rules-list" {
			output, err = renderRuleList(scanner.ListRules(catalog), cfg.Format, cfg.Anonymous)
		} else {
			var explanation scanner.RuleExplanation
			explanation, err = scanner.ExplainRulePath(ctx, cfg.RulePath, cfg.Root, catalog)
			if err == nil {
				output, err = renderRuleExplanation(explanation, cfg.Format, cfg.Anonymous)
			}
		}
		if err != nil {
			if cfg.Anonymous {
				return exitf(stderr, "error: unable to produce anonymous rule output\n")
			}
			return exitf(stderr, "error: %v\n", err)
		}
		return writeRuleOutput(stdout, stderr, cfg.OutFile, output, cfg.Anonymous)
	}
	if cfg.Command == "history-restore" {
		return runHistoryRestore(cfg, stdout, stderr)
	}
	if cfg.Command == "history-list" || cfg.Command == "history-show" {
		return runHistoryCommand(cfg, stdout, stderr)
	}
	if cfg.Command == "doctor" {
		report := doctor.Run(doctor.Options{
			Version: Version,
			Args0:   "reclaimit",
		})
		if err := writeString(stdout, doctor.Render(report)); err != nil {
			return exitf(stderr, "error: writing doctor report: %v\n", err)
		}
		return doctor.ExitCode(report)
	}
	if cfg.Command == "providers-docker" {
		result := runDockerProvider(ctx)
		if cfg.Format == "json" {
			data, err := json.Marshal(result)
			if err != nil {
				return exitf(stderr, "error: encoding provider report\n")
			}
			if err := writeString(stdout, string(data)+"\n"); err != nil {
				return exitf(stderr, "error: writing provider report\n")
			}
			return 0
		}
		var output strings.Builder
		if _, err := fmt.Fprintf(&output, "Docker inventory: %s\n", result.Status); err != nil {
			return exitf(stderr, "error: formatting provider report\n")
		}
		if result.Version != "" {
			fmt.Fprintf(&output, "Server version: %s\n", result.Version)
		}
		for _, resource := range result.Resources {
			fmt.Fprintf(&output, "%s: %d total, %d active, size %s, reclaimable %s; keep=%t report-only=%t\n", resource.Kind, resource.TotalCount, resource.ActiveCount, resource.Size, resource.Reclaimable, resource.Keep, resource.ReportOnly)
		}
		if result.Message != "" {
			fmt.Fprintln(&output, result.Message)
		}
		if err := writeString(stdout, output.String()); err != nil {
			return exitf(stderr, "error: writing provider report\n")
		}
		return 0
	}
	if cfg.Command == "diff" {
		diff, err := reportdiff.CompareFiles(cfg.DiffBefore, cfg.DiffAfter)
		if err != nil {
			return exitf(stderr, "error: %v\n", err)
		}
		if err := writeString(stdout, reportdiff.Render(diff)); err != nil {
			return exitf(stderr, "error: writing diff report: %v\n", err)
		}
		return 0
	}

	if cfg.Command == "classify" {
		if cfg.Format == "markdown" {
			return exitf(stderr, "error: classify does not support --format markdown; use plain or json\n")
		}
		classifyReport, err := artifacts.Classify(ctx, artifacts.Options{
			Root:         cfg.Root,
			Workers:      cfg.Workers,
			VerifyRemote: cfg.VerifyRemote,
		})
		if err != nil {
			return exitf(stderr, "error: %v\n", err)
		}
		var output strings.Builder
		if err := artifacts.Render(&output, classifyReport, cfg.Format); err != nil {
			return exitf(stderr, "error: %v\n", err)
		}
		return writeOutput(stdout, stderr, cfg.OutFile, output.String())
	}

	if cfg.Quiet {
		cfg.LogLevel = "error"
	}
	cfg.Logger = logger.NewLogger(cfg.LogLevel, stderr)

	analyzeOpts := toScannerOpts(cfg)
	if cfg.RulesFile != "" {
		catalog, err := scanner.LoadUserRulePack(cfg.RulesFile)
		if err != nil {
			return exitf(stderr, "error: %v\n", err)
		}
		analyzeOpts.Catalog = catalog
	}
	report, err := scanner.AnalyzeWithContext(
		ctx,
		cfg.Command,
		analyzeOpts,
		cfg.Logger,
	)
	if err != nil {
		return exitf(stderr, "error: %v\n", err)
	}
	report.Anonymous = cfg.Anonymous

	if cfg.SelectionImport != "" || cfg.PlanImport != "" {
		var selected []scanner.Candidate
		var mismatches []scanner.SelectionMismatch
		if cfg.PlanImport != "" {
			plan, err := scanner.ReadCleanupPlan(cfg.PlanImport)
			if err != nil {
				return exitf(stderr, "error: %v\n", err)
			}
			selected, mismatches, err = scanner.ValidateCleanupPlan(plan, report.Root, report.Candidates)
			if err != nil {
				return exitf(stderr, "error: %v\n", err)
			}
			if len(mismatches) > 0 {
				return exitf(stderr, "error: cleanup plan validation failed for %d candidate(s)\n", len(mismatches))
			}
		} else {
			manifest, err := scanner.ReadSelectionManifest(cfg.SelectionImport)
			if err != nil {
				return exitf(stderr, "error: %v\n", err)
			}
			selected, mismatches, err = scanner.ValidateSelectionManifest(manifest, report.Root, report.Candidates)
			if err != nil {
				return exitf(stderr, "error: %v\n", err)
			}
			if cfg.Command == "clean" && len(mismatches) > 0 {
				return exitf(stderr, "error: clean selection validation failed for %d candidate(s)\n", len(mismatches))
			}
		}
		report.SelectionMismatches = mismatches
		report.Candidates = selected
		report.CandidateBytes = scanner.SumCandidateBytes(selected)
		report.CategorySummaries = scanner.SummarizeCategories(selected)
		report.GroupSummaries = scanner.SummarizeGroups(selected, cfg.TopGroups)
		scanner.ApplySelection(&report, nil, nil)
	}
	if cfg.SelectionExport != "" && cfg.Command != "tui" {
		exclusions := scanner.SelectionExclusions{Categories: cfg.ExcludeCategories, Groups: cfg.ExcludeGroups, Paths: cfg.ExcludePaths}
		if err := scanner.WriteSelectionManifest(cfg.SelectionExport, report.Root, report.SelectedCandidates, exclusions); err != nil {
			return exitf(stderr, "error: %v\n", err)
		}
	}
	if cfg.TargetFreeSet {
		plan, err := scanner.PlanForTarget(report, cfg.TargetFreeBytes)
		if err != nil {
			return exitf(stderr, "error: %v\n", err)
		}
		report.TargetPlan = ptrTargetPlanSummary(plan.Summary())
		report.SelectedCandidates = plan.Candidates
		report.SelectedBytes = plan.EstimatedReclaimBytes
		report.SelectedCategorySummaries = scanner.SummarizeCategories(plan.Candidates)
		report.SelectedGroupSummaries = scanner.SummarizeGroups(plan.Candidates, cfg.TopGroups)
	}
	if cfg.PlanExport != "" && cfg.Command != "tui" {
		if err := scanner.WriteCleanupPlanWithPolicy(cfg.PlanExport, report.Root, report.SelectedCandidates, report.PolicyVersion, report.PolicyFingerprint); err != nil {
			return exitf(stderr, "error: %v\n", err)
		}
	}

	if cfg.Command == "tui" {
		selection, err := runTUI(report)
		if err != nil {
			return exitf(stderr, "error: %v\n", err)
		}
		scanner.ApplySelection(&report, selection.ExcludedGroups, selection.ExcludedPaths)
		if cfg.SelectionExport != "" {
			exclusions := scanner.SelectionExclusions{Categories: cfg.ExcludeCategories, Groups: selection.ExcludedGroups, Paths: selection.ExcludedPaths}
			if err := scanner.WriteSelectionManifest(cfg.SelectionExport, report.Root, report.SelectedCandidates, exclusions); err != nil {
				return exitf(stderr, "error: %v\n", err)
			}
		}
		if cfg.PlanExport != "" {
			if err := scanner.WriteCleanupPlanWithPolicy(cfg.PlanExport, report.Root, report.SelectedCandidates, report.PolicyVersion, report.PolicyFingerprint); err != nil {
				return exitf(stderr, "error: %v\n", err)
			}
		}
		output, err := renderer.RenderReport(report, cfg.Format)
		if err != nil {
			return exitf(stderr, "error: %v\n", err)
		}
		if err := writeSelection(stdout, cfg, selection); err != nil {
			return exitf(stderr, "error: %v\n", err)
		}
		return writeOutput(stdout, stderr, cfg.OutFile, output)
	}

	if cfg.Command == "clean" {
		if !cfg.Yes && !cfg.DryRun {
			return exitf(stderr, "error: clean requires --yes or --dry-run\n")
		}

		if preview := scanner.RenderDeletionPreview(report.SelectedCandidates); preview != "" {
			if cfg.Anonymous {
				preview = fmt.Sprintf("\n[ANONYMOUS] Deletion preview redacted for %d selected candidates.\n", len(report.SelectedCandidates))
			}
			if err := writeString(stdout, preview); err != nil {
				return exitf(stderr, "error: %v\n", err)
			}
		}

		historyDirectory := ""
		if !cfg.DryRun {
			historyDirectory, err = history.DefaultDirectory()
			if err != nil {
				if cfg.Anonymous {
					return exitf(stderr, "error: unable to initialize anonymous cleanup history\n")
				}
				return exitf(stderr, "error: initialize cleanup history: %v\n", err)
			}
		}
		planID := ""
		if cfg.PlanImport != "" {
			planBytes, err := readCleanupPlanBytes(cfg.PlanImport)
			if err != nil {
				if cfg.Anonymous {
					return exitf(stderr, "error: unable to identify anonymous cleanup plan\n")
				}
				return exitf(stderr, "error: identify cleanup plan: %v\n", err)
			}
			planHash := sha256.Sum256(planBytes)
			planID = hex.EncodeToString(planHash[:])
		}
		cleanResult, err := scanner.CleanWithContext(ctx, report.SelectedCandidates, scanner.CleanOptions{
			DryRun:            cfg.DryRun,
			Logger:            cfg.Logger,
			Root:              report.Root,
			Catalog:           analyzeOpts.Catalog,
			RiskProfile:       cfg.RiskProfile,
			ProjectPolicyFile: cfg.ProjectPolicyFile,
			HistoryDirectory:  historyDirectory,
			PlanID:            planID,
		})
		if err != nil {
			return exitf(stderr, "error: %v\n", err)
		}

		if cfg.DryRun {
			if cfg.PlanImport != "" {
				if err := writef(stdout, "\n[PLAN] Cleanup plan validated for %d candidates; no files will be deleted.\n", cleanResult.Candidates); err != nil {
					return exitf(stderr, "error: %v\n", err)
				}
			}
			report.DeletedBytes = 0
			if err := writef(stdout,
				"\n[DRY RUN] Would delete %s across %d verified candidates (skipped %d)\n",
				humanizeBytes(cleanResult.VerifiedBytes),
				cleanResult.Candidates-cleanResult.SkippedCandidates-cleanResult.FailedCandidates,
				cleanResult.SkippedCandidates,
			); err != nil {
				return exitf(stderr, "error: %v\n", err)
			}
		} else {
			if cleanResult.OperationID != "" {
				if err := writef(stdout, "\n[HISTORY] Operation %s recorded locally.\n", cleanResult.OperationID); err != nil {
					return exitf(stderr, "error: writing cleanup history identifier: %v\n", err)
				}
			}
			postCleanOpts := toScannerOpts(cfg)
			postCleanOpts.Catalog = analyzeOpts.Catalog
			postCleanReport, err := scanner.AnalyzeWithContext(
				ctx,
				cfg.Command,
				postCleanOpts,
				cfg.Logger,
			)
			if err != nil {
				return exitf(stderr, "error: refreshing report after clean: %v\n", err)
			}
			report = postCleanReport
			report.Anonymous = cfg.Anonymous
			report.DeletedBytes = cleanResult.DeletedBytes
			if err := writef(stdout,
				"\n[CLEAN] Deleted %s across %d candidates (expected %s, skipped %d, failed %d)\n",
				humanizeBytes(cleanResult.DeletedBytes),
				cleanResult.DeletedCandidates,
				humanizeBytes(cleanResult.ExpectedBytes),
				cleanResult.SkippedCandidates,
				cleanResult.FailedCandidates,
			); err != nil {
				return exitf(stderr, "error: %v\n", err)
			}
		}
		report.ExpectedDeletedBytes = cleanResult.ExpectedBytes
		report.VerifiedDeletedBytes = cleanResult.VerifiedBytes
		report.SkippedCleanCandidates = cleanResult.SkippedCandidates
		report.FailedCleanCandidates = cleanResult.FailedCandidates
		report.CleanIssues = cleanResult.Issues

		output, err := renderer.RenderReport(report, cfg.Format)
		if err != nil {
			return exitf(stderr, "error: %v\n", err)
		}
		status := writeOutput(stdout, stderr, cfg.OutFile, output)
		if status != 0 {
			return status
		}
		if cleanResult.FailedCandidates > 0 {
			return 1
		}
		return 0
	}

	output, err := renderer.RenderReport(report, cfg.Format)
	if err != nil {
		return exitf(stderr, "error: %v\n", err)
	}

	return writeOutput(stdout, stderr, cfg.OutFile, output)
}

func renderRuleList(report scanner.RuleListReport, format string, anonymous bool) (string, error) {
	if anonymous {
		builtIn := map[string]struct{}{}
		for _, rule := range scanner.BuiltInRuleCatalog().Rules {
			builtIn[rule.ID] = struct{}{}
		}
		for i := range report.Rules {
			if _, ok := builtIn[report.Rules[i].ID]; !ok {
				report.Rules[i] = scanner.Rule{ID: "<redacted>", RiskLevel: "<redacted>"}
			}
		}
	}
	if format == "json" {
		data, err := json.MarshalIndent(report, "", "  ")
		if err != nil {
			return "", fmt.Errorf("encode rule list: %w", err)
		}
		return string(data) + "\n", nil
	}
	var output strings.Builder
	fmt.Fprintf(&output, "Rule catalog v%d (%d rules)\n", report.RuleCatalogVersion, len(report.Rules))
	for _, rule := range report.Rules {
		fmt.Fprintf(&output, "  %-24s %-6s %s\n", rule.ID, rule.RiskLevel, rule.Display)
	}
	return output.String(), nil
}

func renderRuleExplanation(explanation scanner.RuleExplanation, format string, anonymous bool) (string, error) {
	if anonymous {
		explanation.Path = "<redacted>"
		if explanation.Matched {
			explanation.RuleID, explanation.Display, explanation.RiskLevel = "<redacted>", "<redacted>", "<redacted>"
			explanation.Evidence = scanner.RuleEvidence{}
		}
	}
	if format == "json" {
		data, err := json.MarshalIndent(explanation, "", "  ")
		if err != nil {
			return "", fmt.Errorf("encode rule explanation: %w", err)
		}
		return string(data) + "\n", nil
	}
	var output strings.Builder
	fmt.Fprintf(&output, "Rule catalog v%d\nPath: %s\nOutcome: %s\nReason: %s\n", explanation.RuleCatalogVersion, explanation.Path, explanation.Outcome, explanation.Reason)
	if explanation.Matched {
		fmt.Fprintf(&output, "Rule: %s (%s; risk %s)\nEvidence satisfied: %t\n", explanation.RuleID, explanation.Display, explanation.RiskLevel, explanation.EvidenceSatisfied)
		evidence := explanation.Evidence
		fmt.Fprintf(&output, "Evidence requirements: parent any=%v all=%v none=%v; child any=%v all=%v none=%v; untracked=%t; exclude ignored=%t\n",
			evidence.ParentAny, evidence.ParentAll, evidence.ParentNone, evidence.ChildAny, evidence.ChildAll, evidence.ChildNone, evidence.RequireUntracked, evidence.ExcludeIgnored)
	}
	return output.String(), nil
}

func writeRuleOutput(stdout, stderr io.Writer, outFile, output string, anonymous bool) int {
	if outFile == "" {
		if anonymous {
			if err := writeString(stdout, output); err != nil {
				return exitf(stderr, "error: unable to write anonymous rule output\n")
			}
			return 0
		}
		return writeOutput(stdout, stderr, outFile, output)
	}
	if err := os.WriteFile(outFile, []byte(output), 0o644); err != nil {
		if anonymous {
			return exitf(stderr, "error: unable to write anonymous rule output\n")
		}
		return exitf(stderr, "error: writing report: %v\n", err)
	}
	return 0
}

func toScannerOpts(cfg cli.Options) scanner.AnalyzeOptions {
	return scanner.AnalyzeOptions{
		Root:              cfg.Root,
		GroupMode:         cfg.GroupMode,
		GroupDepth:        cfg.GroupDepth,
		TopFiles:          cfg.TopFiles,
		TopGroups:         cfg.TopGroups,
		TopEntries:        cfg.TopEntries,
		MinCandidateSize:  cfg.MinCandidateSize,
		MaxDepth:          cfg.MaxDepth,
		Workers:           cfg.Workers,
		OlderThan:         cfg.OlderThan,
		InactiveProjects:  cfg.InactiveProjects,
		RiskProfile:       cfg.RiskProfile,
		ProjectPolicyFile: cfg.ProjectPolicyFile,
		TargetPlanning:    cfg.TargetFreeSet,
		IncludeCategories: cfg.IncludeCategories,
		ExcludeCategories: cfg.ExcludeCategories,
		ExcludeGroups:     cfg.ExcludeGroups,
		ExcludePaths:      cfg.ExcludePaths,
	}
}

func ptrTargetPlanSummary(summary scanner.TargetPlanSummary) *scanner.TargetPlanSummary {
	return &summary
}

func writeSelection(stdout io.Writer, cfg cli.Options, selection tui.Selection) error {
	if err := writeString(stdout, "\n# Selection\n"); err != nil {
		return err
	}
	if cfg.Anonymous {
		return writeString(stdout, "# Reproduction command omitted because --anonymous hides local paths.\n")
	}
	if len(selection.ExcludedGroups) > 0 || len(selection.ExcludedPaths) > 0 {
		if err := writeString(stdout, "# Reproduce this selection:\n"); err != nil {
			return err
		}
		if err := writef(stdout, "reclaimit analyze --root %s", shellQuote(cfg.Root)); err != nil {
			return err
		}
		for _, group := range selection.ExcludedGroups {
			if err := writef(stdout, " --exclude-group %s", shellQuote(group)); err != nil {
				return err
			}
		}
		for _, path := range selection.ExcludedPaths {
			if err := writef(stdout, " --exclude-path %s", shellQuote(path)); err != nil {
				return err
			}
		}
		if err := writeString(stdout, "\n"); err != nil {
			return err
		}
	}
	return nil
}

// shellQuote returns one POSIX-shell word without allowing expansion or
// command substitution when a displayed reproduction command is pasted.
func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'"
}

func writeOutput(stdout, stderr io.Writer, outFile string, output string) int {
	if outFile != "" {
		if err := os.WriteFile(outFile, []byte(output), 0o644); err != nil {
			return exitf(stderr, "error: writing report: %v\n", err)
		}
		return 0
	}
	if err := writeString(stdout, output); err != nil {
		return 1
	}
	return 0
}

func exitf(w io.Writer, format string, args ...any) int {
	_, _ = fmt.Fprintf(w, format, args...)
	return 1
}

func writeString(w io.Writer, value string) error {
	_, err := io.WriteString(w, value)
	return err
}

func writef(w io.Writer, format string, args ...any) error {
	_, err := fmt.Fprintf(w, format, args...)
	return err
}

func humanizeBytes(bytes int64) string {
	units := []string{"B", "KiB", "MiB", "GiB", "TiB"}
	if bytes == 0 {
		return "0 B"
	}
	idx := 0
	size := float64(bytes)
	for size >= 1024 && idx < len(units)-1 {
		size /= 1024
		idx++
	}
	if idx == 0 {
		return fmt.Sprintf("%d %s", int(size), units[idx])
	}
	return fmt.Sprintf("%.1f %s", size, units[idx])
}

type historyListEntry struct {
	ID        string    `json:"id"`
	PlanID    string    `json:"plan_id,omitempty"`
	StartedAt time.Time `json:"started_at"`
	UpdatedAt time.Time `json:"updated_at"`
	Status    string    `json:"status"`
	ItemCount int       `json:"item_count"`
}

type anonymousHistoryItem struct {
	Status   string `json:"status"`
	Bytes    int64  `json:"bytes"`
	Measured bool   `json:"measured"`
}

type anonymousHistoryOperation struct {
	ID        string                 `json:"id"`
	PlanID    string                 `json:"plan_id,omitempty"`
	StartedAt time.Time              `json:"started_at"`
	UpdatedAt time.Time              `json:"updated_at"`
	Status    string                 `json:"status"`
	Items     []anonymousHistoryItem `json:"items"`
}

func runHistoryCommand(cfg cli.Options, stdout, stderr io.Writer) int {
	directory, err := history.DefaultDirectory()
	if err != nil {
		return historyError(stderr, cfg.Anonymous, err)
	}
	store := history.Store{Directory: directory}
	if cfg.Command == "history-list" {
		operations, err := store.List()
		if err != nil {
			return historyError(stderr, cfg.Anonymous, err)
		}
		entries := make([]historyListEntry, 0, len(operations))
		for _, operation := range operations {
			entries = append(entries, historyListEntry{
				ID:        operation.ID,
				PlanID:    operation.PlanID,
				StartedAt: operation.StartedAt,
				UpdatedAt: operation.UpdatedAt,
				Status:    operation.Status,
				ItemCount: len(operation.Items),
			})
		}
		if cfg.Format == "json" {
			data, err := json.Marshal(entries)
			if err != nil {
				return historyError(stderr, cfg.Anonymous, err)
			}
			if err := writeString(stdout, string(data)+"\n"); err != nil {
				return exitf(stderr, "error: writing cleanup history list\n")
			}
			return 0
		}
		if len(entries) == 0 {
			if err := writeString(stdout, "No cleanup history records.\n"); err != nil {
				return exitf(stderr, "error: writing cleanup history list\n")
			}
			return 0
		}
		var output strings.Builder
		for _, entry := range entries {
			fmt.Fprintf(&output, "%s  %s  items=%d  updated=%s\n",
				entry.ID, entry.Status, entry.ItemCount, entry.UpdatedAt.Format(time.RFC3339))
		}
		if err := writeString(stdout, output.String()); err != nil {
			return exitf(stderr, "error: writing cleanup history list\n")
		}
		return 0
	}

	operation, err := store.Load(cfg.HistoryID)
	if err != nil {
		return historyError(stderr, cfg.Anonymous, err)
	}
	var output string
	if cfg.Format == "json" {
		var data []byte
		if cfg.Anonymous {
			redacted := anonymousHistoryOperation{
				ID:        operation.ID,
				PlanID:    operation.PlanID,
				StartedAt: operation.StartedAt,
				UpdatedAt: operation.UpdatedAt,
				Status:    operation.Status,
				Items:     make([]anonymousHistoryItem, 0, len(operation.Items)),
			}
			for _, item := range operation.Items {
				redacted.Items = append(redacted.Items, anonymousHistoryItem{
					Status: item.Status, Bytes: item.Bytes, Measured: item.Measured,
				})
			}
			data, err = json.Marshal(redacted)
		} else {
			data, err = json.Marshal(operation)
		}
		if err != nil {
			return historyError(stderr, cfg.Anonymous, err)
		}
		output = string(data) + "\n"
	} else if cfg.Anonymous {
		var builder strings.Builder
		fmt.Fprintf(&builder, "Operation %s\nStatus: %s\nStarted: %s\nUpdated: %s\n",
			operation.ID, operation.Status,
			operation.StartedAt.Format(time.RFC3339), operation.UpdatedAt.Format(time.RFC3339))
		for _, item := range operation.Items {
			fmt.Fprintf(&builder, "  %s  %d bytes\n", item.Status, item.Bytes)
		}
		output = builder.String()
	} else {
		var builder strings.Builder
		fmt.Fprintf(&builder, "Operation %s\nStatus: %s\nRoot: %s\nStarted: %s\nUpdated: %s\n",
			operation.ID, operation.Status, operation.Root,
			operation.StartedAt.Format(time.RFC3339), operation.UpdatedAt.Format(time.RFC3339))
		if operation.Error != "" {
			fmt.Fprintf(&builder, "Error: %s\n", operation.Error)
		}
		for _, item := range operation.Items {
			fmt.Fprintf(&builder, "  %s  %s  %d bytes  %s\n", item.ID, item.Status, item.Bytes, item.Path)
			if item.QuarantinePath != "" {
				fmt.Fprintf(&builder, "    quarantine: %s\n", item.QuarantinePath)
			}
			if item.Error != "" {
				fmt.Fprintf(&builder, "    error: %s\n", item.Error)
			}
		}
		output = builder.String()
	}
	if err := writeString(stdout, output); err != nil {
		return exitf(stderr, "error: writing cleanup history record\n")
	}
	return 0
}


func restoreHistoryItem(store history.Store, operationID, itemID, destination string) error {
	operation, err := store.Load(operationID)
	if err != nil {
		return err
	}
	index := -1
	for i, item := range operation.Items {
		if item.ID == itemID {
			index = i
			break
		}
	}
	if index < 0 {
		return fmt.Errorf("cleanup history item not found")
	}
	item := operation.Items[index]
	if item.Status != history.StatusQuarantined || item.QuarantinePath == "" {
		return fmt.Errorf("cleanup history item is not available in quarantine")
	}
	root, err := filepath.Abs(operation.Root)
	if err != nil {
		return fmt.Errorf("resolve approved root: %w", err)
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return fmt.Errorf("resolve approved root: %w", err)
	}
	if info, err := os.Stat(root); err != nil || !info.IsDir() {
		return fmt.Errorf("approved root is not an accessible directory")
	}
	source, sourceInfo, err := validateRestorePath(root, item.QuarantinePath, false)
	if err != nil {
		return fmt.Errorf("validate quarantine source: %w", err)
	}
	target, _, err := validateRestorePath(root, destination, true)
	if err != nil {
		return fmt.Errorf("validate restore destination: %w", err)
	}
	currentInfo, err := os.Lstat(source)
	if err != nil || !os.SameFile(sourceInfo, currentInfo) {
		return fmt.Errorf("quarantine source changed before restore")
	}
	if err := renameNoReplace(source, target); err != nil {
		return fmt.Errorf("restore without overwriting destination: %w", err)
	}
	operation.Items[index].Status = history.StatusRestored
	operation.Items[index].RestoredPath = target
	if err := store.Save(operation); err != nil {
		return fmt.Errorf("data restored but cleanup history update failed: %w", err)
	}
	return nil
}

func validateRestorePath(root, path string, destination bool) (string, os.FileInfo, error) {
	if strings.TrimSpace(path) == "" || !filepath.IsAbs(path) {
		return "", nil, fmt.Errorf("restore paths must be nonempty and absolute")
	}
	absolute := filepath.Clean(path)
	if err := restorePathWithin(root, absolute); err != nil || absolute == root {
		return "", nil, fmt.Errorf("path is outside the approved root")
	}
	if err := checkRestoreDirectories(root, filepath.Dir(absolute)); err != nil {
		return "", nil, err
	}
	info, err := os.Lstat(absolute)
	if destination {
		if err == nil {
			return "", nil, fmt.Errorf("restore destination already exists")
		}
		if !os.IsNotExist(err) {
			return "", nil, fmt.Errorf("restore destination cannot be inspected")
		}
		return absolute, nil, nil
	}
	if err != nil {
		return "", nil, fmt.Errorf("quarantine source is unavailable")
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() && !info.IsDir() || historyReparsePoint(absolute) {
		return "", nil, fmt.Errorf("quarantine source is not a regular file or directory")
	}
	return absolute, info, nil
}

func checkRestoreDirectories(root, directory string) error {
	directory = filepath.Clean(directory)
	if directory == root {
		return nil
	}
	if err := restorePathWithin(root, directory); err != nil {
		return fmt.Errorf("path parent is outside the approved root")
	}
	relative, err := filepath.Rel(root, directory)
	if err != nil {
		return fmt.Errorf("resolve path parent")
	}
	current := root
	for _, part := range strings.Split(relative, string(os.PathSeparator)) {
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || historyReparsePoint(current) {
			return fmt.Errorf("path parent is missing, redirected, or not a directory")
		}
	}
	return nil
}

func restorePathWithin(root, path string) error {
	relative, err := filepath.Rel(root, filepath.Clean(path))
	if err != nil || relative == "." || relative == ".." ||
		strings.HasPrefix(relative, ".."+string(os.PathSeparator)) || filepath.IsAbs(relative) {
		return fmt.Errorf("path is outside the approved root")
	}
	return nil
}

func runHistoryRestore(cfg cli.Options, stdout, stderr io.Writer) int {
	directory, err := history.DefaultDirectory()
	if err != nil {
		return historyError(stderr, cfg.Anonymous, err)
	}
	err = restoreHistoryItem(history.Store{Directory: directory}, cfg.HistoryID, cfg.HistoryItemID, cfg.HistoryDestination)
	if err != nil {
		return historyError(stderr, cfg.Anonymous, err)
	}
	if cfg.Anonymous {
		if err := writeString(stdout, "Restore completed; local paths and item identifiers redacted.\n"); err != nil {
			return exitf(stderr, "error: writing cleanup history result\n")
		}
		return 0
	}
	if err := writef(stdout, "Restored item %s to %s.\n", cfg.HistoryItemID, cfg.HistoryDestination); err != nil {
		return exitf(stderr, "error: writing cleanup history result\n")
	}
	return 0
}

func historyError(stderr io.Writer, anonymous bool, err error) int {
	if anonymous {
		return exitf(stderr, "error: cleanup history unavailable\n")
	}
	return exitf(stderr, "error: %v\n", err)
}
