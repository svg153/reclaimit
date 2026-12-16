package scanner

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/svg153/reclaimit/internal/process"
)

func analyzeConfig(root string) AnalyzeOptions {
	return AnalyzeOptions{
		Root:             root,
		GroupMode:        "repo",
		GroupDepth:       1,
		TopFiles:         20,
		TopGroups:        20,
		TopEntries:       15,
		MinCandidateSize: 1,
	}
}

func TestAnalyzeRejectsInvalidFiltersBeforeFilesystemAccess(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*AnalyzeOptions)
		want   string
	}{
		{
			name: "unknown category",
			mutate: func(opts *AnalyzeOptions) {
				opts.IncludeCategories = []string{"node-module"}
			},
			want: "unknown category",
		},
		{
			name: "negative candidate size",
			mutate: func(opts *AnalyzeOptions) {
				opts.MinCandidateSize = -1
			},
			want: ">= 0",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			opts := analyzeConfig(filepath.Join(t.TempDir(), "missing"))
			tt.mutate(&opts)
			_, err := AnalyzeWithOptions("analyze", opts, nil)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("AnalyzeWithOptions error = %v, want %q", err, tt.want)
			}
		})
	}
}

func TestAnalyzeSkipsPermissionDeniedDir(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix permission semantics")
	}
	if os.Getuid() == 0 {
		t.Skip("root bypasses permission checks")
	}
	root := t.TempDir()
	repo := filepath.Join(root, "project")
	mustMkdir(t, filepath.Join(repo, ".git"))
	mustWriteFile(t, filepath.Join(repo, "package.json"), "{}")
	mustMkdir(t, filepath.Join(repo, "node_modules"))
	mustWriteFile(t, filepath.Join(repo, "node_modules", "dep.js"), strings.Repeat("a", 2<<20))

	locked := filepath.Join(root, "locked")
	mustMkdir(t, locked)
	mustWriteFile(t, filepath.Join(locked, "secret.bin"), strings.Repeat("z", 1<<20))
	if err := os.Chmod(locked, 0o000); err != nil {
		t.Fatalf("chmod: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })

	report, err := AnalyzeWithOptions("analyze", analyzeConfig(root), nil)
	if err != nil {
		t.Fatalf("Analyze should skip unreadable dirs, got error: %v", err)
	}
	if len(report.Candidates) != 1 {
		t.Fatalf("expected 1 candidate from the readable tree, got %d", len(report.Candidates))
	}
}

func TestAnalyzeIgnoresSymlinks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink creation is unreliable on Windows CI")
	}
	root := t.TempDir()
	repo := filepath.Join(root, "project")
	mustMkdir(t, filepath.Join(repo, ".git"))
	mustWriteFile(t, filepath.Join(repo, "package.json"), "{}")
	mustMkdir(t, filepath.Join(repo, "node_modules", "pkg"))
	mustWriteFile(t, filepath.Join(repo, "node_modules", "pkg", "bundle.js"), strings.Repeat("a", 2<<20))

	// A symlink that both mirrors a candidate and forms a cycle back to the repo.
	if err := os.Symlink(filepath.Join(repo, "node_modules"), filepath.Join(repo, "mirror")); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	if err := os.Symlink(repo, filepath.Join(repo, "self")); err != nil {
		t.Fatalf("symlink: %v", err)
	}

	report, err := AnalyzeWithOptions("analyze", analyzeConfig(root), nil)
	if err != nil {
		t.Fatalf("Analyze returned error: %v", err)
	}
	if len(report.Candidates) != 1 {
		t.Fatalf("expected symlinks to be skipped (1 candidate), got %d", len(report.Candidates))
	}
}

func TestExcludeGroupAndPathCombined(t *testing.T) {
	root := t.TempDir()
	repoA := filepath.Join(root, "repo-a")
	repoB := filepath.Join(root, "repo-b")
	repoC := filepath.Join(root, "repo-c")
	for _, repo := range []string{repoA, repoB, repoC} {
		mustMkdir(t, filepath.Join(repo, ".git"))
		mustWriteFile(t, filepath.Join(repo, "package.json"), "{}")
		mustMkdir(t, filepath.Join(repo, "node_modules"))
		mustWriteFile(t, filepath.Join(repo, "node_modules", "dep.js"), strings.Repeat("x", 2<<20))
	}

	cfg := analyzeConfig(root)
	cfg.ExcludeGroups = []string{repoA}
	cfg.ExcludePaths = []string{filepath.Join(repoB, "node_modules")}

	report, err := AnalyzeWithOptions("analyze", cfg, nil)
	if err != nil {
		t.Fatalf("Analyze returned error: %v", err)
	}
	if len(report.Candidates) != 3 {
		t.Fatalf("expected 3 detected candidates, got %d", len(report.Candidates))
	}
	if len(report.SelectedCandidates) != 1 {
		t.Fatalf("expected exclusions to leave 1 selected candidate, got %d", len(report.SelectedCandidates))
	}
	if report.SelectedCandidates[0].Group != repoC {
		t.Fatalf("expected repo-c to survive exclusions, got %s", report.SelectedCandidates[0].Group)
	}
}

func TestAnalyzeFindsBunCache(t *testing.T) {
	root := t.TempDir()

	// Bun download cache: ~/.bun/install/cache. The parent can also contain the
	// runtime and global tools, so only the exact cache subtree is a candidate.
	bunGlobal := filepath.Join(root, ".bun", "install", "cache")
	mustMkdir(t, bunGlobal)
	mustWriteFile(t, filepath.Join(bunGlobal, "cache.json"), strings.Repeat("x", 1024))

	// Scan Global Cache (root is scan target)
	report, err := AnalyzeWithOptions("analyze", analyzeConfig(root), nil)
	if err != nil {
		t.Fatalf("Analyze returned error: %v", err)
	}

	foundGlobal := false
	for _, c := range report.Candidates {
		if c.CategoryKey == "bun-cache" && c.Path == bunGlobal {
			foundGlobal = true
			if c.Bytes != 1024 {
				t.Errorf("expected global cache candidate size 1024, got %d", c.Bytes)
			}
		}
	}
	if !foundGlobal {
		t.Error("expected to find Bun download cache as candidate")
	}
}

func TestAnalyzeInactiveProjectsAreReviewOnly(t *testing.T) {
	old := time.Now().Add(-48 * time.Hour)

	t.Run("inactive project with generated artifacts", func(t *testing.T) {
		root := t.TempDir()
		project := filepath.Join(root, "inactive")
		mustMkdir(t, filepath.Join(project, ".git"))
		mustWriteFile(t, filepath.Join(project, "go.mod"), "module example\n")
		mustWriteFile(t, filepath.Join(project, "main.go"), "package main\n")
		mustWriteFile(t, filepath.Join(project, "package.json"), "{}")
		mustMkdir(t, filepath.Join(project, "node_modules"))
		mustWriteFile(t, filepath.Join(project, "node_modules", "dep.js"), strings.Repeat("x", 1024))
		for _, path := range []string{filepath.Join(project, ".git"), filepath.Join(project, "go.mod"), filepath.Join(project, "main.go"), filepath.Join(project, "package.json"), filepath.Join(project, "node_modules"), filepath.Join(project, "node_modules", "dep.js")} {
			if err := os.Chtimes(path, old, old); err != nil {
				t.Fatal(err)
			}
		}

		opts := analyzeConfig(root)
		opts.InactiveProjects = 24 * time.Hour
		report, err := AnalyzeWithOptions("analyze", opts, nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(report.InactiveProjects) != 1 {
			t.Fatalf("expected one inactive project, got %+v candidates=%+v", report.InactiveProjects, report.Candidates)
		}
		finding := report.InactiveProjects[0]
		if finding.Path != project || !finding.ReviewOnly || finding.GeneratedCount != 1 || len(report.SelectedCandidates) != 1 {
			t.Fatalf("unexpected inactive finding or cleanup selection: %+v, candidates=%+v", finding, report.SelectedCandidates)
		}
	})

	t.Run("active project is not reported", func(t *testing.T) {
		root := t.TempDir()
		project := filepath.Join(root, "active")
		mustMkdir(t, filepath.Join(project, ".git"))
		mustWriteFile(t, filepath.Join(project, "go.mod"), "module example\n")
		mustWriteFile(t, filepath.Join(project, "main.go"), "package main\n")
		mustMkdir(t, filepath.Join(project, "node_modules"))
		mustWriteFile(t, filepath.Join(project, "node_modules", "dep.js"), strings.Repeat("x", 1024))
		for _, path := range []string{filepath.Join(project, ".git"), filepath.Join(project, "go.mod"), filepath.Join(project, "node_modules"), filepath.Join(project, "node_modules", "dep.js")} {
			if err := os.Chtimes(path, old, old); err != nil {
				t.Fatal(err)
			}
		}

		opts := analyzeConfig(root)
		opts.InactiveProjects = 24 * time.Hour
		report, err := AnalyzeWithOptions("analyze", opts, nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(report.InactiveProjects) != 0 {
			t.Fatalf("active project should not be reported: %+v", report.InactiveProjects)
		}
	})

	t.Run("marker without generated artifacts is not reported", func(t *testing.T) {
		root := t.TempDir()
		project := filepath.Join(root, "ambiguous")
		mustMkdir(t, filepath.Join(project, ".git"))
		mustWriteFile(t, filepath.Join(project, "go.mod"), "module example\n")
		for _, path := range []string{filepath.Join(project, ".git"), filepath.Join(project, "go.mod")} {
			if err := os.Chtimes(path, old, old); err != nil {
				t.Fatal(err)
			}
		}

		opts := analyzeConfig(root)
		opts.InactiveProjects = 24 * time.Hour
		report, err := AnalyzeWithOptions("analyze", opts, nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(report.InactiveProjects) != 0 {
			t.Fatalf("project without generated artifacts should not be reported: %+v", report.InactiveProjects)
		}
	})
}

type fixedProcessAdapter struct {
	evidence process.Evidence
	err      error
}

func (adapter fixedProcessAdapter) Inspect(context.Context, string) (process.Evidence, error) {
	return adapter.evidence, adapter.err
}

type cancelProcessAdapter struct{ cancel context.CancelFunc }

func (adapter cancelProcessAdapter) Inspect(context.Context, string) (process.Evidence, error) {
	adapter.cancel()
	return process.Evidence{}, context.Canceled
}

func TestAnalyzeActiveProjectIsNotReportedInactive(t *testing.T) {
	root, project := oldGeneratedProject(t, "active-build")
	opts := analyzeConfig(root)
	opts.InactiveProjects = 24 * time.Hour
	opts.ProcessAdapter = fixedProcessAdapter{evidence: process.Evidence{
		State:   process.StateActive,
		Matches: []process.ProcessContext{{Tool: process.ToolGo, WorkingDirectory: project}},
	}}

	report, err := AnalyzeWithOptions("analyze", opts, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.InactiveProjects) != 0 {
		t.Fatalf("active project was reported inactive: %+v", report.InactiveProjects)
	}
}

func TestAnalyzeUnknownProjectActivityRemainsReviewOnly(t *testing.T) {
	root, project := oldGeneratedProject(t, "unverified-build")
	opts := analyzeConfig(root)
	opts.InactiveProjects = 24 * time.Hour
	opts.ProcessAdapter = fixedProcessAdapter{evidence: process.Evidence{
		State:   process.StateUnknown,
		Matches: []process.ProcessContext{{Tool: process.ToolGo, WorkingDirectory: project}},
	}}

	report, err := AnalyzeWithOptions("analyze", opts, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.InactiveProjects) != 1 {
		t.Fatalf("unverified project activity must remain visible for review: %+v; candidates=%+v entries=%d", report.InactiveProjects, report.Candidates, report.EntriesScanned)
	}
	finding := report.InactiveProjects[0]
	if !finding.ReviewOnly || finding.ActivityState != process.StateUnknown {
		t.Fatalf("unverified project activity was not marked review-only/unknown: %+v", finding)
	}
}

func TestAnalyzeRecentOrUnverifiedActiveEvidenceDoesNotMarkInactive(t *testing.T) {
	for _, test := range []struct {
		name     string
		evidence process.Evidence
		outside  bool
		want     process.State
		count    int
	}{
		{
			name:     "recent activity suppresses inactivity",
			evidence: process.Evidence{State: process.StateRecent},
			count:    0,
		},
		{
			name: "active evidence outside project remains unknown",
			evidence: process.Evidence{
				State:   process.StateActive,
				Matches: []process.ProcessContext{{Tool: process.ToolGo, WorkingDirectory: "/placeholder"}},
			},
			outside: true,
			want:    process.StateUnknown,
			count:   1,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			root, project := oldGeneratedProject(t, "activity-check")
			if test.outside {
				test.evidence.Matches[0].WorkingDirectory = filepath.Dir(project)
			}
			opts := analyzeConfig(root)
			opts.InactiveProjects = 24 * time.Hour
			opts.ProcessAdapter = fixedProcessAdapter{evidence: test.evidence}
			report, err := AnalyzeWithOptions("analyze", opts, nil)
			if err != nil {
				t.Fatal(err)
			}
			if len(report.InactiveProjects) != test.count {
				t.Fatalf("inactive findings = %+v, want %d", report.InactiveProjects, test.count)
			}
			if test.count > 0 && report.InactiveProjects[0].ActivityState != test.want {
				t.Fatalf("activity state = %q, want %q", report.InactiveProjects[0].ActivityState, test.want)
			}
		})
	}
}

func TestAnalyzeProcessEvidenceErrorsFailClosed(t *testing.T) {
	root, _ := oldGeneratedProject(t, "adapter-error")
	opts := analyzeConfig(root)
	opts.InactiveProjects = 24 * time.Hour
	opts.ProcessAdapter = fixedProcessAdapter{err: errors.New("private process context")}
	report, err := AnalyzeWithOptions("analyze", opts, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.InactiveProjects) != 1 || report.InactiveProjects[0].ActivityState != process.StateUnknown || !report.InactiveProjects[0].ReviewOnly {
		t.Fatalf("adapter error did not fail closed: %+v", report.InactiveProjects)
	}
	if strings.Contains(report.InactiveProjects[0].Reason, "private process context") {
		t.Fatalf("adapter error leaked into report: %+v", report.InactiveProjects[0])
	}
}

func TestAnalyzeProcessEvidenceCancellationStopsScan(t *testing.T) {
	root, _ := oldGeneratedProject(t, "cancelled-adapter")
	ctx, cancel := context.WithCancel(context.Background())
	opts := analyzeConfig(root)
	opts.InactiveProjects = 24 * time.Hour
	opts.ProcessAdapter = cancelProcessAdapter{cancel: cancel}
	_, err := AnalyzeWithContext(ctx, "analyze", opts, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("AnalyzeWithContext error = %v, want context cancellation", err)
	}
}

func oldGeneratedProject(t *testing.T, name string) (root, project string) {
	t.Helper()
	root = t.TempDir()
	project = filepath.Join(root, name)
	mustMkdir(t, filepath.Join(project, ".git"))
	mustWriteFile(t, filepath.Join(project, "go.mod"), "module example\n")
	mustWriteFile(t, filepath.Join(project, "main.go"), "package main\n")
	mustWriteFile(t, filepath.Join(project, "package.json"), "{}")
	mustMkdir(t, filepath.Join(project, "node_modules"))
	mustWriteFile(t, filepath.Join(project, "node_modules", "dep.js"), strings.Repeat("x", 1024))
	old := time.Now().Add(-48 * time.Hour)
	for _, path := range []string{filepath.Join(project, ".git"), filepath.Join(project, "go.mod"), filepath.Join(project, "main.go"), filepath.Join(project, "package.json"), filepath.Join(project, "node_modules"), filepath.Join(project, "node_modules", "dep.js")} {
		if err := os.Chtimes(path, old, old); err != nil {
			t.Fatal(err)
		}
	}
	return root, project
}

func TestAnalyzeFindsMacOSCandidates(t *testing.T) {
	root := t.TempDir()
	mustMkdir(t, filepath.Join(root, ".git"))

	// 1. .DS_Store file candidate
	mustWriteFile(t, filepath.Join(root, ".DS_Store"), strings.Repeat("d", 1024))

	// 2. .Spotlight-V100 directory candidate
	spotlightDir := filepath.Join(root, ".Spotlight-V100")
	mustMkdir(t, spotlightDir)
	mustWriteFile(t, filepath.Join(spotlightDir, "store.db"), strings.Repeat("s", 2048))

	// 3. .Trashes directory candidate
	trashesDir := filepath.Join(root, ".Trashes")
	mustMkdir(t, trashesDir)
	mustWriteFile(t, filepath.Join(trashesDir, "trash_file"), strings.Repeat("t", 4096))

	report, err := AnalyzeWithOptions("analyze", analyzeConfig(root), nil)
	if err != nil {
		t.Fatalf("Analyze returned error: %v", err)
	}

	var foundDSStore, foundSpotlight, foundTrashes bool
	for _, c := range report.Candidates {
		switch c.CategoryKey {
		case "ds-store":
			if filepath.Base(c.Path) == ".DS_Store" {
				foundDSStore = true
				if c.Bytes != 1024 {
					t.Errorf("expected .DS_Store size 1024, got %d", c.Bytes)
				}
			}
		case "spotlight-index":
			if filepath.Base(c.Path) == ".Spotlight-V100" {
				foundSpotlight = true
				if c.Bytes != 2048 {
					t.Errorf("expected .Spotlight-V100 size 2048, got %d", c.Bytes)
				}
			}
		case "macos-trash":
			if filepath.Base(c.Path) == ".Trashes" {
				foundTrashes = true
				if c.Bytes != 4096 {
					t.Errorf("expected .Trashes size 4096, got %d", c.Bytes)
				}
			}
		}
	}

	if !foundDSStore {
		t.Error("expected to find .DS_Store file as candidate")
	}
	if !foundSpotlight {
		t.Error("expected to find .Spotlight-V100 directory as candidate")
	}
	if !foundTrashes {
		t.Error("expected to find .Trashes directory as candidate")
	}
}

func TestAnalyzeGenericArtifactNamesRequireProjectEvidence(t *testing.T) {
	for _, tc := range []struct {
		name      string
		project   bool
		wantFound bool
		category  string
		artifact  string
	}{
		{name: "cargo target outside project", artifact: "target"},
		{name: "cargo target in project", project: true, wantFound: true, category: "rust-target", artifact: "target"},
		{name: "generic build outside project", artifact: "build"},
		{name: "generic dist outside project", artifact: "dist"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			artifact := filepath.Join(root, tc.artifact)
			mustMkdir(t, artifact)
			mustWriteFile(t, filepath.Join(artifact, "artifact.bin"), strings.Repeat("x", 128))
			if tc.project {
				mustWriteFile(t, filepath.Join(root, "Cargo.toml"), "[package]\nname = \"fixture\"\nversion = \"0.1.0\"\n")
			}
			report, err := AnalyzeWithOptions("analyze", analyzeConfig(root), nil)
			if err != nil {
				t.Fatal(err)
			}
			found := false
			for _, candidate := range report.Candidates {
				if candidate.Path == artifact && (tc.category == "" || candidate.CategoryKey == tc.category) {
					found = true
				}
			}
			if found != tc.wantFound {
				t.Fatalf("candidate found = %v, want %v", found, tc.wantFound)
			}
		})
	}
}

func TestAnalyzeExcludesTrackedAndIgnoredGenericDirectories(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git unavailable")
	}
	for _, tc := range []struct {
		name     string
		artifact string
		marker   string
		tracked  bool
	}{
		{name: "tracked source in target", artifact: "target", marker: "Cargo.toml", tracked: true},
		{name: "ignored build output", artifact: "build", marker: "package.json"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			runGitFixture(t, root, "init", "-q")
			markerContents := "{}"
			if tc.marker == "Cargo.toml" {
				markerContents = "[package]\nname = \"fixture\"\nversion = \"0.1.0\"\n"
			}
			mustWriteFile(t, filepath.Join(root, tc.marker), markerContents)
			artifact := filepath.Join(root, tc.artifact)
			mustMkdir(t, artifact)
			if tc.tracked {
				mustWriteFile(t, filepath.Join(artifact, "source.rs"), "fn main() {}")
				runGitFixture(t, root, "add", filepath.Join(tc.artifact, "source.rs"))
			} else {
				mustWriteFile(t, filepath.Join(root, ".gitignore"), "build/\n")
				mustWriteFile(t, filepath.Join(artifact, "output.js"), "generated")
			}
			report, err := AnalyzeWithOptions("analyze", analyzeConfig(root), nil)
			if err != nil {
				t.Fatal(err)
			}
			for _, candidate := range report.Candidates {
				if candidate.Path == artifact {
					t.Fatalf("unsafe generic directory became a candidate: %+v", candidate)
				}
			}
		})
	}
}

func runGitFixture(t *testing.T, directory string, args ...string) {
	t.Helper()
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	// #nosec G204 -- test helper invokes the fixed git executable with fixture-only arguments.
	command := exec.Command("git", append([]string{"-C", directory}, args...)...)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, output)
	}
}
