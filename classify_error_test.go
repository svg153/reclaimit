package reclaimit

import (
	"bytes"
	"strings"
	"testing"
)

func TestRun_ClassifyNonExistentRoot(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := Run([]string{"classify", "--root", "/nonexistent/path/that/does/not/exist"}, &stdout, &stderr)
	if code != 1 {
		t.Errorf("expected exit 1 for non-existent root, got %d", code)
	}
	if !strings.Contains(stderr.String(), "error:") {
		t.Errorf("unexpected stderr: %s", stderr.String())
	}
}
