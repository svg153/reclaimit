package artifacts

import (
	"errors"
	"strings"
	"testing"
)

// failWriter is an io.Writer that always returns an error.
type failWriter struct{}

func (failWriter) Write(p []byte) (int, error) {
	return 0, errors.New("write failed")
}

// failAfterWriter is an io.Writer that succeeds for the first N writes,
// then fails. Used to cover error paths that occur after the tabwriter flush.
type failAfterWriter struct {
	writesRemaining int
}

func (w *failAfterWriter) Write(p []byte) (int, error) {
	if w.writesRemaining <= 0 {
		return 0, errors.New("write failed after N writes")
	}
	w.writesRemaining--
	return len(p), nil
}

func TestRenderPlainWriteError(t *testing.T) {
	err := Render(failWriter{}, sampleReport(), "plain")
	if err == nil {
		t.Fatal("expected error from plain render, got nil")
	}
	if !strings.Contains(err.Error(), "write failed") {
		t.Errorf("error = %v, want it to contain 'write failed'", err)
	}
}

func TestRenderJSONWriteError(t *testing.T) {
	err := Render(failWriter{}, sampleReport(), "json")
	if err == nil {
		t.Fatal("expected error from JSON render, got nil")
	}
	if !strings.Contains(err.Error(), "write failed") {
		t.Errorf("error = %v, want it to contain 'write failed'", err)
	}
}

func TestRenderPlainPostFlushError(t *testing.T) {
	// Allow zero writes so the tabwriter flush fails immediately.
	// This covers the Flush error path.
	w := &failAfterWriter{writesRemaining: 0}
	err := Render(w, sampleReport(), "plain")
	if err == nil {
		t.Fatal("expected error from flush write, got nil")
	}
	if !strings.Contains(err.Error(), "write failed after N writes") {
		t.Errorf("error = %v, want it to mention 'write failed after N writes'", err)
	}
}

// selectiveFailWriter succeeds for writes that do NOT contain failOn,
// and fails for writes that do. Used to cover post-flush error paths.
type selectiveFailWriter struct {
	failOn string
}

func (w *selectiveFailWriter) Write(p []byte) (int, error) {
	if strings.Contains(string(p), w.failOn) {
		return 0, errors.New("selective write failed")
	}
	return len(p), nil
}

func TestRenderPlainRootWriteError(t *testing.T) {
	// The tabwriter flush succeeds (it writes table content, not "Root:"),
	// but the subsequent Root line write fails.
	w := &selectiveFailWriter{failOn: "Root:"}
	err := Render(w, sampleReport(), "plain")
	if err == nil {
		t.Fatal("expected error from Root write, got nil")
	}
	if !strings.Contains(err.Error(), "selective write failed") {
		t.Errorf("error = %v, want 'selective write failed'", err)
	}
}

func TestRenderPlainSummaryWriteError(t *testing.T) {
	// Tabwriter flush and Root write succeed, but the first summary line fails.
	w := &selectiveFailWriter{failOn: "merged-safe:"}
	err := Render(w, sampleReport(), "plain")
	if err == nil {
		t.Fatal("expected error from summary write, got nil")
	}
	if !strings.Contains(err.Error(), "selective write failed") {
		t.Errorf("error = %v, want 'selective write failed'", err)
	}
}
