package mcpserver

import (
	"errors"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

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
	return mcp.NewServer(
		&mcp.Implementation{Name: "reclaimit", Version: "dev"},
		&mcp.ServerOptions{Logger: logger},
	), nil
}
