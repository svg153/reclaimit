package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/svg153/reclaimit/internal/scanner"
)

const maxScanEntries int64 = 20_000
const maxScanDepth = 20
const maxScanWorkers = 4
const maxListItems = 100
const maxCategories = 32
const maxResponseBytes = 32 * 1024
const maxStructuredBytes = (maxResponseBytes - 2048) / 3
const maxListPathBytes = 64

type overviewInput struct{}
type listInput struct{}

type pathInput struct {
	Path string `json:"path"`
}

type inspectOutput struct {
	Path        string `json:"path"`
	Category    string `json:"category"`
	CategoryKey string `json:"category_key"`
	Bytes       int64  `json:"bytes"`
	Description string `json:"description,omitempty"`
	SafetyNote  string `json:"safety_note,omitempty"`
	RiskLevel   string `json:"risk_level"`
}

type explainOutput struct {
	Path              string `json:"path"`
	RuleID            string `json:"rule_id,omitempty"`
	Display           string `json:"display,omitempty"`
	RiskLevel         string `json:"risk_level,omitempty"`
	Matched           bool   `json:"matched"`
	EvidenceSatisfied bool   `json:"evidence_satisfied"`
	Outcome           string `json:"outcome"`
	Reason            string `json:"reason"`
}

type categoryOverview struct {
	Key   string `json:"key"`
	Bytes int64  `json:"bytes"`
	Count int    `json:"count"`
}

type overviewOutput struct {
	CandidateCount       int                `json:"candidate_count"`
	CandidateBytes       int64              `json:"candidate_bytes"`
	AvailableBytes       int64              `json:"available_bytes"`
	Categories           []categoryOverview `json:"categories"`
	CategoriesTruncated  bool               `json:"categories_truncated"`
	DepthTruncated       bool               `json:"depth_truncated"`
	TruncatedDirectories int64              `json:"truncated_directories"`
}

type listItem struct {
	Category string `json:"category"`
	Path     string `json:"path"`
	Bytes    int64  `json:"bytes"`
}

type listOutput struct {
	CandidateCount       int        `json:"candidate_count"`
	Items                []listItem `json:"items"`
	ItemsTruncated       bool       `json:"items_truncated"`
	DepthTruncated       bool       `json:"depth_truncated"`
	TruncatedDirectories int64      `json:"truncated_directories"`
}

// NewServer creates a read-only MCP server scoped to one explicit existing directory.
func NewServer(root string) (*mcp.Server, error) {
	if root == "" {
		return nil, errors.New("an explicit root is required")
	}
	absolute, err := filepath.Abs(root)
	if err != nil {
		return nil, errors.New("root could not be resolved")
	}
	canonical, err := filepath.EvalSymlinks(absolute)
	if err != nil {
		return nil, errors.New("root could not be resolved")
	}
	info, err := os.Stat(canonical)
	if err != nil || !info.IsDir() {
		return nil, errors.New("root must be an existing directory")
	}
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	server := mcp.NewServer(
		&mcp.Implementation{Name: "reclaimit", Version: "dev"},
		&mcp.ServerOptions{Logger: logger},
	)
	mcp.AddTool(server, &mcp.Tool{
		Name: "overview", Description: "Return a bounded summary for the configured root.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ overviewInput) (*mcp.CallToolResult, overviewOutput, error) {
		report, err := scan(ctx, canonical)
		if err != nil {
			return nil, overviewOutput{}, err
		}
		output := overviewFromReport(report)
		if err := checkResponseSize(output); err != nil {
			return nil, overviewOutput{}, err
		}
		return nil, output, nil
	})
	mcp.AddTool(server, &mcp.Tool{
		Name: "list", Description: "List bounded candidates with paths relative to the configured root.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ listInput) (*mcp.CallToolResult, listOutput, error) {
		report, err := scan(ctx, canonical)
		if err != nil {
			return nil, listOutput{}, err
		}
		output, err := listFromReport(report, canonical)
		if err != nil {
			return nil, listOutput{}, err
		}
		if err := checkResponseSize(output); err != nil {
			return nil, listOutput{}, err
		}
		return nil, output, nil

	})
	mcp.AddTool(server, &mcp.Tool{
		Name: "inspect", Description: "Inspect one bounded candidate using a root-relative path.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input pathInput) (*mcp.CallToolResult, inspectOutput, error) {
		target, relative, err := resolveToolPath(canonical, input.Path)
		if err != nil {
			return nil, inspectOutput{}, err
		}
		report, err := scan(ctx, canonical)
		if err != nil {
			return nil, inspectOutput{}, err
		}
		for _, candidate := range report.Candidates {
			if filepath.Clean(candidate.Path) != target {
				continue
			}
			output := inspectOutput{
				Path:        relative,
				Category:    candidate.Category,
				CategoryKey: candidate.CategoryKey,
				Bytes:       candidate.Bytes,
				Description: candidate.Description,
				SafetyNote:  candidate.SafetyNote,
				RiskLevel:   candidate.RiskLevel,
			}
			if err := checkResponseSize(output); err != nil {
				return nil, inspectOutput{}, err
			}
			return nil, output, nil
		}
		return nil, inspectOutput{}, errors.New("path is not an inspectable candidate")
	})
	mcp.AddTool(server, &mcp.Tool{
		Name: "explain", Description: "Explain a rule match for one root-relative path.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input pathInput) (*mcp.CallToolResult, explainOutput, error) {
		target, relative, err := resolveToolPath(canonical, input.Path)
		if err != nil {
			return nil, explainOutput{}, err
		}
		explanation, err := scanner.ExplainRulePath(ctx, target, canonical, scanner.BuiltInRuleCatalog())
		if err != nil {
			return nil, explainOutput{}, errors.New("path explanation failed")
		}
		output := explainOutput{
			Path:              relative,
			RuleID:            explanation.RuleID,
			Display:           explanation.Display,
			RiskLevel:         explanation.RiskLevel,
			Matched:           explanation.Matched,
			EvidenceSatisfied: explanation.EvidenceSatisfied,
			Outcome:           explanation.Outcome,
			Reason:            explanation.Reason,
		}
		if err := checkResponseSize(output); err != nil {
			return nil, explainOutput{}, err
		}
		return nil, output, nil
	})
	registerUnit4Tools(server, canonical)
	return server, nil
}

func resolveToolPath(root, requested string) (string, string, error) {
	if requested == "" || len(requested) > 256 || strings.ContainsAny(requested, "\\\x00:") ||
		strings.HasPrefix(requested, "/") || filepath.IsAbs(filepath.FromSlash(requested)) {
		return "", "", errors.New("path must be a root-relative path")
	}
	local := filepath.FromSlash(requested)
	if filepath.Clean(local) != local || filepath.VolumeName(local) != "" {
		return "", "", errors.New("path must be a root-relative path")
	}
	for _, part := range strings.Split(requested, "/") {
		if part == "" || part == "." || part == ".." {
			return "", "", errors.New("path must be a root-relative path")
		}
	}
	target, err := filepath.EvalSymlinks(filepath.Join(root, local))
	if err != nil {
		return "", "", errors.New("path is unavailable")
	}
	relative, err := filepath.Rel(root, target)
	if err != nil || filepath.IsAbs(relative) || relative == "." || relative == ".." ||
		strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return "", "", errors.New("path is outside the configured root")
	}
	return filepath.Clean(target), filepath.ToSlash(relative), nil
}

func scan(ctx context.Context, root string) (scanner.Report, error) {
	return scanWithLimit(ctx, root, maxScanEntries)
}

func scanWithLimit(ctx context.Context, root string, maxEntries int64) (scanner.Report, error) {
	report, err := scanner.AnalyzeWithContext(ctx, "analyze", scanner.AnalyzeOptions{
		Root: root, GroupMode: "repo", MaxDepth: maxScanDepth, Workers: maxScanWorkers,
		MaxEntries: maxEntries,
	}, nil)
	if err == nil {
		return report, nil
	}
	if ctx.Err() != nil {
		return scanner.Report{}, errors.New("request canceled")
	}
	if errors.Is(err, scanner.ErrTraversalBudgetExceeded) {
		return scanner.Report{}, errors.New("scan exceeds the configured entry budget")
	}
	return scanner.Report{}, errors.New("scan failed")
}

func overviewFromReport(report scanner.Report) overviewOutput {
	output := overviewOutput{
		CandidateCount:       len(report.Candidates),
		CandidateBytes:       report.CandidateBytes,
		AvailableBytes:       report.AvailableBytes,
		Categories:           make([]categoryOverview, 0, min(len(report.CategorySummaries), maxCategories)),
		CategoriesTruncated:  len(report.CategorySummaries) > maxCategories,
		DepthTruncated:       report.TruncatedDirectories > 0,
		TruncatedDirectories: report.TruncatedDirectories,
	}
	for i, summary := range report.CategorySummaries {
		if i >= maxCategories {
			break
		}
		output.Categories = append(output.Categories, categoryOverview{
			Key: summary.CategoryKey, Bytes: summary.Bytes, Count: summary.Count,
		})
	}
	return output
}

func listFromReport(report scanner.Report, root string) (listOutput, error) {
	output := listOutput{
		CandidateCount:       len(report.Candidates),
		Items:                make([]listItem, 0, min(len(report.Candidates), maxListItems)),
		ItemsTruncated:       len(report.Candidates) > maxListItems,
		DepthTruncated:       report.TruncatedDirectories > 0,
		TruncatedDirectories: report.TruncatedDirectories,
	}
	for i, candidate := range report.Candidates {
		if i >= maxListItems {
			break
		}
		relative, err := filepath.Rel(root, candidate.Path)
		if err != nil || filepath.IsAbs(relative) || relative == ".." ||
			strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
			return listOutput{}, errors.New("candidate path could not be safely represented")
		}
		relative = filepath.ToSlash(relative)
		if len(relative) > maxListPathBytes {
			output.ItemsTruncated = true
			continue
		}
		output.Items = append(output.Items, listItem{
			Category: candidate.CategoryKey, Path: relative, Bytes: candidate.Bytes,
		})
	}
	return output, nil
}

func checkResponseSize(value any) error {
	encoded, err := json.Marshal(value)
	if err != nil || len(encoded) > maxStructuredBytes {
		return errors.New("response exceeds the configured size limit")
	}
	return nil
}
