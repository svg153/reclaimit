package mcpserver

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/svg153/reclaimit/internal/scanner"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestNewServerRejectsInvalidRoots(t *testing.T) {
	file := filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(file, []byte("synthetic"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, root := range map[string]string{
		"empty": "", "missing": filepath.Join(t.TempDir(), "missing"), "file": file,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := NewServer(root); err == nil {
				t.Fatalf("NewServer(%q) succeeded; want invalid-root error", root)
			}
		})
	}
}

func TestServerProtocolOverview(t *testing.T) {
	root := t.TempDir()
	fixture := filepath.Join(root, "unchanged")
	if err := os.WriteFile(fixture, []byte("synthetic"), 0o600); err != nil {
		t.Fatal(err)
	}
	server, err := NewServer(root)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}

	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	serverSession, err := server.Connect(context.Background(), serverTransport, nil)
	if err != nil {
		t.Fatalf("connect server: %v", err)
	}
	defer serverSession.Close()

	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "test"}, nil)
	clientSession, err := client.Connect(context.Background(), clientTransport, nil)
	if err != nil {
		t.Fatalf("initialize client: %v", err)
	}
	defer clientSession.Close()

	tools, err := clientSession.ListTools(context.Background(), &mcp.ListToolsParams{})
	if err != nil {
		t.Fatalf("list tools: %v", err)
	}
	if len(tools.Tools) != 1 || tools.Tools[0].Name != "overview" {
		t.Fatalf("tools = %#v, want only overview in bootstrap", tools.Tools)
	}

	result, err := clientSession.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      "overview",
		Arguments: map[string]any{},
	})
	if err != nil {
		t.Fatalf("call overview: %v", err)
	}
	if result.IsError || len(result.Content) == 0 {
		t.Fatalf("overview result = %#v", result)
	}
	data, err := os.ReadFile(fixture)
	if err != nil || string(data) != "synthetic" {
		t.Fatalf("tool changed fixture: contents=%q error=%v", data, err)
	}
}

func TestScanOverviewErrorsAreRedacted(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := scanOverview(ctx, t.TempDir()); err == nil || err.Error() != "request canceled" {
		t.Fatalf("canceled scan error = %v, want redacted cancellation", err)
	}

	root := filepath.Join(t.TempDir(), "missing")
	if _, err := scanOverview(context.Background(), root); err == nil ||
		err.Error() != "overview scan failed" || strings.Contains(err.Error(), root) {
		t.Fatalf("invalid-root scan error = %v, want redacted failure", err)
	}
}

func TestOverviewFromReportCapsCategoryDetails(t *testing.T) {
	summaries := make([]scanner.CategorySummary, maxCategories+2)
	for i := range summaries {
		summaries[i] = scanner.CategorySummary{CategoryKey: fmt.Sprintf("category-%02d", i), Bytes: int64(i), Count: i}
	}
	output := overviewFromReport(scanner.Report{
		SelectedCandidates:        []scanner.Candidate{{}, {}},
		SelectedBytes:             42,
		AvailableBytes:            84,
		SelectedCategorySummaries: summaries,
	})
	if output.SelectedCandidates != 2 || output.SelectedBytes != 42 || output.AvailableBytes != 84 ||
		len(output.Categories) != maxCategories || !output.CategoriesTruncated {
		t.Fatalf("overview = %+v", output)
	}
	if output.Categories[0].Key != "category-00" || output.Categories[len(output.Categories)-1].Key != "category-31" {
		t.Fatalf("categories were not bounded in order: %+v", output.Categories)
	}
}
