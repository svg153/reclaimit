package scanner

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func hasCategoryEvidence(ctx context.Context, path, category, root string) bool {
	if category == "python-venv" {
		if info, err := os.Stat(filepath.Join(path, "pyvenv.cfg")); err == nil && info.Mode().IsRegular() {
			return true
		}
	}
	markers := evidenceMarkers(category)
	if len(markers) == 0 {
		return true
	}
	root = filepath.Clean(root)
	for directory := filepath.Dir(path); ; directory = filepath.Dir(directory) {
		for _, marker := range markers {
			info, err := os.Stat(filepath.Join(directory, marker))
			if err == nil && info.Mode().IsRegular() {
				return hasUntrackedEvidence(ctx, path, directory, root)
			}
		}
		if directory == root || filepath.Dir(directory) == directory {
			return false
		}
	}
}

func evidenceMarkers(category string) []string {
	switch category {
	case "node-modules":
		return []string{"package.json", "package-lock.json", "npm-shrinkwrap.json", "yarn.lock", "pnpm-lock.yaml", "bun.lock", "bun.lockb"}
	case "python-venv":
		return []string{"pyproject.toml", "requirements.txt", "Pipfile", "environment.yml"}
	case "rust-target":
		return []string{"Cargo.toml"}
	case "js-build":
		return []string{"package.json", "go.mod", "pyproject.toml", "pom.xml", "build.gradle", "build.gradle.kts", "Makefile", "CMakeLists.txt"}
	default:
		return nil
	}
}

// hasUntrackedEvidence excludes paths already tracked or ignored by a Git repository.
// A detected repository that Git cannot inspect is treated as unknown and kept.
func hasUntrackedEvidence(ctx context.Context, path, projectDir, scanRoot string) bool {
	for directory := projectDir; ; directory = filepath.Dir(directory) {
		gitMetadata := filepath.Join(directory, ".git")
		if _, err := os.Lstat(gitMetadata); err == nil {
			// #nosec G204 -- the executable is the fixed git binary and arguments are fixed.
			command := exec.CommandContext(ctx, "git", "-C", directory, "rev-parse", "--show-toplevel")
			output, err := command.Output()
			if err != nil {
				return false
			}
			gitRoot := strings.TrimSpace(string(output))
			relative, err := filepath.Rel(gitRoot, path)
			if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
				return false
			}
			// #nosec G204 -- fixed git subcommand; -- separates the filesystem path from options.
			tracked := exec.CommandContext(ctx, "git", "-C", gitRoot, "ls-files", "-z", "--", relative)
			trackedOutput, err := tracked.Output()
			if err != nil || len(trackedOutput) > 0 {
				return false
			}
			// #nosec G204 -- fixed git subcommand; -- separates the filesystem path from options.
			ignored := exec.CommandContext(ctx, "git", "-C", gitRoot, "check-ignore", "-q", "--", relative)
			if err := ignored.Run(); err == nil {
				return false
			} else if exitError, ok := err.(*exec.ExitError); !ok || exitError.ExitCode() != 1 {
				return false
			}
			return true
		}
		if directory == scanRoot || filepath.Dir(directory) == directory {
			return true
		}
	}
}
