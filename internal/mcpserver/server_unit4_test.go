package mcpserver

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// #nosec G204 -- fixed test-only git commands with generated temporary paths.
func fixtureGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(context.Background(), "git", args...)
	cmd.Dir = dir
	data, err := cmd.CombinedOutput()
	if err != nil { t.Fatalf("git %v: %v: %s", args, err, data) }
	return strings.TrimSpace(string(data))
}

func unit4Session(t *testing.T, root string) *mcp.ClientSession {
	t.Helper()
	server, err := NewServer(root)
	if err != nil { t.Fatal(err) }
	st, ct := mcp.NewInMemoryTransports()
	ss, err := server.Connect(context.Background(), st, nil)
	if err != nil { t.Fatal(err) }
	t.Cleanup(func() { if err := ss.Close(); err != nil { t.Errorf("close server: %v", err) } })
	client := mcp.NewClient(&mcp.Implementation{Name: "unit4-test", Version: "test"}, nil)
	cs, err := client.Connect(context.Background(), ct, nil)
	if err != nil { t.Fatal(err) }
	t.Cleanup(func() { if err := cs.Close(); err != nil { t.Errorf("close client: %v", err) } })
	return cs
}

func TestMCPClassifyPlanPreviewContracts(t *testing.T) {
	root := t.TempDir()
	project, remote := filepath.Join(root, "project"), filepath.Join(t.TempDir(), "origin.git")
	for _, dir := range []string{project, remote, filepath.Join(root, "ordinary")} {
		if err := os.MkdirAll(dir, 0o700); err != nil { t.Fatal(err) }
	}
	fixtureGit(t, remote, "init", "--bare", "--quiet")
	fixtureGit(t, project, "init", "--quiet")
	fixtureGit(t, project, "config", "user.email", "fixture@example.invalid")
	fixtureGit(t, project, "config", "user.name", "Fixture")
	sentinel := filepath.Join(project, "sentinel.txt")
	if err := os.WriteFile(sentinel, []byte("unchanged"), 0o600); err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(root, "ordinary", "credentials.json"), []byte("secret"), 0o600); err != nil { t.Fatal(err) }
	fixtureGit(t, project, "add", "sentinel.txt")
	fixtureGit(t, project, "commit", "--quiet", "-m", "fixture")
	fixtureGit(t, project, "branch", "-M", "main")
	fixtureGit(t, project, "remote", "add", "origin", remote)
	fixtureGit(t, project, "push", "--quiet", "-u", "origin", "main")
	head := fixtureGit(t, project, "rev-parse", "HEAD")
	cs := unit4Session(t, root)
	list, err := cs.ListTools(context.Background(), &mcp.ListToolsParams{})
	if err != nil { t.Fatal(err) }
	names := make([]string, 0, len(list.Tools))
	for _, tool := range list.Tools { names = append(names, tool.Name) }
	sort.Strings(names)
	if !reflect.DeepEqual(names, []string{"classify", "explain", "inspect", "list", "overview", "plan-preview"}) {
		t.Fatalf("tools=%v", names)
	}
	for name, args := range map[string]map[string]any{
		"classify": {}, "plan-preview": {"target_available_bytes": int64(1 << 30)},
	} {
		result, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil || result == nil || result.IsError || result.StructuredContent == nil {
			t.Fatalf("%s result=%v err=%v, want structured success", name, result, err)
		}
		data, err := json.Marshal(result.StructuredContent)
		if err != nil { t.Fatal(err) }
		if len(data) > maxResponseBytes || strings.Contains(string(data), root) ||
			strings.Contains(string(data), remote) || strings.Contains(string(data), "secret") {
			t.Errorf("%s leaked or exceeded response contract: %d bytes %s", name, len(data), data)
		}
		if name == "classify" && (!strings.Contains(string(data), "cached-reachable-review") ||
			!strings.Contains(string(data), "orphan-review") || strings.Contains(string(data), "merged-safe")) {
			t.Errorf("classify did not remain local and fail closed: %s", data)
		}
	}
	if got := fixtureGit(t, project, "rev-parse", "HEAD"); got != head { t.Errorf("HEAD changed: %s", got) }
	if b, err := os.ReadFile(sentinel); err != nil || string(b) != "unchanged" { t.Errorf("fixture changed: %q %v", b, err) }

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	result, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "classify", Arguments: map[string]any{}})
	if err == nil && (result == nil || !result.IsError) { t.Fatalf("canceled classify result=%v err=%v", result, err) }
	result, err = cs.CallTool(context.Background(), &mcp.CallToolParams{
		Name: "plan-preview", Arguments: map[string]any{"target_available_bytes": int64(-1)},
	})
	if err == nil && (result == nil || !result.IsError) { t.Fatalf("negative target result=%v err=%v", result, err) }
}

func TestPlanPreviewHandlesShortRelativePaths(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "a"), 0o700); err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(root, "a", "go.mod"), []byte("module a\n"), 0o600); err != nil { t.Fatal(err) }
	cs := unit4Session(t, root)
	result, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
		Name: "plan-preview", Arguments: map[string]any{"target_available_bytes": int64(1 << 30)},
	})
	if err != nil || result == nil || result.IsError { t.Fatalf("short-path preview result=%v err=%v", result, err) }
}

func TestPlanRelativePathAcceptsSingleCharacterChild(t *testing.T) {
	root := t.TempDir()
	got, err := planRelativePath(root, filepath.Join(root, "a"))
	if err != nil || got != "a" {
		t.Fatalf("planRelativePath returned %q, %v; want relative path a", got, err)
	}
}
