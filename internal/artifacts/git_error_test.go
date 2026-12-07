package artifacts

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestExecGitContextCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // cancel immediately

	_, err := ExecGit(ctx, "/tmp", "status")
	if err == nil {
		t.Fatal("expected error from cancelled context, got nil")
	}
	if !strings.Contains(err.Error(), "context canceled") {
		t.Errorf("error = %v, want it to mention 'context canceled'", err)
	}
}

func TestExecGitContextTimeout(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 1*time.Millisecond)
	defer cancel()

	// Give it a moment to ensure the context expires.
	time.Sleep(2 * time.Millisecond)

	_, err := ExecGit(ctx, "/tmp", "status")
	if err == nil {
		t.Fatal("expected error from timeout, got nil")
	}
	if !strings.Contains(err.Error(), "context deadline exceeded") {
		t.Errorf("error = %v, want it to mention 'context deadline exceeded'", err)
	}
}
