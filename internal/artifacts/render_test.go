package artifacts

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func sampleReport() Report {
	return Report{
		Root: "/tmp/root",
		Entries: []Entry{
			{Path: "/tmp/root/a", Bytes: 2048, Verdict: VerdictMergedSafe, Reason: "HEAD abc is contained in remote branch origin/main"},
			{Path: "/tmp/root/b", Bytes: 10, Verdict: VerdictUnpushedKeep, Reason: "local branches contain commits that exist on no remote"},
		},
		Summaries: []VerdictSummary{
			{Verdict: VerdictMergedSafe, Count: 1, Bytes: 2048},
			{Verdict: VerdictUnpushedKeep, Count: 1, Bytes: 10},
			{Verdict: VerdictOrphanSafe, Count: 0, Bytes: 0},
			{Verdict: VerdictUnknown, Count: 0, Bytes: 0},
		},
	}
}

func TestRenderPlain(t *testing.T) {
	var buf bytes.Buffer
	err := Render(&buf, sampleReport(), "plain")
	if err != nil {
		t.Fatalf("Render returned error: %v", err)
	}
	out := buf.String()
	for _, want := range []string{
		"PATH",
		"/tmp/root/a",
		"2.0 KiB",
		VerdictMergedSafe,
		VerdictUnpushedKeep,
		"Root: /tmp/root",
		"merged-safe: 1 dir(s), 2.0 KiB",
		"unpushed-keep: 1 dir(s), 10 B",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("plain output missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "orphan-safe:") || strings.Contains(out, "unknown:") {
		t.Errorf("zero-count summaries should be omitted:\n%s", out)
	}
}

func TestRenderPlainEmptyReport(t *testing.T) {
	var buf bytes.Buffer
	err := Render(&buf, Report{Root: "/tmp/empty"}, "plain")
	if err != nil {
		t.Fatalf("Render returned error: %v", err)
	}
	if !strings.Contains(buf.String(), "No git worktrees or clones found.") {
		t.Errorf("empty report output = %q", buf.String())
	}
}

func TestRenderJSON(t *testing.T) {
	var buf bytes.Buffer
	err := Render(&buf, sampleReport(), "json")
	if err != nil {
		t.Fatalf("Render returned error: %v", err)
	}
	var decoded Report
	if err := json.Unmarshal(buf.Bytes(), &decoded); err != nil {
		t.Fatalf("output is not valid JSON: %v\n%s", err, buf.String())
	}
	if decoded.Root != "/tmp/root" || len(decoded.Entries) != 2 {
		t.Errorf("decoded report = %+v", decoded)
	}
	if decoded.Entries[0].Verdict != VerdictMergedSafe || decoded.Entries[0].Bytes != 2048 {
		t.Errorf("first entry = %+v", decoded.Entries[0])
	}
}

func TestRenderUnsupportedFormat(t *testing.T) {
	var buf bytes.Buffer
	err := Render(&buf, sampleReport(), "markdown")
	if err == nil || !strings.Contains(err.Error(), "unsupported format") {
		t.Fatalf("error = %v, want unsupported format error", err)
	}
}

func TestRenderEmptyFormatDefaultsToPlain(t *testing.T) {
	var buf bytes.Buffer
	if err := Render(&buf, sampleReport(), ""); err != nil {
		t.Fatalf("Render returned error: %v", err)
	}
	if !strings.Contains(buf.String(), "PATH") {
		t.Errorf("empty format should render plain text:\n%s", buf.String())
	}
}

func TestHumanizeBytes(t *testing.T) {
	tests := []struct {
		name  string
		bytes int64
		want  string
	}{
		{name: "zero", bytes: 0, want: "0 B"},
		{name: "bytes", bytes: 512, want: "512 B"},
		{name: "exact kibibyte", bytes: 1024, want: "1.0 KiB"},
		{name: "kibibytes", bytes: 1536, want: "1.5 KiB"},
		{name: "mebibyte", bytes: 1 << 20, want: "1.0 MiB"},
		{name: "gibibyte", bytes: 3 * (1 << 30), want: "3.0 GiB"},
		{name: "terabyte cap", bytes: 100 << 40, want: "100.0 TiB"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := humanizeBytes(tt.bytes); got != tt.want {
				t.Errorf("humanizeBytes(%d) = %q, want %q", tt.bytes, got, tt.want)
			}
		})
	}
}
