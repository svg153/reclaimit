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

const (
	maxScanEntries        int64 = 20_000
	maxScanDepth                = 20
	maxScanWorkers              = 4
	maxListItems                = 100
	maxCategories               = 32
	maxResponseBytes            = 32 * 1024
	maxStructuredBytes          = (maxResponseBytes - 2048) / 3
	maxListPathBytes            = 64
)

type overviewInput struct{}
type listInput struct{}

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
	return server, nil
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
