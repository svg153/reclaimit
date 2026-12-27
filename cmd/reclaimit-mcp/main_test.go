package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestRunRejectsInvalidArgumentsAndRoots(t *testing.T) {
	file := filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(file, []byte("synthetic"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, args := range map[string][]string{
		"missing-root":   nil,
		"unknown-flag":   {"--unknown"},
		"extra-argument": {"--root", t.TempDir(), "outside"},
		"non-directory":  {"--root", file},
	} {
		t.Run(name, func(t *testing.T) {
			var stderr bytes.Buffer
			if code := run(args, strings.NewReader(""), &bytes.Buffer{}, &stderr); code != 2 || stderr.Len() == 0 {
				t.Fatalf("run(%v) code=%d stderr=%q, want argument error", args, code, stderr.String())
			}
		})
	}
}

func TestRunStopsCleanlyWhenInputCloses(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"--root", t.TempDir()}, strings.NewReader(""), &stdout, &stderr)
	if code != 0 || stdout.Len() != 0 || stderr.Len() != 0 {
		t.Fatalf("run code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
}

func TestMainPassesExitCode(t *testing.T) {
	oldArgs, oldExit := os.Args, exitProcess
	defer func() { os.Args, exitProcess = oldArgs, oldExit }()
	os.Args = []string{"reclaimit-mcp"}
	code := -1
	exitProcess = func(got int) { code = got }
	main()
	if code != 2 {
		t.Fatalf("main exit code = %d, want 2", code)
	}
}

func TestRunReturnsWhenServerStopsCleanly(t *testing.T) {
	oldServe := serveMCP
	defer func() { serveMCP = oldServe }()
	serveMCP = func(context.Context, *mcp.Server, mcp.Transport) error { return nil }

	var stdout, stderr bytes.Buffer
	if code := run([]string{"--root", t.TempDir()}, strings.NewReader(""), &stdout, &stderr); code != 0 {
		t.Fatalf("run code=%d stderr=%q, want clean return", code, stderr.String())
	}
}

func TestRunReportsServerError(t *testing.T) {
	oldServe := serveMCP
	defer func() { serveMCP = oldServe }()
	serveMCP = func(context.Context, *mcp.Server, mcp.Transport) error { return errors.New("synthetic") }
	var stderr bytes.Buffer
	if code := run([]string{"--root", t.TempDir()}, strings.NewReader(""), &bytes.Buffer{}, &stderr); code != 1 || !strings.Contains(stderr.String(), "mcp server stopped") {
		t.Fatalf("run code=%d stderr=%q", code, stderr.String())
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("synthetic write failure") }

func TestRunReturnsFailureWhenDiagnosticWriteFails(t *testing.T) {
	if code := run(nil, strings.NewReader(""), &bytes.Buffer{}, failingWriter{}); code != 1 {
		t.Fatalf("run code=%d, want 1 when diagnostics cannot be written", code)
	}
}
