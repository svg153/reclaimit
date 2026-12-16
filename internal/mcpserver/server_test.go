package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/svg153/reclaimit/internal/scanner"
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

func TestServerProtocolBootstrapRejectsUnknownTools(t *testing.T) {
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
	t.Cleanup(func() {
		if err := serverSession.Close(); err != nil {
			t.Errorf("close server session: %v", err)
		}
	})
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "test"}, nil)
	clientSession, err := client.Connect(context.Background(), clientTransport, nil)
	if err != nil {
		t.Fatalf("initialize client: %v", err)
	}
	t.Cleanup(func() {
		if err := clientSession.Close(); err != nil {
			t.Errorf("close client session: %v", err)
		}
	})
	tools, err := clientSession.ListTools(context.Background(), &mcp.ListToolsParams{})
	if err != nil {
		t.Fatalf("list tools: %v", err)
	}
	names := make([]string, 0, len(tools.Tools))
	for _, tool := range tools.Tools {
		names = append(names, tool.Name)
	}
	sort.Strings(names)
	if !reflect.DeepEqual(names, []string{"list", "overview"}) {
		t.Fatalf("bootstrap tools=%v, want exactly overview and list", names)
	}
	result, err := clientSession.CallTool(context.Background(), &mcp.CallToolParams{
		Name: "clean", Arguments: map[string]any{},
	})
	if err == nil && (result == nil || !result.IsError) {
		t.Fatalf("unknown clean call result=%v err=%v, want rejection", result, err)
	}
	data, err := os.ReadFile(fixture)
	if err != nil || string(data) != "synthetic" {
		t.Fatalf("MCP bootstrap changed fixture: contents=%q error=%v", data, err)
	}
}

func TestServerProtocolOverviewAndListTools(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "package.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	fixture := filepath.Join(root, "node_modules", "pkg", "index.js")
	if err := os.MkdirAll(filepath.Dir(fixture), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fixture, []byte("synthetic"), 0o600); err != nil {
		t.Fatal(err)
	}
	deep := root
	for i := 0; i < 21; i++ {
		deep = filepath.Join(deep, "depth")
	}
	if err := os.MkdirAll(deep, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(deep, "leaf.bin"), []byte("depth"), 0o600); err != nil {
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
	t.Cleanup(func() {
		if err := serverSession.Close(); err != nil {
			t.Errorf("close server session: %v", err)
		}
	})
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "test"}, nil)
	clientSession, err := client.Connect(context.Background(), clientTransport, nil)
	if err != nil {
		t.Fatalf("initialize client: %v", err)
	}
	t.Cleanup(func() {
		if err := clientSession.Close(); err != nil {
			t.Errorf("close client session: %v", err)
		}
	})
	tools, err := clientSession.ListTools(context.Background(), &mcp.ListToolsParams{})
	if err != nil {
		t.Fatalf("list tools: %v", err)
	}
	names := make([]string, 0, len(tools.Tools))
	for _, tool := range tools.Tools {
		names = append(names, tool.Name)
	}
	sort.Strings(names)
	if !reflect.DeepEqual(names, []string{"list", "overview"}) {
		t.Errorf("tools = %v, want exactly overview and list", names)
	}
	for _, name := range []string{"overview", "list"} {
		result, err := clientSession.CallTool(context.Background(), &mcp.CallToolParams{
			Name: name, Arguments: map[string]any{},
		})
		if err != nil || result == nil || result.IsError || result.StructuredContent == nil {
			t.Errorf("%s result=%v err=%v, want a successful structured response", name, result, err)
			continue
		}
		encoded, err := json.Marshal(result.StructuredContent)
		if err != nil {
			t.Errorf("%s response is not JSON: %v", name, err)
			continue
		}
		wire, wireErr := json.Marshal(result)
		if wireErr != nil || len(wire) > maxResponseBytes || strings.Contains(string(encoded), root) {
			t.Errorf("%s response exceeds the size/privacy contract: bytes=%d contains_absolute_root=%v err=%v", name, len(wire), strings.Contains(string(encoded), root), wireErr)
		}
		if name == "overview" {
			var output struct {
				Categories     []json.RawMessage `json:"categories"`
				DepthTruncated *bool             `json:"depth_truncated"`
			}
			if err := json.Unmarshal(encoded, &output); err != nil || output.DepthTruncated == nil || !*output.DepthTruncated || len(output.Categories) > 32 {
				t.Errorf("overview response omitted bounded categories or depth truncation: %s (%v)", encoded, err)
			}
		} else {
			var output struct {
				Items          []struct {
					Path string `json:"path"`
				} `json:"items"`
				DepthTruncated *bool `json:"depth_truncated"`
			}
			if err := json.Unmarshal(encoded, &output); err != nil || output.DepthTruncated == nil || !*output.DepthTruncated || len(output.Items) > 100 {
				t.Errorf("list response omitted bounded items or depth truncation: %s (%v)", encoded, err)
				continue
			}
			if len(output.Items) == 0 {
				t.Error("list response omitted the synthetic candidate")
			}
			for _, item := range output.Items {
				path := filepath.FromSlash(item.Path)
				if item.Path == "" || filepath.IsAbs(path) || path == ".." || strings.HasPrefix(path, ".."+string(filepath.Separator)) {
					t.Errorf("list path %q is not root-relative", item.Path)
				}
			}
		}
	}
	data, err := os.ReadFile(fixture)
	if err != nil || string(data) != "synthetic" {
		t.Fatalf("MCP tools changed fixture: contents=%q error=%v", data, err)
	}
}

func TestOverviewFromReportCapsCategories(t *testing.T) {
	summaries := make([]scanner.CategorySummary, maxCategories+2)
	for i := range summaries {
		summaries[i] = scanner.CategorySummary{CategoryKey: fmt.Sprintf("category-%d", i)}
	}
	output := overviewFromReport(scanner.Report{CategorySummaries: summaries})
	if len(output.Categories) != maxCategories || !output.CategoriesTruncated {
		t.Fatalf("overview categories=%d truncated=%v", len(output.Categories), output.CategoriesTruncated)
	}
}

func TestListFromReportCapsItemsAndKeepsRelativePaths(t *testing.T) {
	root := t.TempDir()
	candidates := make([]scanner.Candidate, maxListItems+2)
	for i := range candidates {
		candidates[i] = scanner.Candidate{
			CategoryKey: "test-category", Path: filepath.Join(root, "candidate-"+strconv.Itoa(i)), Bytes: int64(i),
		}
	}
	output, err := listFromReport(scanner.Report{Candidates: candidates}, root)
	if err != nil {
		t.Fatal(err)
	}
	if len(output.Items) != maxListItems || !output.ItemsTruncated {
		t.Fatalf("list items=%d truncated=%v", len(output.Items), output.ItemsTruncated)
	}
	for _, item := range output.Items {
		if filepath.IsAbs(filepath.FromSlash(item.Path)) {
			t.Fatalf("list path %q is absolute", item.Path)
		}
	}
}

func TestScanBudgetErrorIsSafeAndReturnsNoReport(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"one", "two"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	report, err := scanWithLimit(context.Background(), root, 1)
	if err == nil || err.Error() != "scan exceeds the configured entry budget" || strings.Contains(err.Error(), root) {
		t.Fatalf("budget error = %v, want safe refusal", err)
	}
	if !reflect.DeepEqual(report, scanner.Report{}) {
		t.Fatalf("budget error returned partial report: %+v", report)
	}
}

func TestListFromReportRejectsUnsafeAndOversizedPaths(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside")
	if _, err := listFromReport(scanner.Report{Candidates: []scanner.Candidate{{Path: outside}}}, root); err == nil {
		t.Fatal("out-of-root candidate was accepted")
	}

	longPath := filepath.Join(root, strings.Repeat("x", maxListPathBytes+1))
	output, err := listFromReport(scanner.Report{Candidates: []scanner.Candidate{{Path: longPath}}}, root)
	if err != nil {
		t.Fatalf("long relative path: %v", err)
	}
	if len(output.Items) != 0 || !output.ItemsTruncated {
		t.Fatalf("long path output=%+v, want omitted item with truncation marker", output)
	}
}

func TestScanErrorsAreSafe(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	report, err := scanWithLimit(ctx, t.TempDir(), maxScanEntries)
	if err == nil || err.Error() != "request canceled" || !reflect.DeepEqual(report, scanner.Report{}) {
		t.Fatalf("canceled scan report=%+v err=%v, want safe cancellation and no report", report, err)
	}

	missing := filepath.Join(t.TempDir(), "missing")
	report, err = scanWithLimit(context.Background(), missing, maxScanEntries)
	if err == nil || err.Error() != "scan failed" || strings.Contains(err.Error(), missing) || !reflect.DeepEqual(report, scanner.Report{}) {
		t.Fatalf("failed scan report=%+v err=%v, want generic refusal and no report", report, err)
	}
}

func TestResponseSizeIsBounded(t *testing.T) {
	large := listOutput{Items: []listItem{{Path: strings.Repeat("x", maxStructuredBytes)}}}
	if err := checkResponseSize(large); err == nil || strings.Contains(err.Error(), strings.Repeat("x", 32)) {
		t.Fatalf("oversized response error = %v, want generic refusal", err)
	}
}
