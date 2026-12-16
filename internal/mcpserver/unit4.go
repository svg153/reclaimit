package mcpserver

import (
	"context"
	"errors"
	"path/filepath"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/svg153/reclaimit/internal/artifacts"
)

const maxClassifyEntries = 100

type classifyInput struct{}
type classifyEntry struct {
	Path string `json:"path"`
	Bytes int64 `json:"bytes"`
	Verdict string `json:"verdict"`
}
type classifyOutput struct {
	RemoteVerificationPerformed bool `json:"remote_verification_performed"`
	Entries []classifyEntry `json:"entries"`
	Summaries []artifacts.VerdictSummary `json:"summaries"`
	EntriesTruncated bool `json:"entries_truncated"`
}

func registerUnit4Tools(server *mcp.Server, root string) {
	mcp.AddTool(server, &mcp.Tool{
		Name: "classify", Description: "Classify local Git artifacts for review; remote verification is disabled.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ classifyInput) (*mcp.CallToolResult, classifyOutput, error) {
		report, err := artifacts.Classify(ctx, artifacts.Options{Root: root, Workers: maxScanWorkers, VerifyRemote: false, MaxEntries: maxScanEntries})
		if err != nil {
			if ctx.Err() != nil { return nil, classifyOutput{}, errors.New("request canceled") }
			return nil, classifyOutput{}, errors.New("classification failed")
		}
		output, err := classifyFromReport(report, root)
		if err != nil { return nil, classifyOutput{}, err }
		return nil, output, nil
	})
}

func classifyRelativePath(root, target string) (string, error) {
	relative, err := filepath.Rel(root, target)
	if err != nil || filepath.IsAbs(relative) || relative == "." || relative == ".." ||
		len(relative) > maxListPathBytes || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return "", errors.New("candidate path is outside the configured root")
	}
	return filepath.ToSlash(relative), nil
}

func classifyFromReport(report artifacts.Report, root string) (classifyOutput, error) {
	summaries := make([]artifacts.VerdictSummary, 0, len(report.Summaries))
	for _, summary := range report.Summaries {
		if summary.Count > 0 { summaries = append(summaries, summary) }
	}
	output := classifyOutput{RemoteVerificationPerformed: false,
		Entries: make([]classifyEntry, 0, min(len(report.Entries), maxClassifyEntries)),
		Summaries: summaries, EntriesTruncated: len(report.Entries) > maxClassifyEntries}
	for i, entry := range report.Entries {
		if i >= maxClassifyEntries { break }
		relative, err := classifyRelativePath(root, entry.Path)
		if err != nil { output.EntriesTruncated = true; continue }
		output.Entries = append(output.Entries, classifyEntry{Path: relative, Bytes: entry.Bytes, Verdict: entry.Verdict})
	}
	if err := checkResponseSize(output); err != nil { return classifyOutput{}, err }
	return output, nil
}
