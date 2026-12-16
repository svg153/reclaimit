package mcpserver

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestNewServerRequiresExplicitRoot(t *testing.T) {
	if _, err := NewServer(""); err == nil {
		t.Fatal("NewServer accepted an empty root")
	}
}

func TestServerProtocolOverview(t *testing.T) {
	root := t.TempDir()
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
	if _, err := os.Stat(filepath.Join(root, "unchanged")); !os.IsNotExist(err) {
		t.Fatalf("tool changed fixture root: stat error = %v", err)
	}
}
