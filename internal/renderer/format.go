package renderer

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/svg153/reclaimit/internal/scanner"
)

func RenderReport(report scanner.Report, format string) (string, error) {
	if report.Anonymous {
		report = anonymizeReport(report)
	}
	switch format {
	case "plain":
		return renderPlain(report), nil
	case "markdown":
		return renderMarkdown(report), nil
	case "json":
		return renderJSON(report), nil
	case "sarif":
		return renderSARIF(report)
	default:
		return "", fmt.Errorf("unsupported format %q", format)
	}
}

func anonymizeReport(report scanner.Report) scanner.Report {
	report.Root = "<redacted>"
	redactPaths := func(items []scanner.PathSize) []scanner.PathSize {
		items = append([]scanner.PathSize(nil), items...)
		for i := range items {
			items[i].Path = "<redacted>"
		}
		return items
	}
	redactCandidates := func(items []scanner.Candidate) []scanner.Candidate {
		items = append([]scanner.Candidate(nil), items...)
		for i := range items {
			items[i].Path = "<redacted>"
			items[i].Group = "<redacted>"
		}
		return items
	}
	redactGroups := func(items []scanner.GroupSummary) []scanner.GroupSummary {
		items = append([]scanner.GroupSummary(nil), items...)
		for i := range items {
			items[i].Group = "<redacted>"
		}
		return items
	}

	report.TopEntries = redactPaths(report.TopEntries)
	report.TopFiles = redactPaths(report.TopFiles)
	report.Candidates = redactCandidates(report.Candidates)
	report.SelectedCandidates = redactCandidates(report.SelectedCandidates)
	report.GroupSummaries = redactGroups(report.GroupSummaries)
	report.SelectedGroupSummaries = redactGroups(report.SelectedGroupSummaries)
	report.CleanIssues = append([]scanner.CleanIssue(nil), report.CleanIssues...)
	for i := range report.CleanIssues {
		report.CleanIssues[i].Path = "<redacted>"
		report.CleanIssues[i].QuarantinePath = "<redacted>"
	}
	report.SelectionMismatches = append([]scanner.SelectionMismatch(nil), report.SelectionMismatches...)
	for i := range report.SelectionMismatches {
		report.SelectionMismatches[i].Path = "<redacted>"
	}
	report.InactiveProjects = append([]scanner.InactiveProject(nil), report.InactiveProjects...)
	for i := range report.InactiveProjects {
		report.InactiveProjects[i].Path = "<redacted>"
	}
	return report
}

func renderPlain(report scanner.Report) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Disk usage report for %s\n", escapePlain(report.Root))
	fmt.Fprintf(&b, "Filesystem: used %s of %s, free %s\n", humanizeBytes(report.TotalBytes), humanizeBytes(report.FilesystemBytes), humanizeBytes(report.AvailableBytes))
	fmt.Fprintf(&b, "Potential cleanup: %s across %d candidates", humanizeBytes(report.CandidateBytes), len(report.Candidates))
	if len(report.SelectedCandidates) != len(report.Candidates) {
		fmt.Fprintf(&b, " (%s selected after exclusions)", humanizeBytes(report.SelectedBytes))
	}
	if report.Command == "clean" {
		fmt.Fprintf(&b, ", deleted %s", humanizeBytes(report.DeletedBytes))
		fmt.Fprintf(&b, " (verified %s; expected %s; skipped %d; failed %d)",
			humanizeBytes(report.VerifiedDeletedBytes),
			humanizeBytes(report.ExpectedDeletedBytes),
			report.SkippedCleanCandidates,
			report.FailedCleanCandidates,
		)
	}
	if report.TargetPlan != nil {
		fmt.Fprintf(&b, "\nTarget free capacity: %s requested, %s now; reclaim estimate %s; unmet %s\n",
			humanizeBytes(report.TargetPlan.TargetAvailableBytes),
			humanizeBytes(report.TargetPlan.CurrentAvailableBytes),
			humanizeBytes(report.TargetPlan.EstimatedReclaimBytes),
			humanizeBytes(report.TargetPlan.UnmetTargetBytes),
		)
	}
	b.WriteString("\n\n")

	b.WriteString("Largest direct children\n")
	for _, item := range report.TopEntries {
		fmt.Fprintf(&b, "  %8s  %s\n", humanizeBytes(item.Bytes), escapePlain(item.Path))
	}
	b.WriteString("\nLargest files\n")
	for _, item := range report.TopFiles {
		fmt.Fprintf(&b, "  %8s  %s\n", humanizeBytes(item.Bytes), escapePlain(item.Path))
	}
	categorySummaries := report.CategorySummaries
	groupSummaries := report.GroupSummaries
	if len(report.SelectedCandidates) != len(report.Candidates) {
		categorySummaries = report.SelectedCategorySummaries
		groupSummaries = report.SelectedGroupSummaries
		b.WriteString("\nCleanup by category (selected after exclusions)\n")
	} else {
		b.WriteString("\nCleanup by category\n")
	}
	for _, item := range categorySummaries {
		fmt.Fprintf(&b, "  %8s  %-18s  %3d  %s\n", humanizeBytes(item.Bytes), item.CategoryKey, item.Count, escapePlain(item.Description))
	}
	if len(report.SelectedCandidates) != len(report.Candidates) {
		b.WriteString("\nCleanup by group (selected after exclusions)\n")
	} else {
		b.WriteString("\nCleanup by group\n")
	}
	for _, item := range groupSummaries {
		fmt.Fprintf(&b, "  %8s  %3d  %s\n", humanizeBytes(item.Bytes), item.Count, escapePlain(item.Group))
	}
	b.WriteString("\nTop cleanup candidates\n")
	for _, item := range limitCandidates(report.SelectedCandidates, 25) {
		fmt.Fprintf(&b, "  %8s  %-18s  %-6s  %s\n", humanizeBytes(item.Bytes), item.CategoryKey, candidateRiskLevel(item), escapePlain(item.Path))
		if note := candidateSafetyNote(item); note != "" {
			fmt.Fprintf(&b, "            why: %s\n", escapePlain(note))
		}
	}
	if len(report.SelectionMismatches) > 0 {
		b.WriteString("\nSelection mismatches\n")
		for _, mismatch := range report.SelectionMismatches {
			fmt.Fprintf(&b, "  %-7s  %s  %s\n", mismatch.Status, escapePlain(mismatch.Path), escapePlain(mismatch.Reason))
		}
	}
	if len(report.CleanIssues) > 0 {
		b.WriteString("\nCleanup issues\n")
		for _, issue := range report.CleanIssues {
			fmt.Fprintf(&b, "  %-7s  %s  %s", issue.Status, escapePlain(issue.Path), escapePlain(issue.Reason))
			if issue.QuarantinePath != "" {
				fmt.Fprintf(&b, " (recoverable at %s)", escapePlain(issue.QuarantinePath))
			}
			b.WriteString("\n")
		}
	}
	if len(report.InactiveProjects) > 0 {
		b.WriteString("\nReview-only inactive projects\n")
		for _, project := range report.InactiveProjects {
			fmt.Fprintf(&b, "  %s  %s across %d generated artifacts; last activity %s\n", escapePlain(project.Path), humanizeBytes(project.GeneratedBytes), project.GeneratedCount, humanizeTimestamp(project.LastActivity))
			fmt.Fprintf(&b, "            review only: %s\n", escapePlain(project.Reason))
		}
	}
	return b.String()
}

func renderMarkdown(report scanner.Report) string {
	var b strings.Builder
	selectionMode := len(report.SelectedCandidates) != len(report.Candidates)
	categorySummaries := report.CategorySummaries
	groupSummaries := report.GroupSummaries
	if selectionMode {
		categorySummaries = report.SelectedCategorySummaries
		groupSummaries = report.SelectedGroupSummaries
	}

	fmt.Fprintf(&b, "# Disk usage report for `%s`\n\n", escapeMarkdownCode(report.Root))
	fmt.Fprintf(&b, "- **Filesystem usage:** %s used of %s, %s free\n", humanizeBytes(report.TotalBytes), humanizeBytes(report.FilesystemBytes), humanizeBytes(report.AvailableBytes))
	fmt.Fprintf(&b, "- **Potential cleanup:** %s across %d candidates\n", humanizeBytes(report.CandidateBytes), len(report.Candidates))
	if selectionMode {
		fmt.Fprintf(&b, "- **Selected after exclusions:** %s across %d candidates\n", humanizeBytes(report.SelectedBytes), len(report.SelectedCandidates))
	}
	if report.Command == "clean" {
		fmt.Fprintf(&b, "- **Deleted:** %s\n", humanizeBytes(report.DeletedBytes))
		fmt.Fprintf(&b, "- **Cleanup verification:** %s verified of %s expected; %d skipped; %d failed\n",
			humanizeBytes(report.VerifiedDeletedBytes),
			humanizeBytes(report.ExpectedDeletedBytes),
			report.SkippedCleanCandidates,
			report.FailedCleanCandidates,
		)
	}
	if report.TargetPlan != nil {
		fmt.Fprintf(&b, "- **Free capacity target:** %s requested; %s available now\n", humanizeBytes(report.TargetPlan.TargetAvailableBytes), humanizeBytes(report.TargetPlan.CurrentAvailableBytes))
		fmt.Fprintf(&b, "- **Target plan:** estimates %s reclaimed; %s remains unmet\n", humanizeBytes(report.TargetPlan.EstimatedReclaimBytes), humanizeBytes(report.TargetPlan.UnmetTargetBytes))
	}
	b.WriteString("\n")
	b.WriteString(renderMarkdownSummary(report, selectionMode))
	b.WriteString("\n")
	b.WriteString(renderMarkdownCategoryPie(categorySummaries))
	b.WriteString("\n")
	b.WriteString(renderMarkdownTopGroupsChart(groupSummaries))
	b.WriteString("\n")
	b.WriteString(renderPlantUMLOverview(groupSummaries))
	b.WriteString("\n")
	b.WriteString(renderMarkdownDetails("Largest direct children", "| Size | Path |\n| --- | --- |\n", pathSizeRows(report.TopEntries)))
	b.WriteString("\n")
	b.WriteString(renderMarkdownDetails("Largest files", "| Size | Path |\n| --- | --- |\n", pathSizeRows(report.TopFiles)))
	b.WriteString("\n")
	title := "Cleanup by category"
	if selectionMode {
		title += " (selected after exclusions)"
	}
	b.WriteString("## " + title + "\n\n| Size | Category | Count | Why it is usually safe |\n| --- | --- | ---: | --- |\n")
	for _, row := range categoryRows(categorySummaries) {
		b.WriteString(row)
	}
	groupTitle := "Cleanup by group"
	if selectionMode {
		groupTitle += " (selected after exclusions)"
	}
	b.WriteString("\n## " + groupTitle + "\n\n| Size | Count | Group | Latest modified |\n| --- | ---: | --- | --- |\n")
	for _, row := range groupRows(groupSummaries) {
		b.WriteString(row)
	}
	b.WriteString("\n")
	b.WriteString(renderMarkdownDetails("Top cleanup candidates", "| Size | Category | Risk | Kind | Latest modified | Group | Path | Why reviewable |\n| --- | --- | --- | --- | --- | --- | --- | --- |\n", candidateRows(report.SelectedCandidates, 200)))
	if len(report.SelectionMismatches) > 0 {
		b.WriteString("\n## Selection mismatches\n\n| Status | Path | Reason |\n| --- | --- | --- |\n")
		for _, mismatch := range report.SelectionMismatches {
			fmt.Fprintf(&b, "| %s | `%s` | %s |\n", escapeMarkdownCell(mismatch.Status), escapeMarkdownCell(mismatch.Path), escapeMarkdownCell(mismatch.Reason))
		}
	}
	if len(report.CleanIssues) > 0 {
		b.WriteString("\n## Cleanup issues\n\n| Status | Path | Reason | Recovery path |\n| --- | --- | --- | --- |\n")
		for _, issue := range report.CleanIssues {
			recovery := "-"
			if issue.QuarantinePath != "" {
				recovery = "`" + escapeMarkdownCell(issue.QuarantinePath) + "`"
			}
			fmt.Fprintf(&b, "| %s | `%s` | %s | %s |\n",
				escapeMarkdownCell(issue.Status),
				escapeMarkdownCell(issue.Path),
				escapeMarkdownCell(issue.Reason),
				recovery,
			)
		}
	}
	if len(report.InactiveProjects) > 0 {
		b.WriteString("\n## Review-only inactive projects\n\n| Project | Generated bytes | Artifacts | Last relevant activity | Review only | Reason |\n| --- | ---: | ---: | --- | --- | --- |\n")
		for _, project := range report.InactiveProjects {
			fmt.Fprintf(&b, "| `%s` | %s | %d | %s | %t | %s |\n", escapeMarkdownCell(project.Path), humanizeBytes(project.GeneratedBytes), project.GeneratedCount, escapeMarkdownCell(humanizeTimestamp(project.LastActivity)), project.ReviewOnly, escapeMarkdownCell(project.Reason))
		}
	}
	b.WriteString("\n---\nGenerated by reclaimit. Use `reclaimit tui` for interactive selection by parent folder and candidate.\n")
	return b.String()
}

func escapePlant(s string) string {
	return strings.NewReplacer("\\", "\\\\", "\"", "\\\"", "\r", "\\r", "\n", "\\n").Replace(s)
}

func escapePlain(value string) string {
	return strings.NewReplacer("\\", "\\\\", "\r", "\\r", "\n", "\\n", "\t", "\\t", "\x1b", "\\x1b").Replace(value)
}

func escapeMarkdownCode(value string) string {
	return escapeMarkdownCell(strings.NewReplacer("`", "\\`", "\r", "\\r", "\n", "\\n", "\x1b", "\\x1b").Replace(value))
}

func limitCandidates(items []scanner.Candidate, max int) []scanner.Candidate {
	if len(items) <= max {
		return items
	}
	return items[:max]
}

func humanizeBytes(size int64) string {
	units := []string{"B", "KiB", "MiB", "GiB", "TiB"}
	value := float64(size)
	unit := 0
	for value >= 1024 && unit < len(units)-1 {
		value /= 1024
		unit++
	}
	if unit == 0 {
		return fmt.Sprintf("%d %s", size, units[unit])
	}
	return fmt.Sprintf("%.1f %s", value, units[unit])
}

type jsonReport struct {
	SchemaVersion             int                         `json:"schema_version"`
	RuleCatalogVersion        int                         `json:"rule_catalog_version"`
	Root                      string                      `json:"root"`
	TotalBytes                int64                       `json:"total_bytes"`
	FilesystemBytes           int64                       `json:"filesystem_bytes"`
	FreeBytes                 int64                       `json:"free_bytes"`
	AvailableBytes            int64                       `json:"available_bytes"`
	CandidateBytes            int64                       `json:"candidate_bytes"`
	SelectedBytes             int64                       `json:"selected_bytes"`
	DeletedBytes              int64                       `json:"deleted_bytes"`
	ExpectedDeletedBytes      int64                       `json:"expected_deleted_bytes"`
	VerifiedDeletedBytes      int64                       `json:"verified_deleted_bytes"`
	SkippedCleanCandidates    int                         `json:"skipped_clean_candidates"`
	FailedCleanCandidates     int                         `json:"failed_clean_candidates"`
	CleanIssues               []scanner.CleanIssue        `json:"clean_issues"`
	SelectionMismatches       []scanner.SelectionMismatch `json:"selection_mismatches"`
	InactiveProjects          []scanner.InactiveProject   `json:"inactive_projects"`
	TargetPlan                *scanner.TargetPlanSummary  `json:"target_plan,omitempty"`
	EntriesScanned            int64                       `json:"entries_scanned"`
	EntriesSkipped            int64                       `json:"entries_skipped"`
	TruncatedDirectories      int64                       `json:"truncated_directories"`
	MaxDepthReached           int                         `json:"max_depth_reached"`
	Command                   string                      `json:"command"`
	TopEntries                []scanner.PathSize          `json:"top_entries"`
	TopFiles                  []scanner.PathSize          `json:"top_files"`
	CategorySummaries         []scanner.CategorySummary   `json:"category_summaries"`
	GroupSummaries            []scanner.GroupSummary      `json:"group_summaries"`
	SelectedCategorySummaries []scanner.CategorySummary   `json:"selected_category_summaries"`
	SelectedGroupSummaries    []scanner.GroupSummary      `json:"selected_group_summaries"`
	Candidates                []jsonCandidate             `json:"candidates"`
	SelectedCandidates        []jsonCandidate             `json:"selected_candidates"`
}

type jsonCandidate struct {
	Category         string `json:"category"`
	CategoryKey      string `json:"category_key"`
	Path             string `json:"path"`
	Group            string `json:"group"`
	Bytes            int64  `json:"bytes"`
	Description      string `json:"description"`
	SafetyNote       string `json:"safety_note"`
	RiskLevel        string `json:"risk_level"`
	ActivityState    string `json:"activity_state,omitempty"`
	RegenerationCost string `json:"regeneration_cost,omitempty"`
	ModifiedAt       string `json:"modified_at"`
	IsDir            bool   `json:"is_dir"`
}

func renderJSON(report scanner.Report) string {
	catalogVersion := report.RuleCatalogVersion
	if catalogVersion == 0 {
		catalogVersion = scanner.RuleCatalogVersion
	}
	jc := func(c scanner.Candidate) jsonCandidate {
		return jsonCandidate{
			Category:         c.Category,
			CategoryKey:      c.CategoryKey,
			Path:             c.Path,
			Group:            c.Group,
			Bytes:            c.Bytes,
			Description:      c.Description,
			SafetyNote:       candidateSafetyNote(c),
			RiskLevel:        candidateRiskLevel(c),
			ActivityState:    string(c.ActivityState),
			RegenerationCost: string(c.RegenerationCost),
			ModifiedAt:       c.ModifiedAt.Format(time.RFC3339),
			IsDir:            c.IsDir,
		}
	}
	jr := jsonReport{
		SchemaVersion:             1,
		RuleCatalogVersion:        catalogVersion,
		Root:                      report.Root,
		TotalBytes:                report.TotalBytes,
		FilesystemBytes:           report.FilesystemBytes,
		FreeBytes:                 report.FreeBytes,
		AvailableBytes:            report.AvailableBytes,
		CandidateBytes:            report.CandidateBytes,
		SelectedBytes:             report.SelectedBytes,
		DeletedBytes:              report.DeletedBytes,
		ExpectedDeletedBytes:      report.ExpectedDeletedBytes,
		VerifiedDeletedBytes:      report.VerifiedDeletedBytes,
		SkippedCleanCandidates:    report.SkippedCleanCandidates,
		FailedCleanCandidates:     report.FailedCleanCandidates,
		CleanIssues:               report.CleanIssues,
		SelectionMismatches:       report.SelectionMismatches,
		InactiveProjects:          report.InactiveProjects,
		TargetPlan:                report.TargetPlan,
		EntriesScanned:            report.EntriesScanned,
		EntriesSkipped:            report.EntriesSkipped,
		TruncatedDirectories:      report.TruncatedDirectories,
		MaxDepthReached:           report.MaxDepthReached,
		Command:                   report.Command,
		TopEntries:                report.TopEntries,
		TopFiles:                  report.TopFiles,
		CategorySummaries:         report.CategorySummaries,
		GroupSummaries:            report.GroupSummaries,
		SelectedCategorySummaries: report.SelectedCategorySummaries,
		SelectedGroupSummaries:    report.SelectedGroupSummaries,
		Candidates:                make([]jsonCandidate, len(report.Candidates)),
		SelectedCandidates:        make([]jsonCandidate, len(report.SelectedCandidates)),
	}
	for i, c := range report.Candidates {
		jr.Candidates[i] = jc(c)
	}
	for i, c := range report.SelectedCandidates {
		jr.SelectedCandidates[i] = jc(c)
	}
	data, _ := json.MarshalIndent(jr, "", "  ")
	return string(data) + "\n"
}
