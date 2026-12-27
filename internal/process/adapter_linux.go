//go:build linux

package process

import (
	"context"
	"os"
	"path/filepath"
	"strings"
)

type procFS interface {
	ReadDir(string) ([]os.DirEntry, error)
	ReadFile(string) ([]byte, error)
	Readlink(string) (string, error)
	EvalSymlinks(string) (string, error)
}

type osProcFS struct{}

func (osProcFS) ReadDir(path string) ([]os.DirEntry, error) { return os.ReadDir(path) }
func (osProcFS) ReadFile(path string) ([]byte, error)       { return os.ReadFile(path) }
func (osProcFS) Readlink(path string) (string, error)       { return os.Readlink(path) }
func (osProcFS) EvalSymlinks(path string) (string, error)   { return filepath.EvalSymlinks(path) }

type linuxAdapter struct {
	procRoot string
	fs       procFS
}

// NewAdapter returns the Linux /proc implementation. It reads only comm and
// cwd entries; command-line arguments and environments are never accessed.
func NewAdapter() Adapter {
	return newLinuxAdapter("/proc", osProcFS{})
}

func newLinuxAdapter(procRoot string, fs procFS) *linuxAdapter {
	return &linuxAdapter{procRoot: procRoot, fs: fs}
}

func (adapter *linuxAdapter) Inspect(ctx context.Context, projectRoot string) (Evidence, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return Evidence{State: StateUnknown}, err
	}
	project, err := adapter.fs.EvalSymlinks(projectRoot)
	if err != nil {
		return Evidence{State: StateInaccessible}, nil
	}
	project, err = filepath.Abs(project)
	if err != nil {
		return Evidence{State: StateInaccessible}, nil
	}
	entries, err := adapter.fs.ReadDir(adapter.procRoot)
	if err != nil {
		return Evidence{State: StateInaccessible}, nil
	}

	matches := make([]ProcessContext, 0)
	inaccessible := false
	ambiguous := false
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return Evidence{State: StateUnknown}, err
		}
		if !entry.IsDir() || !isNumericName(entry.Name()) {
			continue
		}
		processRoot := filepath.Join(adapter.procRoot, entry.Name())
		name, err := adapter.fs.ReadFile(filepath.Join(processRoot, "comm"))
		if err != nil {
			inaccessible = true
			continue
		}
		tool, ok := recognizedTool(strings.TrimSpace(string(name)))
		if !ok {
			continue
		}
		workingDirectory, err := adapter.fs.Readlink(filepath.Join(processRoot, "cwd"))
		if err != nil {
			inaccessible = true
			continue
		}
		if !filepath.IsAbs(workingDirectory) {
			ambiguous = true
			continue
		}
		workingDirectory, err = adapter.fs.EvalSymlinks(workingDirectory)
		if err != nil {
			ambiguous = true
			continue
		}
		workingDirectory, err = filepath.Abs(workingDirectory)
		if err != nil {
			ambiguous = true
			continue
		}
		if pathWithinProject(workingDirectory, project) {
			matches = append(matches, ProcessContext{Tool: tool, WorkingDirectory: filepath.Clean(workingDirectory)})
		}
	}
	if ambiguous {
		return Evidence{State: StateAmbiguous}, nil
	}
	if inaccessible {
		return Evidence{State: StateInaccessible}, nil
	}
	if len(matches) > 0 {
		return Evidence{State: StateActive, Matches: matches}, nil
	}
	return Evidence{State: StateUnknown}, nil
}

func isNumericName(name string) bool {
	if name == "" {
		return false
	}
	for _, char := range name {
		if char < '0' || char > '9' {
			return false
		}
	}
	return true
}

func recognizedTool(name string) (Tool, bool) {
	switch name {
	case "go", "compile", "link":
		return ToolGo, true
	case "cargo", "rustc":
		return ToolCargo, true
	case "npm", "npx", "pnpm", "yarn":
		return ToolNPM, true
	case "node":
		return ToolNode, true
	case "python", "python3", "pip", "pip3", "uv":
		return ToolPython, true
	case "mvn", "maven":
		return ToolMaven, true
	case "gradle", "java":
		return ToolGradle, true
	case "dotnet", "msbuild":
		return ToolDotNet, true
	case "claude":
		return ToolClaude, true
	case "codex":
		return ToolCodex, true
	default:
		return "", false
	}
}

func pathWithinProject(path, project string) bool {
	relative, err := filepath.Rel(project, path)
	return err == nil && relative != ".." && !filepath.IsAbs(relative) && !strings.HasPrefix(relative, ".."+string(os.PathSeparator))
}
