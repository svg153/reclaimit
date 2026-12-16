//go:build linux

package process

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestLinuxAdapterRecognizesProjectProcesses(t *testing.T) {
	root, project, adapter := processFixture(t)
	addProcess(t, root, "41", "go", project)
	evidence, err := adapter.Inspect(context.Background(), project)
	if err != nil || evidence.State != StateActive || len(evidence.Matches) != 1 {
		t.Fatalf("active fixture = %+v, %v", evidence, err)
	}
	match := evidence.Matches[0]
	if match.Tool != ToolGo || match.WorkingDirectory != project {
		t.Fatalf("process context = %+v", match)
	}
	outside := t.TempDir()
	addProcess(t, root, "42", "go", outside)
	evidence, err = adapter.Inspect(context.Background(), project)
	if err != nil || evidence.State != StateActive || len(evidence.Matches) != 1 {
		t.Fatalf("outside cwd must not associate: %+v, %v", evidence, err)
	}
}

func TestLinuxAdapterUnknownAndUncertainStates(t *testing.T) {
	cases := []struct {
		name, comm, cwd string
		missingComm     bool
		want            State
	}{
		{"unrecognized", "bash", ".", false, StateUnknown},
		{"inaccessible comm", "", "", true, StateInaccessible},
		{"inaccessible cwd", "cargo", "", false, StateInaccessible},
		{"relative cwd", "cargo", "relative", false, StateAmbiguous},
		{"unresolved cwd", "cargo", "missing/target", false, StateAmbiguous},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			root, project, adapter := processFixture(t)
			if test.missingComm {
				if err := os.Mkdir(filepath.Join(root, "51"), 0o700); err != nil {
					t.Fatal(err)
				}
			} else {
				cwd := test.cwd
				if test.name == "unresolved cwd" {
					cwd = filepath.Join(project, cwd)
				}
				addProcess(t, root, "51", test.comm, cwd)
				if test.name == "unrecognized" {
					if err := os.WriteFile(filepath.Join(root, "99"), []byte("not a process directory"), 0o600); err != nil {
						t.Fatal(err)
					}
				}
			}
			evidence, err := adapter.Inspect(context.Background(), project)
			if err != nil || evidence.State != test.want {
				t.Fatalf("evidence = %+v, %v; want %q", evidence, err, test.want)
			}
		})
	}
	_, project, _ := processFixture(t)
	adapter := newLinuxAdapter(filepath.Join(t.TempDir(), "missing-proc-root"), osProcFS{})
	if evidence, err := adapter.Inspect(context.Background(), project); err != nil || evidence.State != StateInaccessible {
		t.Fatalf("unreadable proc root = %+v, %v", evidence, err)
	}
	if evidence, err := adapter.Inspect(context.Background(), filepath.Join(project, "missing")); err != nil || evidence.State != StateInaccessible {
		t.Fatalf("unresolvable project root = %+v, %v", evidence, err)
	}
}

func TestLinuxAdapterCancellationAndToolMap(t *testing.T) {
	root, project, adapter := processFixture(t)
	addProcess(t, root, "61", "go", project)
	ctx, cancel := context.WithCancel(context.Background())
	adapter.fs = cancelAfterReadDir{procFS: adapter.fs, cancel: cancel}
	if evidence, err := adapter.Inspect(ctx, project); !errors.Is(err, context.Canceled) || evidence.State != StateUnknown {
		t.Fatalf("cancelled inspection = %+v, %v", evidence, err)
	}
	if _, ok := NewAdapter().(*linuxAdapter); !ok {
		t.Fatal("Linux constructor did not return Linux adapter")
	}
	for name, want := range map[string]Tool{
		"go": ToolGo, "cargo": ToolCargo, "npm": ToolNPM, "node": ToolNode,
		"python": ToolPython, "mvn": ToolMaven, "gradle": ToolGradle,
		"dotnet": ToolDotNet, "claude": ToolClaude, "codex": ToolCodex,
	} {
		got, ok := recognizedTool(name)
		if !ok || got != want {
			t.Errorf("recognizedTool(%q) = %q, %t; want %q", name, got, ok, want)
		}
	}
	if _, ok := recognizedTool("bash"); ok || isNumericName("") || isNumericName("12x") || !isNumericName("123") {
		t.Fatal("unrecognized tool or process directory was accepted")
	}
}

func processFixture(t *testing.T) (string, string, *linuxAdapter) {
	t.Helper()
	root, project := t.TempDir(), filepath.Join(t.TempDir(), "project")
	if err := os.Mkdir(project, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "go.mod"), []byte("module fixture\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return root, project, newLinuxAdapter(root, osProcFS{})
}

func addProcess(t *testing.T, root, pid, comm, cwd string) {
	t.Helper()
	processRoot := filepath.Join(root, pid)
	if err := os.Mkdir(processRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(processRoot, "comm"), []byte(comm+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if cwd != "" {
		if err := os.Symlink(cwd, filepath.Join(processRoot, "cwd")); err != nil {
			t.Skipf("symlink creation unavailable: %v", err)
		}
	}
}

type cancelAfterReadDir struct {
	procFS
	cancel context.CancelFunc
}

func (fs cancelAfterReadDir) ReadDir(path string) ([]os.DirEntry, error) {
	entries, err := fs.procFS.ReadDir(path)
	fs.cancel()
	return entries, err
}
