package mcpserver

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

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
	if err != nil || len(tools.Tools) != 0 {
		t.Fatalf("bootstrap tools=%v err=%v, want no tools in Unit 1", tools, err)
	}
	result, err := clientSession.CallTool(context.Background(), &mcp.CallToolParams{
		Name: "overview", Arguments: map[string]any{},
	})
	if err == nil && (result == nil || !result.IsError) {
		t.Fatalf("unknown overview call result=%v err=%v, want rejection", result, err)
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
	var names []string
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
		if len(encoded) > 24*1024 || strings.Contains(string(encoded), root) {
			t.Errorf("%s response exceeds the size/privacy contract: bytes=%d contains_absolute_root=%v", name, len(encoded), strings.Contains(string(encoded), root))
		}
		if name == "overview" {
			var output struct {
				Categories     []json.RawMessage `json:"categories"`
				DepthTruncated *bool             `json:"depth_truncated"`
			}
			if err := json.Unmarshal(encoded, &output); err != nil || output.DepthTruncated == nil || len(output.Categories) > 32 {
				t.Errorf("overview response omitted bounded categories or depth truncation: %s (%v)", encoded, err)
			}
		} else {
			var output struct {
				Items          []struct {
					Path string `json:"path"`
				} `json:"items"`
				DepthTruncated *bool `json:"depth_truncated"`
			}
			if err := json.Unmarshal(encoded, &output); err != nil || output.DepthTruncated == nil || len(output.Items) > 100 {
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
