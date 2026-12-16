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
	"github.com/svg153/reclaimit/internal/artifacts"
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

func TestMCPClassifyIsLocalReviewOnlyAndFailsClosed(t *testing.T) {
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
	if !reflect.DeepEqual(names, []string{"classify", "explain", "inspect", "list", "overview"}) { t.Fatalf("tools=%v", names) }
	result, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name:"classify", Arguments:map[string]any{}})
	if err != nil || result == nil || result.IsError || result.StructuredContent == nil { t.Fatalf("classify result=%v err=%v", result, err) }
	data, err := json.Marshal(result.StructuredContent)
	if err != nil { t.Fatal(err) }
	wire := string(data)
	if strings.Contains(wire, root) || strings.Contains(wire, remote) || strings.Contains(wire, "secret") ||
		!strings.Contains(wire, `"remote_verification_performed":false`) || strings.Contains(wire, "merged-safe") || !strings.Contains(wire, "cached-reachable-review") ||
		!strings.Contains(wire, "orphan-review") { t.Errorf("unsafe classification: %s", wire) }
	if got := fixtureGit(t, project, "rev-parse", "HEAD"); got != head { t.Errorf("HEAD changed: %s", got) }
	if b, err := os.ReadFile(sentinel); err != nil || string(b) != "unchanged" { t.Errorf("fixture changed: %q %v", b, err) }
}

func TestClassifyResponseCapsEntriesAndPaths(t *testing.T) {
	root := t.TempDir()
	for i:=0; i<102; i++ {
		name:=filepath.Join(root, strings.Repeat("x", 70)+string(rune('a'+i%26))+string(rune('A'+i/26)))
		if err:=os.Mkdir(name,0o700); err!=nil { t.Fatal(err) }
	}
	report, err := artifacts.Classify(context.Background(), artifacts.Options{Root:root, MaxEntries:1000})
	if err != nil { t.Fatal(err) }
	output, err := classifyFromReport(report,root)
	if err != nil { t.Fatal(err) }
	if len(output.Entries)>maxClassifyEntries || !output.EntriesTruncated { t.Fatalf("uncapped output: %+v",output) }
	if _, err := classifyFromReport(artifacts.Report{Summaries: []artifacts.VerdictSummary{{Verdict: strings.Repeat("x", maxStructuredBytes), Count: 1}}}, root); err == nil {
		t.Fatal("oversized classification response was returned")
	}
	if got,err:=classifyRelativePath(root,filepath.Join(root,"a")); err!=nil || got!="a" { t.Fatalf("short path=%q err=%v",got,err) }
	if _,err:=classifyRelativePath(root,filepath.Join(t.TempDir(),"outside")); err==nil { t.Fatal("outside path accepted") }
}

func TestClassifyHandlerSafelyRefusesMissingRoot(t *testing.T) {
	root:=t.TempDir()
	cs:=unit4Session(t,root)
	if err:=os.RemoveAll(root); err!=nil { t.Fatal(err) }
	result,err:=cs.CallTool(context.Background(),&mcp.CallToolParams{Name:"classify",Arguments:map[string]any{}})
	if err==nil && (result==nil || !result.IsError) { t.Fatalf("missing-root result=%v err=%v",result,err) }
	if err!=nil && strings.Contains(err.Error(),root) { t.Errorf("error exposed root: %v",err) }
}
