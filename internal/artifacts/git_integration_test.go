package artifacts

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// runGit executes git inside dir and fails the test on error.
func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL="+os.DevNull,
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %s in %s failed: %v\n%s", strings.Join(args, " "), dir, err, out)
	}
}

func requireGit(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available:", err)
	}
	// #nosec G204 -- test bootstrap; the binary and args are constants,
	// and t.TempDir() is not a real security risk in a test.
	probe := exec.Command("git", "init", "-b", "main", filepath.Join(t.TempDir(), "probe"))
	if out, err := probe.CombinedOutput(); err != nil {
		t.Skipf("git too old for init -b: %v\n%s", err, out)
	}
}

// newCommitRepo creates a repository with one commit and optional remote.
func newCommitRepo(t *testing.T, dir string, remote string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	runGit(t, dir, "init", "-b", "main")
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("# test\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, dir, "add", "README.md")
	runGit(t, dir, "-c", "user.name=test", "-c", "user.email=test@example.com", "commit", "-m", "initial")
	if remote != "" {
		runGit(t, dir, "remote", "add", "origin", remote)
		runGit(t, dir, "push", "-u", "origin", "main")
	}
	return dir
}

func TestClassifyRealGit(t *testing.T) {
	requireGit(t)

	root := t.TempDir()

	// Bare remote with one commit on main, outside the scanned root.
	bare := filepath.Join(t.TempDir(), "remote.git")
	if err := os.MkdirAll(bare, 0o755); err != nil {
		t.Fatal(err)
	}
	runGit(t, bare, "init", "--bare", "-b", "main", bare)

	// Clone with its commit pushed: merged-safe.
	cloneMerged := newCommitRepo(t, filepath.Join(root, "clone-merged"), bare)

	// Clone of the merged repo with a local unpushed commit: unpushed-keep.
	cloneUnpushed := filepath.Join(root, "clone-unpushed")
	runGit(t, root, "clone", bare, cloneUnpushed)
	if err := os.WriteFile(filepath.Join(cloneUnpushed, "local.txt"), []byte("secret work\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, cloneUnpushed, "add", "local.txt")
	runGit(t, cloneUnpushed, "-c", "user.name=test", "-c", "user.email=test@example.com", "commit", "-m", "wip")

	// Clone with a remote but no commits: unknown.
	cloneNoCommits := filepath.Join(root, "clone-nocommits")
	if err := os.MkdirAll(cloneNoCommits, 0o755); err != nil {
		t.Fatal(err)
	}
	runGit(t, cloneNoCommits, "init", "-b", "main")
	runGit(t, cloneNoCommits, "remote", "add", "origin", bare)

	// Clone without any remote: unknown.
	newCommitRepo(t, filepath.Join(root, "clone-noremote"), "")

	// Detached worktree of the merged clone: merged-safe.
	runGit(t, cloneMerged, "worktree", "add", "--detach", filepath.Join(root, "wt-merged"), "HEAD")

	// Detached worktree of the clone with unpushed work: unpushed-keep.
	runGit(t, cloneUnpushed, "worktree", "add", "--detach", filepath.Join(root, "wt-unpushed"), "HEAD")

	// Orphaned shell of a pruned worktree.
	pruned := filepath.Join(root, "pruned-worktree")
	if err := os.MkdirAll(pruned, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pruned, ".git"), []byte("gitdir: "+filepath.Join(bare, "worktrees", "gone")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Plain leftover directory.
	plain := filepath.Join(root, "plain-leftover")
	if err := os.MkdirAll(plain, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(plain, "notes.txt"), []byte("notes\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Nested clone inside a container directory: merged-safe.
	nested := filepath.Join(root, "containers", "nested", "clone")
	if err := os.MkdirAll(filepath.Dir(nested), 0o755); err != nil {
		t.Fatal(err)
	}
	runGit(t, filepath.Dir(nested), "clone", bare, nested)

	report, err := Classify(context.Background(), Options{Root: root})
	if err != nil {
		t.Fatalf("Classify returned error: %v", err)
	}

	got := make(map[string]string)
	for _, entry := range report.Entries {
		rel, err := filepath.Rel(root, entry.Path)
		if err != nil {
			t.Fatal(err)
		}
		got[filepath.ToSlash(rel)] = entry.Verdict
	}

	want := map[string]string{
		"clone-merged":            VerdictMergedSafe,
		"clone-unpushed":          VerdictUnpushedKeep,
		"clone-nocommits":         VerdictUnknown,
		"clone-noremote":          VerdictUnknown,
		"wt-merged":               VerdictMergedSafe,
		"wt-unpushed":             VerdictUnpushedKeep,
		"pruned-worktree":         VerdictOrphanSafe,
		"plain-leftover":          VerdictOrphanSafe,
		"containers/nested/clone": VerdictMergedSafe,
		"containers":              "",
		"containers/nested":       "",
	}
	for rel, verdict := range want {
		gotVerdict, ok := got[rel]
		if verdict == "" {
			if ok {
				t.Errorf("%s should not be reported, got verdict %q", rel, gotVerdict)
			}
			continue
		}
		if !ok {
			t.Errorf("missing entry for %s", rel)
			continue
		}
		if gotVerdict != verdict {
			t.Errorf("%s: verdict = %q, want %q", rel, gotVerdict, verdict)
		}
	}
	for rel := range got {
		if _, ok := want[rel]; !ok {
			t.Errorf("unexpected entry %s with verdict %q", rel, got[rel])
		}
	}
}

func TestClassifyPushedWithLocalData(t *testing.T) {
	if testing.Short() {
		t.Skip("requires real Git")
	}
	requireGit(t)
	for _, scenario := range []struct {
		name   string
		path   string
		stage  bool
		ignore bool
	}{
		{name: "unstaged", path: "README.md"},
		{name: "staged", path: "README.md", stage: true},
		{name: "untracked", path: "local.txt"},
		{name: "ignored", path: "local.txt", ignore: true},
		{name: "nested repository", path: "nested"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			bare := t.TempDir()
			runGit(t, bare, "init", "--bare", "-b", "main")
			root := t.TempDir()
			repo := newCommitRepo(t, root, bare)
			if scenario.ignore {
				if err := os.WriteFile(filepath.Join(repo, ".git", "info", "exclude"), []byte("local.txt\n"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if scenario.name == "nested repository" {
				newCommitRepo(t, filepath.Join(repo, scenario.path), "")
			} else if err := os.WriteFile(filepath.Join(repo, scenario.path), []byte("local work\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			if scenario.stage {
				runGit(t, repo, "add", scenario.path)
			}
			entry := classifyRepo(context.Background(), ExecGit, repo)
			if entry.Verdict == VerdictMergedSafe || entry.Verdict == VerdictOrphanSafe {
				t.Errorf("local data received a safe verdict: %+v", entry)
			}
		})
	}
}
