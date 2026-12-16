package reclaimit

import (
	"bytes"
	"strings"
	"testing"
)

func TestRunAnalyzeSARIF(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := Run([]string{"analyze", "--root", t.TempDir(), "--format", "sarif"}, &stdout, &stderr)
	if code != 0 || !strings.Contains(stdout.String(), `"version":"2.1.0"`) {
		t.Fatalf("Run analyze SARIF code=%d stderr=%q stdout=%q", code, stderr.String(), stdout.String())
	}
}
