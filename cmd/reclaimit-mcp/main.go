package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/svg153/reclaimit/internal/mcpserver"
)

func main() {
	root := flag.String("root", "", "existing directory available to ReclaimIt tools (required)")
	flag.CommandLine.SetOutput(os.Stderr)
	flag.Parse()
	if *root == "" {
		fmt.Fprintln(os.Stderr, "error: --root is required")
		os.Exit(2)
	}

	server, err := mcpserver.NewServer(*root)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(2)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := server.Run(ctx, &mcp.StdioTransport{MaxLineLength: 1 << 20}); err != nil {
		fmt.Fprintf(os.Stderr, "mcp server stopped: %v\n", err)
		os.Exit(1)
	}
}
