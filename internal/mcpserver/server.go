package mcpserver

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/svg153/reclaimit/internal/scanner"
)

const (
	maxScanDepth  = 6
	maxWorkers    = 4
	maxPageSize   = 16
	maxCategories = 32
)

type overviewInput struct{}

type categoryOverview struct {
	Key   string `json:"key"`
	Bytes int64  `json:"bytes"`
	Count int    `json:"count"`
}

type overviewOutput struct {
	SelectedCandidates  int                `json:"selected_candidates"`
	SelectedBytes       int64              `json:"selected_bytes"`
	AvailableBytes      int64              `json:"available_bytes"`
	Categories          []categoryOverview `json:"categories"`
	CategoriesTruncated bool               `json:"categories_truncated"`
}

// NewServer creates a read-only MCP server scoped to one existing directory.
// The configured root is resolved once so requests cannot change their scope.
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
		&mcp.ServerOptions{Logger: logger, PageSize: maxPageSize},
	)
	mcp.AddTool(server, &mcp.Tool{
		Name:        "overview",
		Description: "Return a bounded, read-only summary for the configured root.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ overviewInput) (*mcp.CallToolResult, overviewOutput, error) {
		output, err := scanOverview(ctx, canonical)
		return nil, output, err
	})
	return server, nil
}

func scanOverview(ctx context.Context, root string) (overviewOutput, error) {
	report, err := scanner.AnalyzeWithContext(ctx, "analyze", scanner.AnalyzeOptions{
		Root:      root,
		GroupMode: "repo",
		MaxDepth:  maxScanDepth,
		Workers:   maxWorkers,
	}, nil)
	if err != nil {
		if ctx.Err() != nil {
			return overviewOutput{}, errors.New("request canceled")
		}
		return overviewOutput{}, errors.New("overview scan failed")
	}
	return overviewFromReport(report), nil
}

func overviewFromReport(report scanner.Report) overviewOutput {
	output := overviewOutput{
		SelectedCandidates:  len(report.SelectedCandidates),
		SelectedBytes:       report.SelectedBytes,
		AvailableBytes:      report.AvailableBytes,
		Categories:          make([]categoryOverview, 0, min(len(report.SelectedCategorySummaries), maxCategories)),
		CategoriesTruncated: len(report.SelectedCategorySummaries) > maxCategories,
	}
	for i, summary := range report.SelectedCategorySummaries {
		if i >= maxCategories {
			break
		}
		output.Categories = append(output.Categories, categoryOverview{
			Key: summary.CategoryKey, Bytes: summary.Bytes, Count: summary.Count,
		})
	}
	return output
}
