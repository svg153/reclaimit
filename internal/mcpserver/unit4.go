package mcpserver

import (
	"context"
	"errors"
	"path/filepath"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/svg153/reclaimit/internal/artifacts"
	"github.com/svg153/reclaimit/internal/scanner"
)

const maxClassifyEntries = 100
const maxPlanCandidates = 32

type classifyInput struct{}

type classifyEntry struct {
	Path    string `json:"path"`
	Bytes   int64  `json:"bytes"`
	Verdict string `json:"verdict"`
}

type classifyOutput struct {
	RemoteVerificationPerformed bool                    `json:"remote_verification_performed"`
	Entries                     []classifyEntry         `json:"entries"`
	Summaries                   []artifacts.VerdictSummary `json:"summaries"`
	EntriesTruncated            bool                    `json:"entries_truncated"`
}

type planPreviewInput struct {
	TargetAvailableBytes int64 `json:"target_available_bytes"`
}

type planCandidate struct {
	Path  string `json:"path"`
	Bytes int64  `json:"bytes"`
}

type planPreviewOutput struct {
	Plan        scanner.TargetPlanSummary `json:"plan"`
	Candidates  []planCandidate           `json:"candidates"`
	Truncated   bool                      `json:"truncated"`
}

func registerUnit4Tools(server *mcp.Server, root string) {
	mcp.AddTool(server, &mcp.Tool{
		Name: "classify", Description: "Classify local Git artifacts for review; remote verification is disabled.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ classifyInput) (*mcp.CallToolResult, classifyOutput, error) {
		report, err := artifacts.Classify(ctx, artifacts.Options{Root: root, Workers: maxScanWorkers, VerifyRemote: false, MaxEntries: maxScanEntries})
		if err != nil {
			if ctx.Err() != nil {
				return nil, classifyOutput{}, errors.New("request canceled")
			}
			return nil, classifyOutput{}, errors.New("classification failed")
		}
		summaries := make([]artifacts.VerdictSummary, 0, len(report.Summaries))
		for _, summary := range report.Summaries {
			if summary.Count > 0 { summaries = append(summaries, summary) }
		}
		output := classifyOutput{
			RemoteVerificationPerformed: false,
			Entries: make([]classifyEntry, 0, min(len(report.Entries), maxClassifyEntries)),
			Summaries: summaries,
			EntriesTruncated: len(report.Entries) > maxClassifyEntries,
		}
		for i, entry := range report.Entries {
			if i >= maxClassifyEntries {
				break
			}
			relative, err := planRelativePath(root, entry.Path)
			if err != nil {
				output.EntriesTruncated = true
				continue
			}
			output.Entries = append(output.Entries, classifyEntry{Path: relative, Bytes: entry.Bytes, Verdict: entry.Verdict})
		}
		if err := checkResponseSize(output); err != nil {
			return nil, classifyOutput{}, err
		}
		return nil, output, nil
	})
	mcp.AddTool(server, &mcp.Tool{
		Name: "plan-preview", Description: "Preview a bounded read-only reclaim plan for a target available-space amount.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input planPreviewInput) (*mcp.CallToolResult, planPreviewOutput, error) {
		if input.TargetAvailableBytes < 0 {
			return nil, planPreviewOutput{}, errors.New("plan preview request is invalid")
		}
		report, err := scanner.AnalyzeWithContext(ctx, "plan-preview", scanner.AnalyzeOptions{
			Root: root, GroupMode: "repo", MaxDepth: maxScanDepth, Workers: maxScanWorkers,
			MaxEntries: maxScanEntries, TargetPlanning: true,
		}, nil)
		if err != nil {
			if ctx.Err() != nil {
				return nil, planPreviewOutput{}, errors.New("request canceled")
			}
			return nil, planPreviewOutput{}, errors.New("plan preview failed")
		}
		plan, err := scanner.PlanForTarget(report, input.TargetAvailableBytes)
		if err != nil {
			return nil, planPreviewOutput{}, errors.New("plan preview request is invalid")
		}
		output := planPreviewOutput{
			Plan: plan.Summary(),
			Candidates: make([]planCandidate, 0, min(len(plan.Candidates), maxPlanCandidates)),
			Truncated: len(plan.Candidates) > maxPlanCandidates,
		}
		for i, candidate := range plan.Candidates {
			if i >= maxPlanCandidates {
				break
			}
			relative, err := planRelativePath(root, candidate.Path)
			if err != nil {
				output.Truncated = true
				continue
			}
			output.Candidates = append(output.Candidates, planCandidate{Path: relative, Bytes: candidate.Bytes})
		}
		if err := checkResponseSize(output); err != nil {
			return nil, planPreviewOutput{}, err
		}
		return nil, output, nil
	})
}

func planRelativePath(root, target string) (string, error) {
	relative, err := filepath.Rel(root, target)
	if err != nil || filepath.IsAbs(relative) || relative == "." || relative == ".." ||
		len(relative) > maxListPathBytes || len(relative) > 0 && relative[:2] == ".."+string(filepath.Separator) {
		return "", errors.New("candidate path is outside the configured root")
	}
	return filepath.ToSlash(relative), nil
}
