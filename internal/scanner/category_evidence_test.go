package scanner

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestEvidenceGroupMatchesDeclaredConstraints(t *testing.T) {
	directory := t.TempDir()
	if got := evidenceGroupMatches(directory, nil, nil, nil); got {
		t.Fatal("empty evidence group must not match")
	}
	if got := evidenceGroupMatches(directory, []string{"manifest.json"}, nil, nil); got {
		t.Fatal("missing any marker matched")
	}
	write := func(name string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(directory, name), []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("manifest.json")
	if got := evidenceGroupMatches(directory, []string{"manifest.json", "other.json"}, nil, nil); !got {
		t.Fatal("present any marker did not match")
	}
	if got := evidenceGroupMatches(directory, nil, []string{"manifest.json", "lock.json"}, nil); got {
		t.Fatal("missing all marker matched")
	}
	write("lock.json")
	if got := evidenceGroupMatches(directory, nil, []string{"manifest.json", "lock.json"}, nil); !got {
		t.Fatal("all present markers did not match")
	}
	if got := evidenceGroupMatches(directory, []string{"manifest.json"}, nil, []string{"manifest.json"}); got {
		t.Fatal("prohibited marker did not exclude evidence")
	}
}

func TestEvidenceIsUntrackedWithoutRepositoryAndWithoutGitConstraint(t *testing.T) {
	root := t.TempDir()
	candidate := filepath.Join(root, "cache")
	if !evidenceIsUntracked(context.Background(), candidate, root, root, RuleEvidence{RequireUntracked: true}) {
		t.Fatal("untracked path outside a Git repository should preserve existing behavior")
	}
	if !evidenceIsUntracked(context.Background(), candidate, root, root, RuleEvidence{}) {
		t.Fatal("evidence without Git constraints should pass")
	}
}

func TestBuiltInCategoryEvidenceHelpers(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "package.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !hasCategoryEvidence(context.Background(), filepath.Join(root, "node_modules"), "node-modules", root) {
		t.Fatal("built-in category evidence should be satisfied")
	}
	if !categoryRequiresEvidence("node-modules") || categoryRequiresEvidence("python-cache") {
		t.Fatal("built-in evidence requirement lookup returned incorrect values")
	}
}
