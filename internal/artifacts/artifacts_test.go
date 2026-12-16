package artifacts

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testSHA = "0123456789abcdef0123456789abcdef01234567"

type fakeGit struct {
	responses map[string]string
	errs      map[string]error
	calls     []string
}

func (f *fakeGit) run(ctx context.Context, dir string, args ...string) (string, error) {
	key := strings.Join(args, " ")
	f.calls = append(f.calls, key)
	if err, ok := f.errs[key]; ok {
		return "", err
	}
	out, ok := f.responses[key]
	if !ok {
		return "", &fakeGitError{key}
	}
	return out, nil
}

type fakeGitError struct{ cmd string }

func (e *fakeGitError) Error() string { return "unexpected git call: " + e.cmd }

// newRepo creates a candidate directory with a .git directory marker.
func newRepo(t *testing.T, root, name string) string {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Join(path, ".git"), 0o755); err != nil {
		t.Fatalf("creating repo %s: %v", name, err)
	}
	if err := os.WriteFile(filepath.Join(path, "file.txt"), []byte("data"), 0o644); err != nil {
		t.Fatalf("writing repo file: %v", err)
	}
	return path
}

// newGitFileRepo creates a candidate whose .git is a worktree pointer file.
// pointerContent is written verbatim into .git.
func newGitFileRepo(t *testing.T, root, name, pointerContent string) string {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatalf("creating %s: %v", name, err)
	}
	if err := os.WriteFile(filepath.Join(path, ".git"), []byte(pointerContent), 0o644); err != nil {
		t.Fatalf("writing .git pointer: %v", err)
	}
	return path
}

func mergedSafeResponses() map[string]string {
	return map[string]string{
		"remote":                      "origin\n",
		"rev-parse HEAD":              testSHA + "\n",
		"rev-parse --abbrev-ref HEAD": "main\n",
		"log --branches --not --remotes --format=%H": "\n",
		"branch -r --contains " + testSHA:            "  origin/HEAD -> origin/main\n  origin/main\n",
		"--no-optional-locks status --porcelain=v1 -z --untracked-files=all --ignored=matching --ignore-submodules=none": "",
		"ls-files -v --stage -z": "",
	}
}

func TestClassify(t *testing.T) {
	tests := []struct {
		name        string
		setup       func(t *testing.T, root string)
		git         *fakeGit
		want        map[string]string // relative path under root -> verdict
		wantReason  map[string]string // relative path -> substring expected in reason
		wantNoGit   bool
		wantSummary map[string]int // verdict -> count
	}{
		{
			name: "merged safe clone",
			setup: func(t *testing.T, root string) {
				newRepo(t, root, "clone")
			},
			git: &fakeGit{responses: mergedSafeResponses()},
			want: map[string]string{
				"clone": VerdictCachedReachableReview,
			},
			wantReason: map[string]string{
				"clone": "cached remote-tracking ref",
			},
			wantSummary: map[string]int{VerdictCachedReachableReview: 1},
		},
		{
			name: "unpushed commits keep",
			setup: func(t *testing.T, root string) {
				newRepo(t, root, "clone")
			},
			git: &fakeGit{responses: map[string]string{
				"remote":                      "origin\n",
				"rev-parse HEAD":              testSHA + "\n",
				"rev-parse --abbrev-ref HEAD": "main\n",
				"log --branches --not --remotes --format=%H": "ffffffffffffffffffffffffffffffffffffffff\n",
			}},
			want: map[string]string{
				"clone": VerdictUnpushedKeep,
			},
			wantReason: map[string]string{
				"clone": "no remote",
			},
		},
		{
			name: "head absent from all remotes keeps",
			setup: func(t *testing.T, root string) {
				newRepo(t, root, "clone")
			},
			git: &fakeGit{responses: map[string]string{
				"remote":                      "origin\n",
				"rev-parse HEAD":              testSHA + "\n",
				"rev-parse --abbrev-ref HEAD": "main\n",
				"log --branches --not --remotes --format=%H": "\n",
				"branch -r --contains " + testSHA:            "",
			}},
			want: map[string]string{
				"clone": VerdictUnpushedKeep,
			},
			wantReason: map[string]string{
				"clone": "contained in no cached remote-tracking branch",
			},
		},
		{
			name: "no remote is unknown",
			setup: func(t *testing.T, root string) {
				newRepo(t, root, "clone")
			},
			git: &fakeGit{responses: map[string]string{"remote": ""}},
			want: map[string]string{
				"clone": VerdictUnknown,
			},
			wantReason: map[string]string{
				"clone": "no remote configured",
			},
		},
		{
			name: "remote listing failure is unknown",
			setup: func(t *testing.T, root string) {
				newRepo(t, root, "clone")
			},
			git: &fakeGit{errs: map[string]error{
				"remote": errors.New("git blew up"),
			}},
			want: map[string]string{
				"clone": VerdictUnknown,
			},
			wantReason: map[string]string{
				"clone": "git remote listing failed",
			},
		},
		{
			name: "rev-parse failure is unknown",
			setup: func(t *testing.T, root string) {
				newRepo(t, root, "clone")
			},
			git: &fakeGit{responses: map[string]string{"remote": "origin\n"}, errs: map[string]error{
				"rev-parse HEAD": errors.New("fatal: ambiguous argument 'HEAD'"),
			}},
			want: map[string]string{
				"clone": VerdictUnknown,
			},
			wantReason: map[string]string{
				"clone": "rev-parse HEAD failed",
			},
		},
		{
			name: "unpushed check failure is unknown",
			setup: func(t *testing.T, root string) {
				newRepo(t, root, "clone")
			},
			git: &fakeGit{responses: map[string]string{"remote": "origin\n", "rev-parse HEAD": testSHA + "\n"}, errs: map[string]error{
				"log --branches --not --remotes --format=%H": errors.New("boom"),
			}},
			want: map[string]string{
				"clone": VerdictUnknown,
			},
			wantReason: map[string]string{
				"clone": "unpushed-commit check failed",
			},
		},
		{
			name: "containment check failure is unknown",
			setup: func(t *testing.T, root string) {
				newRepo(t, root, "clone")
			},
			git: &fakeGit{responses: map[string]string{
				"remote":         "origin\n",
				"rev-parse HEAD": testSHA + "\n",
				"log --branches --not --remotes --format=%H": "\n",
			}, errs: map[string]error{
				"branch -r --contains " + testSHA: errors.New("boom"),
			}},
			want: map[string]string{
				"clone": VerdictUnknown,
			},
			wantReason: map[string]string{
				"clone": "containment check failed",
			},
		},
		{
			name: "plain directory without git metadata is review only",
			setup: func(t *testing.T, root string) {
				dir := filepath.Join(root, "leftover")
				if err := os.MkdirAll(dir, 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("hello"), 0o644); err != nil {
					t.Fatal(err)
				}
			},
			git:         &fakeGit{responses: map[string]string{}},
			want:        map[string]string{"leftover": "orphan-review"},
			wantNoGit:   true,
			wantSummary: map[string]int{"orphan-review": 1},
		},
		{
			name: "dangling worktree pointer is review only",
			setup: func(t *testing.T, root string) {
				newGitFileRepo(t, root, "pruned", "gitdir: "+filepath.Join(root, "gone", "worktrees", "x"))
			},
			git:       &fakeGit{responses: map[string]string{}},
			want:      map[string]string{"pruned": "orphan-review"},
			wantNoGit: true,
			wantReason: map[string]string{
				"pruned": "no longer exists",
			},
		},
		{
			name: "malformed git pointer file is review only",
			setup: func(t *testing.T, root string) {
				newGitFileRepo(t, root, "broken", "this is not a pointer")
			},
			git:       &fakeGit{responses: map[string]string{}},
			want:      map[string]string{"broken": "orphan-review"},
			wantNoGit: true,
			wantReason: map[string]string{
				"broken": "malformed .git pointer file",
			},
		},
		{
			name: "worktree with absolute pointer is classified",
			setup: func(t *testing.T, root string) {
				adminDir := t.TempDir()
				newGitFileRepo(t, root, "wt", "gitdir: "+adminDir+"\n")
			},
			git: &fakeGit{responses: mergedSafeResponses()},
			want: map[string]string{
				"wt": VerdictCachedReachableReview,
			},
		},
		{
			name: "worktree with relative pointer is classified",
			setup: func(t *testing.T, root string) {
				path := newGitFileRepo(t, root, "wt", "gitdir: ./admin\n")
				if err := os.MkdirAll(filepath.Join(path, "admin"), 0o755); err != nil {
					t.Fatal(err)
				}
			},
			git: &fakeGit{responses: mergedSafeResponses()},
			want: map[string]string{
				"wt": VerdictCachedReachableReview,
			},
		},
		{
			name: "container directory is descended into",
			setup: func(t *testing.T, root string) {
				clone := filepath.Join(root, "containers", "clone")
				if err := os.MkdirAll(filepath.Join(clone, ".git"), 0o755); err != nil {
					t.Fatal(err)
				}
			},
			git: &fakeGit{responses: mergedSafeResponses()},
			want: map[string]string{
				filepath.Join("containers", "clone"): VerdictCachedReachableReview,
			},
		},
		{
			name: "empty container with no artifacts is review only",
			setup: func(t *testing.T, root string) {
				if err := os.MkdirAll(filepath.Join(root, "empty-container"), 0o755); err != nil {
					t.Fatal(err)
				}
			},
			git:       &fakeGit{responses: map[string]string{}},
			want:      map[string]string{"empty-container": "orphan-review"},
			wantNoGit: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			tt.setup(t, root)
			if err := os.WriteFile(filepath.Join(root, "loose-file.txt"), []byte("x"), 0o644); err != nil {
				t.Fatal(err)
			}

			report, err := Classify(context.Background(), Options{Root: root, Git: tt.git.run})
			if err != nil {
				t.Fatalf("Classify returned error: %v", err)
			}

			got := make(map[string]Entry)
			for _, entry := range report.Entries {
				rel, err := filepath.Rel(root, entry.Path)
				if err != nil {
					t.Fatalf("relative path: %v", err)
				}
				got[filepath.ToSlash(rel)] = entry
			}
			if len(got) != len(tt.want) {
				t.Fatalf("expected %d entries, got %d: %+v", len(tt.want), len(got), report.Entries)
			}
			for rel, wantVerdict := range tt.want {
				entry, ok := got[filepath.ToSlash(rel)]
				if !ok {
					t.Fatalf("missing entry for %q", rel)
				}
				if entry.Verdict != wantVerdict {
					t.Errorf("%s: verdict = %q, want %q (reason: %s)", rel, entry.Verdict, wantVerdict, entry.Reason)
				}
				if want, ok := tt.wantReason[rel]; ok && !strings.Contains(entry.Reason, want) {
					t.Errorf("%s: reason = %q, want it to contain %q", rel, entry.Reason, want)
				}
			}
			if tt.wantNoGit && len(tt.git.calls) != 0 {
				t.Errorf("expected no git calls, got %v", tt.git.calls)
			}
			for verdict, count := range tt.wantSummary {
				found := 0
				for _, summary := range report.Summaries {
					if summary.Verdict == verdict {
						found = summary.Count
					}
				}
				if found != count {
					t.Errorf("summary %s: count = %d, want %d", verdict, found, count)
				}
			}
			// Entries must be sorted by path for deterministic output.
			for i := 1; i < len(report.Entries); i++ {
				if report.Entries[i-1].Path >= report.Entries[i].Path {
					t.Fatalf("entries not sorted by path: %q then %q", report.Entries[i-1].Path, report.Entries[i].Path)
				}
			}
		})
	}
}

func TestClassifyRemoteVerification(t *testing.T) {
	makeRepo := func(t *testing.T) string {
		root := t.TempDir()
		return newRepo(t, root, "clone")
	}
	t.Run("explicit remote confirms reachability", func(t *testing.T) {
		root := t.TempDir()
		newRepo(t, root, "clone")
		git := &fakeGit{responses: map[string]string{
			"remote":                      "origin\n",
			"rev-parse HEAD":              testSHA,
			"rev-parse --abbrev-ref HEAD": "main",
			"log --branches --not --remotes --format=%H": "",
			"branch -r --contains " + testSHA:            "origin/main\n",
			"ls-remote --heads -- origin":                testSHA + "\trefs/heads/main\n",
			"merge-base -- " + testSHA + " " + testSHA:   testSHA,
			"--no-optional-locks status --porcelain=v1 -z --untracked-files=all --ignored=matching --ignore-submodules=none": "",
			"ls-files -v --stage -z": "",
		}}
		report, err := Classify(context.Background(), Options{Root: root, VerifyRemote: true, Git: git.run})
		if err != nil {
			t.Fatalf("Classify with explicit remote verification: %v", err)
		}
		if len(report.Entries) != 1 {
			t.Fatalf("Classify returned %d entries, want 1", len(report.Entries))
		}
		entry := report.Entries[0]
		if entry.Verdict != VerdictMergedSafe || !strings.Contains(entry.Reason, "explicitly verified") {
			t.Fatalf("explicit verification result = %+v", entry)
		}
		for _, call := range git.calls {
			if strings.HasPrefix(call, "fetch ") || call == "fetch" {
				t.Fatalf("remote verification mutated refs by fetching: %v", git.calls)
			}
		}
	})
	t.Run("offline or auth failure is unknown and redacted", func(t *testing.T) {
		git := &fakeGit{responses: map[string]string{
			"remote":                      "origin\n",
			"rev-parse HEAD":              testSHA,
			"rev-parse --abbrev-ref HEAD": "main",
			"log --branches --not --remotes --format=%H": "",
			"branch -r --contains " + testSHA:            "origin/main\n",
		}, errs: map[string]error{
			"ls-remote --heads -- origin": errors.New("failed https://user:secret@example.test/private.git"),
		}}
		entry := classifyRepoWithOptions(context.Background(), git.run, makeRepo(t), true)
		if entry.Verdict != VerdictUnknown || !strings.Contains(entry.Reason, "explicit remote verification failed") {
			t.Fatalf("remote failure result = %+v", entry)
		}
		if strings.Contains(entry.Reason, "secret") || strings.Contains(entry.Reason, "example.test") {
			t.Fatalf("remote transport details leaked into reason: %q", entry.Reason)
		}
	})
}

func TestClassifyErrors(t *testing.T) {
	tests := []struct {
		name    string
		root    string
		wantErr string
	}{
		{
			name:    "missing root",
			root:    filepath.Join(t.TempDir(), "missing"),
			wantErr: "classify root",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Classify(context.Background(), Options{Root: tt.root})
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("error = %v, want it to contain %q", err, tt.wantErr)
			}
		})
	}

	t.Run("root is not a directory", func(t *testing.T) {
		file := filepath.Join(t.TempDir(), "file.txt")
		if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := Classify(context.Background(), Options{Root: file})
		if err == nil || !strings.Contains(err.Error(), "is not a directory") {
			t.Fatalf("error = %v, want 'is not a directory'", err)
		}
	})

	t.Run("cancelled context", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := Classify(ctx, Options{Root: t.TempDir()})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("error = %v, want context.Canceled", err)
		}
	})
}

func TestFirstRemoteBranch(t *testing.T) {
	tests := []struct {
		name   string
		output string
		want   string
	}{
		{name: "single remote branch", output: "  origin/main\n", want: "origin/main"},
		{name: "skips symbolic ref line", output: "  origin/HEAD -> origin/main\n  origin/main\n", want: "origin/main"},
		{name: "empty output", output: "", want: ""},
		{name: "only whitespace", output: "\n  \n", want: ""},
		{name: "multiple remotes", output: "  origin/main\n  upstream/main\n", want: "origin/main"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := firstRemoteBranch(tt.output); got != tt.want {
				t.Errorf("firstRemoteBranch(%q) = %q, want %q", tt.output, got, tt.want)
			}
		})
	}
}

func TestShortSHA(t *testing.T) {
	tests := []struct {
		name string
		sha  string
		want string
	}{
		{name: "long sha truncated", sha: testSHA, want: "0123456789ab"},
		{name: "short sha unchanged", sha: "abc123", want: "abc123"},
		{name: "empty", sha: "", want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := shortSHA(tt.sha); got != tt.want {
				t.Errorf("shortSHA(%q) = %q, want %q", tt.sha, got, tt.want)
			}
		})
	}
}

func TestSummarize(t *testing.T) {
	entries := []Entry{
		{Verdict: VerdictMergedSafe, Bytes: 10},
		{Verdict: VerdictMergedSafe, Bytes: 5},
		{Verdict: VerdictUnknown, Bytes: 3},
	}
	summaries := summarize(entries)
	if len(summaries) != len(verdictOrder) {
		t.Fatalf("expected %d summaries, got %d", len(verdictOrder), len(summaries))
	}
	byVerdict := make(map[string]VerdictSummary)
	for _, summary := range summaries {
		byVerdict[summary.Verdict] = summary
	}
	if got := byVerdict[VerdictMergedSafe]; got.Count != 2 || got.Bytes != 15 {
		t.Errorf("merged-safe summary = %+v, want count 2 bytes 15", got)
	}
	if got := byVerdict[VerdictUnpushedKeep]; got.Count != 0 || got.Bytes != 0 {
		t.Errorf("unpushed-keep summary = %+v, want zero", got)
	}
}
