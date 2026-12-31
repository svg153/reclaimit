package artifacts

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestClassifyRefusesOversizedTreeWithoutPartialReport(t *testing.T) {
	root := t.TempDir()
	repo := newRepo(t, root, "repo")
	for i := 0; i < 20_050; i++ {
		name := filepath.Join(repo, fmt.Sprintf("file-%05d", i))
		if err := os.WriteFile(name, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := Classify(context.Background(), Options{Root: root}); err != nil {
		t.Fatalf("zero MaxEntries changed legacy behavior: %v", err)
	}
	report, err := Classify(context.Background(), Options{Root: root, MaxEntries: 20_000})
	if !errors.Is(err, ErrTraversalBudgetExceeded) {
		t.Fatalf("error=%v, want finite traversal refusal", err)
	}
	if len(report.Entries) != 0 || len(report.Summaries) != 0 {
		t.Fatalf("budget refusal returned partial report: %+v", report)
	}
}
