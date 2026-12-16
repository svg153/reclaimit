package mcpserver

import (
	"context"
	"os"
	"path/filepath"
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
