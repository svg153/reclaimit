package reclaimit

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestRunAnalyzeSARIF(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := Run([]string{"analyze", "--root", t.TempDir(), "--format", "sarif"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("Run analyze SARIF code=%d stderr=%q", code, stderr.String())
	}
	var document struct {
		Version string `json:"version"`
		Runs    []struct {
			Results []json.RawMessage `json:"results"`
		} `json:"runs"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &document); err != nil {
		t.Fatalf("decode SARIF output: %v\n%s", err, stdout.String())
	}
	if document.Version != "2.1.0" || len(document.Runs) != 1 || len(document.Runs[0].Results) != 0 {
		t.Fatalf("unexpected empty-root SARIF: %+v", document)
	}
}
