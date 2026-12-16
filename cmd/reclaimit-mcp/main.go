package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/svg153/reclaimit/internal/mcpserver"
)

var exitProcess = os.Exit
var serveMCP = func(ctx context.Context, server *mcp.Server, transport mcp.Transport) error {
	return server.Run(ctx, transport)
}

type writerCloser struct{ io.Writer }

func (writerCloser) Close() error { return nil }

func main() {
	exitProcess(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, input io.Reader, output, diagnostics io.Writer) int {
	flags := flag.NewFlagSet("reclaimit-mcp", flag.ContinueOnError)
	flags.SetOutput(diagnostics)
	root := flags.String("root", "", "existing directory available to ReclaimIt tools (required)")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if *root == "" || flags.NArg() != 0 {
		if _, err := fmt.Fprintln(diagnostics, "error: provide exactly one --root directory"); err != nil {
			return 1
		}
		return 2
	}

	server, err := mcpserver.NewServer(*root)
	if err != nil {
		if _, writeErr := fmt.Fprintf(diagnostics, "error: %v\n", err); writeErr != nil {
			return 1
		}
		return 2
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	transport := &mcp.IOTransport{
		Reader:        io.NopCloser(input),
		Writer:        writerCloser{output},
		MaxLineLength: 1 << 20,
	}
	if err := serveMCP(ctx, server, transport); err != nil {
		if _, writeErr := fmt.Fprintf(diagnostics, "mcp server stopped: %v\n", err); writeErr != nil {
			return 1
		}
		return 1
	}
	return 0
}
