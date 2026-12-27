package reclaimit

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/svg153/reclaimit/internal/cli"
	"github.com/svg153/reclaimit/internal/history"
	"github.com/svg153/reclaimit/internal/providers"
	"github.com/svg153/reclaimit/internal/scanner"
	"github.com/svg153/reclaimit/internal/tui"
)

func mustMkdirRootTest(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", path, err)
	}
	if filepath.Base(path) == "node_modules" {
		manifest := filepath.Join(filepath.Dir(path), "package.json")
		if _, err := os.Stat(manifest); os.IsNotExist(err) {
			if err := os.WriteFile(manifest, []byte("{}"), 0o644); err != nil {
				t.Fatalf("write project manifest %s: %v", manifest, err)
			}
		}
	}
}

func TestRunHistoryListAndShowPrivacy(t *testing.T) {
	configRoot := t.TempDir()
	if runtime.GOOS == "windows" {
		t.Setenv("AppData", configRoot)
	} else {
		t.Setenv("XDG_CONFIG_HOME", configRoot)
	}
	historyDirectory, err := history.DefaultDirectory()
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(t.TempDir(), "private-project")
	operation, err := history.NewOperation(root, "plan-1", "cli", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	operation.Status = history.StatusInterrupted
	operation.Items = []history.Item{{
		ID:             "item-1",
		Path:           filepath.Join(root, "cache"),
		QuarantinePath: filepath.Join(root, ".reclaimit-quarantine", "candidate"),
		Status:         history.StatusQuarantined,
		Bytes:          42,
		Measured:       true,
		Error:          "private diagnostic",
	}}
	if err := (history.Store{Directory: historyDirectory}).Save(operation); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	if code := Run([]string{"history", "list", "--format", "json"}, &stdout, &stderr); code != 0 {
		t.Fatalf("history list returned %d: %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), operation.ID) || strings.Contains(stdout.String(), root) {
		t.Fatalf("history list is missing its ID or leaked a path: %s", stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := Run([]string{"history", "show", "--id", operation.ID, "--format", "json", "--anonymous"}, &stdout, &stderr); code != 0 {
		t.Fatalf("anonymous history show returned %d: %s", code, stderr.String())
	}
	for _, private := range []string{root, "private diagnostic", ".reclaimit-quarantine"} {
		if strings.Contains(stdout.String(), private) {
			t.Fatalf("anonymous history show leaked %q: %s", private, stdout.String())
		}
	}
	if !strings.Contains(stdout.String(), operation.ID) || !strings.Contains(stdout.String(), history.StatusInterrupted) {
		t.Fatalf("anonymous history show omitted safe operation fields: %s", stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := Run([]string{"history", "show", "--id", operation.ID, "--format", "json"}, &stdout, &stderr); code != 0 {
		t.Fatalf("history show returned %d: %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), operation.Items[0].QuarantinePath) {
		t.Fatalf("local history show omitted the recoverable quarantine: %s", stdout.String())
	}
}

func TestDockerProviderIsExplicitAndRendersReports(t *testing.T) {
	original := runDockerProvider
	calls := 0
	result := providers.Result{SchemaVersion: 1, Provider: "docker", Status: providers.StatusAvailable, Version: "27.0.3", Capabilities: providers.Capabilities{ReadOnlyInventory: true, BuildCache: true}, Resources: []providers.Resource{{Kind: providers.ResourceBuildCache, Keep: true, ReportOnly: true}}}
	runDockerProvider = func(context.Context) providers.Result { calls++; return result }
	t.Cleanup(func() { runDockerProvider = original })
	for _, test := range []struct{ format, want string }{{"plain", "Docker inventory: available"}, {"json", `"status":"available"`}} {
		var stdout, stderr bytes.Buffer
		args := []string{"providers", "docker"}
		if test.format != "plain" {
			args = append(args, "--format", test.format)
		}
		if code := RunContext(context.Background(), args, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), test.want) {
			t.Fatalf("providers docker code=%d out=%q err=%q", code, stdout.String(), stderr.String())
		}
	}
	if calls != 2 {
		t.Fatalf("explicit provider call count=%d, want 2", calls)
	}
	var stdout, stderr bytes.Buffer
	if code := RunContext(context.Background(), []string{"analyze", "--root", t.TempDir(), "--min-candidate-size", "1"}, &stdout, &stderr); code != 0 || calls != 2 {
		t.Fatalf("analyze code=%d calls=%d stderr=%s", code, calls, stderr.String())
	}
}

func TestDockerProviderUnavailableReport(t *testing.T) {
	original := runDockerProvider
	runDockerProvider = func(context.Context) providers.Result {
		return providers.Result{SchemaVersion: 1, Provider: "docker", Status: providers.StatusUnavailable, Message: "Docker CLI or daemon unavailable"}
	}
	t.Cleanup(func() { runDockerProvider = original })
	var stdout, stderr bytes.Buffer
	if code := RunContext(context.Background(), []string{"providers", "docker"}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), "Docker CLI or daemon unavailable") {
		t.Fatalf("unavailable report code=%d out=%q err=%q", code, stdout.String(), stderr.String())
	}
}

func TestDockerProviderWriteFailuresAreReported(t *testing.T) {
	original := runDockerProvider
	runDockerProvider = func(context.Context) providers.Result {
		return providers.Result{SchemaVersion: 1, Provider: "docker", Status: providers.StatusAvailable}
	}
	t.Cleanup(func() { runDockerProvider = original })
	for _, format := range []string{"plain", "json"} {
		args := []string{"providers", "docker"}
		if format == "json" {
			args = append(args, "--format", format)
		}
		var stderr bytes.Buffer
		if code := RunContext(context.Background(), args, failingWriter{}, &stderr); code != 1 || !strings.Contains(stderr.String(), "writing provider report") {
			t.Errorf("format %s write failure code=%d stderr=%q", format, code, stderr.String())
		}
	}
}

func TestRunAnalyzeLoadsExplicitRulePack(t *testing.T) {
	root := t.TempDir()
	repo := filepath.Join(root, "project")
	mustMkdirRootTest(t, filepath.Join(repo, ".git"))
	// #nosec G204 -- Test fixture invokes the fixed git binary in a t.TempDir() repository.
	command := exec.Command("git", "-C", repo, "init")
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, output)
	}
	if err := os.WriteFile(filepath.Join(repo, "go.mod"), []byte("module fixture\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mustMkdirRootTest(t, filepath.Join(repo, "generated-data"))
	if err := os.WriteFile(filepath.Join(repo, "generated-data", "data.bin"), []byte("candidate data"), 0o644); err != nil {
		t.Fatal(err)
	}
	pack := scanner.UserRulePack{Version: scanner.UserRulePackVersion, Rules: []scanner.Rule{{
		ID: "custom-generated", Display: "Generated data", Description: "Locally generated project data.",
		SafetyNote: "Inspect before removal.", RiskLevel: scanner.RiskReview, Cost: "high",
		Regeneration: "Inspect and regenerate manually.", Provenance: "test fixture",
		Match:    scanner.RuleMatch{DirectoryNames: []string{"generated-data"}},
		Evidence: scanner.RuleEvidence{ParentAny: []string{"go.mod"}},
	}}}
	encoded, err := json.Marshal(pack)
	if err != nil {
		t.Fatal(err)
	}
	packPath := filepath.Join(root, "rules.json")
	if err := os.WriteFile(packPath, encoded, 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := Run([]string{"analyze", "--root", root, "--format", "json", "--min-candidate-size", "1", "--rules-file", packPath}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("Run returned %d: %s", code, stderr.String())
	}
	var report struct {
		Candidates []struct {
			CategoryKey string `json:"category_key"`
			RiskLevel   string `json:"risk_level"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("decode report: %v\n%s", err, stdout.String())
	}
	for _, candidate := range report.Candidates {
		if candidate.CategoryKey == "custom-generated" {
			if candidate.RiskLevel != scanner.RiskReview {
				t.Fatalf("custom candidate risk = %q, want review", candidate.RiskLevel)
			}
			return
		}
	}
	t.Fatalf("custom candidate missing from report: %+v", report.Candidates)
}

func TestRunAnalyzeExportsFailClosedTargetPlan(t *testing.T) {
	root := t.TempDir()
	project := filepath.Join(root, "project")
	cache := filepath.Join(project, "__pycache__")
	mustMkdirRootTest(t, cache)
	if err := os.WriteFile(filepath.Join(cache, "module.pyc"), []byte("cached bytecode"), 0o600); err != nil {
		t.Fatal(err)
	}
	planPath := filepath.Join(t.TempDir(), "target-plan.json")
	var stdout, stderr bytes.Buffer
	code := RunContext(context.Background(), []string{
		"analyze", "--root", root, "--min-candidate-size", "1", "--target-free-bytes", "4611686018427387904",
		"--export-plan", planPath, "--format", "json",
	}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("target plan analyze code=%d stderr=%s", code, stderr.String())
	}
	var report struct {
		Candidates []struct {
			ActivityState    string `json:"activity_state"`
			RegenerationCost string `json:"regeneration_cost"`
		} `json:"candidates"`
		TargetPlan struct {
			TargetAvailableBytes  int64 `json:"target_available_bytes"`
			UnmetTargetBytes      int64 `json:"unmet_target_bytes"`
			EstimatedReclaimBytes int64 `json:"estimated_reclaim_bytes"`
		} `json:"target_plan"`
		SelectedCandidates []json.RawMessage `json:"selected_candidates"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("decode target plan report: %v\n%s", err, stdout.String())
	}
	if report.TargetPlan.TargetAvailableBytes != 1<<62 || report.TargetPlan.UnmetTargetBytes == 0 || report.TargetPlan.EstimatedReclaimBytes != 0 || len(report.Candidates) != 1 || report.Candidates[0].ActivityState == "inactive" || report.Candidates[0].RegenerationCost != "low" || len(report.SelectedCandidates) != 0 {
		t.Fatalf("target planning did not fail closed on unknown activity: %+v\n%s", report, stdout.String())
	}
	if _, err := scanner.ReadCleanupPlan(planPath); err != nil {
		t.Fatalf("exported immutable cleanup plan is invalid: %v", err)
	}
}

func TestRunCleanRevalidatesExplicitRulePackCandidates(t *testing.T) {
	root, target, packPath := cleanRulePackFixture(t)
	var stdout, stderr bytes.Buffer
	code := Run([]string{"clean", "--root", root, "--format", "json", "--min-candidate-size", "1", "--rules-file", packPath, "--yes"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("clean returned %d: %s", code, stderr.String())
	}
	if _, err := os.Stat(target); err != nil {
		t.Fatalf("candidate was removed without verified inactive activity: %v; output=%s", err, stdout.String())
	}
	if !strings.Contains(stdout.String(), "process activity could not be verified; candidate kept") {
		t.Fatalf("clean did not report the fail-closed process check: %s", stdout.String())
	}
}

func TestRunCleanRejectsInvalidRulePackBeforeDeletion(t *testing.T) {
	root, target, packPath := cleanRulePackFixture(t)
	if err := os.WriteFile(packPath, []byte(`{"version":99,"rules":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := Run([]string{"clean", "--root", root, "--min-candidate-size", "1", "--rules-file", packPath, "--yes"}, &stdout, &stderr)
	if code == 0 {
		t.Fatalf("clean accepted invalid pack: %s", stdout.String())
	}
	if _, err := os.Stat(target); err != nil {
		t.Fatalf("invalid pack allowed candidate data removal: %v", err)
	}
}

func TestRunRulesListJSONAndPlain(t *testing.T) {
	_, _, packPath := cleanRulePackFixture(t)
	var stdout, stderr bytes.Buffer
	runRulesOK(t, []string{"rules", "list", "--rules-file", packPath, "--format", "json"}, &stdout, &stderr)
	var listing scanner.RuleListReport
	if err := json.Unmarshal(stdout.Bytes(), &listing); err != nil || listing.RuleCatalogVersion != scanner.RuleCatalogVersion {
		t.Fatalf("catalog version or JSON invalid: %+v %v", listing, err)
	}
	found := false
	for _, rule := range listing.Rules {
		found = found || (rule.ID == "custom-generated" && rule.RiskLevel == scanner.RiskReview && len(rule.Evidence.ParentAny) > 0)
	}
	if !found {
		t.Fatal("custom rule list omitted review risk or evidence")
	}
	stdout.Reset()
	runRulesOK(t, []string{"rules", "list", "--rules-file", packPath}, &stdout, &stderr)
	if !strings.Contains(stdout.String(), "custom-generated") || !strings.Contains(stdout.String(), "Rule catalog v2") {
		t.Fatalf("plain rule list omitted catalog or custom rule: %s", stdout.String())
	}
	if Run([]string{"rules", "list", "--rules-file", packPath + ".missing"}, &stdout, &stderr) == 0 || !strings.Contains(stderr.String(), packPath) {
		t.Fatalf("invalid pack error omitted source path: %q", stderr.String())
	}
	stdout.Reset()
	runRulesOK(t, []string{"rules", "list", "--rules-file", packPath, "--anonymous", "--format", "json"}, &stdout, &stderr)
	if strings.Contains(stdout.String(), "custom-generated") {
		t.Fatalf("anonymous list leaked custom rule ID: %s", stdout.String())
	}
}

func TestRunRulesExplainJSONAndPlainOutcomes(t *testing.T) {
	for _, matched := range []bool{true, false} {
		root, target, packPath := cleanRulePackFixture(t)
		if !matched {
			if err := os.Remove(filepath.Join(filepath.Dir(target), "go.mod")); err != nil {
				t.Fatal(err)
			}
		}
		var stdout, stderr bytes.Buffer
		args := []string{"rules", "explain", target, "--root", root, "--rules-file", packPath, "--format", "json"}
		runRulesOK(t, args, &stdout, &stderr)
		var explanation scanner.RuleExplanation
		if err := json.Unmarshal(stdout.Bytes(), &explanation); err != nil {
			t.Fatal(err)
		}
		wantOutcome := map[bool]string{true: "candidate", false: "excluded"}[matched]
		if explanation.RuleCatalogVersion != scanner.RuleCatalogVersion || !explanation.Matched || explanation.EvidenceSatisfied != matched || explanation.Outcome != wantOutcome || explanation.Reason == "" {
			t.Fatalf("unexpected explanation: %+v", explanation)
		}
		if matched {
			stdout.Reset()
			if Run([]string{"rules", "explain", target, "--root", root, "--rules-file", packPath}, &stdout, &stderr) != 0 {
				t.Fatal(stderr.String())
			}
			if !strings.Contains(stdout.String(), "Evidence satisfied: true") || !strings.Contains(stdout.String(), "Evidence requirements: parent any=[go.mod]") || !strings.Contains(stdout.String(), "untracked=true; exclude ignored=true") {
				t.Fatal(stdout.String())
			}
		}
	}
}

func TestRunRulesAnonymousJSONRedactsMetadataAndErrors(t *testing.T) {
	root, target, packPath := cleanRulePackFixture(t)
	var stdout, stderr bytes.Buffer
	listArgs := []string{"rules", "list", "--rules-file", packPath, "--format", "json", "--anonymous"}
	if Run(listArgs, &stdout, &stderr) != 0 {
		t.Fatalf("anonymous list failed: %s", stderr.String())
	}
	for _, secret := range []string{"custom-generated", "Generated data", "generated-data", "Inspect before removal"} {
		if strings.Contains(stdout.String(), secret) {
			t.Fatalf("anonymous list leaked %q: %s", secret, stdout.String())
		}
	}
	var listing scanner.RuleListReport
	if err := json.Unmarshal(stdout.Bytes(), &listing); err != nil {
		t.Fatal(err)
	}
	customRedacted := false
	for _, rule := range listing.Rules {
		if rule.ID == "<redacted>" {
			customRedacted = true
			if rule.RiskLevel != "<redacted>" || rule.Display != "" || rule.Description != "" || rule.SafetyNote != "" || rule.Cost != "" || rule.Regeneration != "" || rule.Provenance != "" || !reflect.DeepEqual(rule.Match, scanner.RuleMatch{}) || !reflect.DeepEqual(rule.Evidence, scanner.RuleEvidence{}) {
				t.Fatalf("custom rule metadata survived redaction: %+v", rule)
			}
		}
	}
	if !customRedacted {
		t.Fatal("custom rule missing from anonymous list")
	}
	stdout.Reset()
	runRulesOK(t, []string{"rules", "list", "--rules-file", packPath, "--anonymous"}, &stdout, &stderr)
	for _, secret := range []string{"custom-generated", "Generated data", "generated-data", "Inspect before removal"} {
		if strings.Contains(stdout.String(), secret) {
			t.Fatalf("anonymous plain list leaked %q: %s", secret, stdout.String())
		}
	}
	stdout.Reset()
	if Run([]string{"rules", "explain", target, "--root", root, "--rules-file", packPath, "--format", "json", "--anonymous"}, &stdout, &stderr) != 0 {
		t.Fatalf("anonymous explain failed: %s", stderr.String())
	}
	for _, secret := range []string{root, target, "custom-generated", "Generated data", "go.mod", "generated-data"} {
		if strings.Contains(stdout.String(), secret) {
			t.Fatalf("anonymous explanation leaked %q: %s", secret, stdout.String())
		}
	}
	if strings.Contains(stdout.String(), "parent_any") {
		t.Fatalf("anonymous explanation lacks redaction or retained evidence: %s", stdout.String())
	}
	var explanation scanner.RuleExplanation
	if err := json.Unmarshal(stdout.Bytes(), &explanation); err != nil || explanation.Path != "<redacted>" || explanation.RuleID != "<redacted>" || explanation.Display != "<redacted>" || explanation.RiskLevel != "<redacted>" || !reflect.DeepEqual(explanation.Evidence, scanner.RuleEvidence{}) {
		t.Fatalf("custom explanation metadata survived redaction: %+v, %v", explanation, err)
	}
	stdout.Reset()
	if Run([]string{"rules", "explain", target, "--root", root, "--rules-file", packPath, "--anonymous"}, &stdout, &stderr) != 0 {
		t.Fatalf("anonymous plain explain failed: %s", stderr.String())
	}
	for _, secret := range []string{root, target, "custom-generated", "Generated data", "go.mod", "generated-data"} {
		if strings.Contains(stdout.String(), secret) {
			t.Fatalf("anonymous plain explanation leaked %q: %s", secret, stdout.String())
		}
	}
	badPack := packPath + ".missing"
	if Run([]string{"rules", "list", "--rules-file", badPack, "--anonymous"}, &stdout, &stderr) == 0 || strings.Contains(stderr.String(), badPack) || !strings.Contains(stderr.String(), "unable to produce anonymous") {
		t.Fatalf("anonymous list error exposed pack path: %q", stderr.String())
	}
	invalidPack := packPath + ".invalid"
	if err := os.WriteFile(invalidPack, []byte("not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if Run([]string{"rules", "list", "--rules-file", invalidPack, "--anonymous"}, &stdout, &stderr) == 0 || strings.Contains(stderr.String(), invalidPack) {
		t.Fatalf("anonymous invalid-pack error exposed path: %q", stderr.String())
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if RunContext(ctx, []string{"rules", "explain", target, "--root", root, "--anonymous"}, &stdout, &stderr) == 0 || strings.Contains(stderr.String(), root) || strings.Contains(stderr.String(), target) || !strings.Contains(stderr.String(), "unable to produce anonymous") {
		t.Fatalf("anonymous explain error exposed path: %q", stderr.String())
	}
	if Run([]string{"rules", "validate", "--rules-file", badPack, "--anonymous"}, &stdout, &stderr) == 0 || strings.Contains(stderr.String(), badPack) {
		t.Fatalf("anonymous validation error exposed pack path: %q", stderr.String())
	}
	if err := os.Mkdir(filepath.Join(root, "outdir"), 0o700); err != nil {
		t.Fatal(err)
	}
	if Run([]string{"rules", "list", "--anonymous", "--out", filepath.Join(root, "outdir")}, &stdout, &stderr) == 0 || strings.Contains(stderr.String(), root) {
		t.Fatalf("anonymous output failure exposed path: %q", stderr.String())
	}
	if Run([]string{"rules", "list", "--anonymous"}, pathErrorWriter{}, &stderr) == 0 || !strings.Contains(stderr.String(), "unable to write anonymous") || strings.Contains(stderr.String(), "private/sentinel") {
		t.Fatalf("anonymous writer error was not generic: %q", stderr.String())
	}
}

func runRulesOK(t *testing.T, args []string, stdout, stderr *bytes.Buffer) {
	t.Helper()
	if code := Run(args, stdout, stderr); code != 0 {
		t.Fatalf("Run(%v) returned %d: %s", args, code, stderr.String())
	}
}

func cleanRulePackFixture(t *testing.T) (root, target, packPath string) {
	t.Helper()
	root = t.TempDir()
	repo := filepath.Join(root, "project")
	mustMkdirRootTest(t, filepath.Join(repo, ".git"))
	// #nosec G204 -- Test fixture initializes a repository under t.TempDir().
	command := exec.Command("git", "-C", repo, "init")
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, output)
	}
	if err := os.WriteFile(filepath.Join(repo, "go.mod"), []byte("module fixture\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	target = filepath.Join(repo, "generated-data")
	mustMkdirRootTest(t, target)
	if err := os.WriteFile(filepath.Join(target, "data.bin"), []byte("candidate data"), 0o644); err != nil {
		t.Fatal(err)
	}
	pack := scanner.UserRulePack{Version: scanner.UserRulePackVersion, Rules: []scanner.Rule{{
		ID: "custom-generated", Display: "Generated data", Description: "Locally generated project data.",
		SafetyNote: "Inspect before removal.", RiskLevel: scanner.RiskReview, Cost: "high",
		Regeneration: "Inspect and regenerate manually.", Provenance: "test fixture",
		Match:    scanner.RuleMatch{DirectoryNames: []string{"generated-data"}},
		Evidence: scanner.RuleEvidence{ParentAny: []string{"go.mod"}},
	}}}
	encoded, err := json.Marshal(pack)
	if err != nil {
		t.Fatal(err)
	}
	packPath = filepath.Join(root, "rules.json")
	if err := os.WriteFile(packPath, encoded, 0o600); err != nil {
		t.Fatal(err)
	}
	return
}

func TestRun_Version(t *testing.T) {
	old := Version
	Version = "1.2.3"
	defer func() { Version = old }()

	var buf bytes.Buffer
	code := Run([]string{"version"}, &buf, &buf)
	if code != 0 {
		t.Errorf("expected exit 0, got %d", code)
	}
	if !strings.Contains(buf.String(), "1.2.3") {
		t.Errorf("expected version output, got %q", buf.String())
	}
}

func TestRun_Help(t *testing.T) {
	var buf bytes.Buffer
	code := Run([]string{"help"}, &buf, &buf)
	if code != 0 {
		t.Errorf("expected exit 0, got %d", code)
	}
	if !strings.Contains(buf.String(), "reclaimit") {
		t.Errorf("expected help output, got %q", buf.String())
	}
}

func TestRun_HelpTopic(t *testing.T) {
	var buf bytes.Buffer
	code := Run([]string{"help", "analyze"}, &buf, &buf)
	if code != 0 {
		t.Errorf("expected exit 0, got %d", code)
	}
	if !strings.Contains(buf.String(), "-format plain|markdown|json|sarif") {
		t.Errorf("analyze help does not list SARIF output: %s", buf.String())
	}
}

func TestRun_RulesValidate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rules.json")
	content := `{"version":1,"rules":[{"id":"team-cache","display":"Team cache","description":"Tool cache","safety_note":"Review before removal","risk_level":"review","cost":"medium","regeneration":"Recreated by the tool","provenance":"local pack","match":{"directory_names":["tool-cache"]},"evidence":{"parent_any":["package.json"]}}]}`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := Run([]string{"rules", "validate", "--rules-file", path}, &stdout, &stderr); code != 0 {
		t.Fatalf("Run() code = %d, stderr = %q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "rule pack valid") || stderr.Len() != 0 {
		t.Fatalf("unexpected output: stdout=%q stderr=%q", stdout.String(), stderr.String())
	}
}

func TestRun_RulesValidateRejectsInvalidPack(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rules.json")
	if err := os.WriteFile(path, []byte(`{"version":99,"rules":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := Run([]string{"rules", "validate", "--rules-file", path}, &stdout, &stderr); code != 1 {
		t.Fatalf("Run() code = %d, want 1", code)
	}
	if !strings.Contains(stderr.String(), "unsupported user rule pack version") {
		t.Fatalf("unexpected error: %q", stderr.String())
	}
}

func TestRun_Doctor(t *testing.T) {
	old := Version
	Version = "1.2.3"
	defer func() { Version = old }()

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	code := Run([]string{"doctor"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("expected exit 0, got %d; stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	for _, want := range []string{
		"reclaimit doctor",
		"version: 1.2.3",
		"working-directory",
		"home-directory",
		"path",
	} {
		if !strings.Contains(stdout.String(), want) {
			t.Fatalf("doctor output missing %q: %q", want, stdout.String())
		}
	}
	if stderr.String() != "" {
		t.Fatalf("doctor wrote stderr: %q", stderr.String())
	}
}

func TestRun_DoctorReportsWriteError(t *testing.T) {
	var stderr bytes.Buffer
	code := Run([]string{"doctor"}, failingWriter{}, &stderr)
	if code != 1 {
		t.Fatalf("expected exit 1, got %d; stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), "writing doctor report") {
		t.Fatalf("expected doctor write error, got %q", stderr.String())
	}
}

func TestRun_InvalidCommand(t *testing.T) {
	var buf bytes.Buffer
	code := Run([]string{"analyze", "--format", "xml"}, &buf, &buf)
	if code != 1 {
		t.Errorf("expected exit 1, got %d", code)
	}
	if !strings.Contains(buf.String(), "unsupported format") {
		t.Errorf("expected format error, got %q", buf.String())
	}
}

func TestRun_QuietMode(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, ".DS_Store"), []byte("x"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	var buf bytes.Buffer
	code := Run([]string{"analyze", "--root", root, "--quiet"}, &buf, &buf)
	if code != 0 {
		t.Fatalf("expected exit 0, got %d", code)
	}
}

func TestToScannerOpts(t *testing.T) {
	opts := toScannerOpts(cli.Options{
		Root:              "/tmp/test",
		GroupMode:         "repo",
		GroupDepth:        2,
		TopFiles:          10,
		TopGroups:         5,
		TopEntries:        20,
		MinCandidateSize:  100,
		RiskProfile:       "conservative",
		IncludeCategories: []string{"node-modules"},
		ExcludeCategories: []string{"python-venv"},
		ExcludeGroups:     []string{"test"},
		ExcludePaths:      []string{"/tmp/ignored"},
	})

	if opts.Root != "/tmp/test" {
		t.Errorf("Root = %q, want %q", opts.Root, "/tmp/test")
	}
	if opts.GroupMode != "repo" {
		t.Errorf("GroupMode = %q, want %q", opts.GroupMode, "repo")
	}
	if opts.GroupDepth != 2 {
		t.Errorf("GroupDepth = %d, want 2", opts.GroupDepth)
	}
	if len(opts.IncludeCategories) != 1 || opts.IncludeCategories[0] != "node-modules" {
		t.Errorf("IncludeCategories = %v, want [node-modules]", opts.IncludeCategories)
	}
	if opts.RiskProfile != "conservative" {
		t.Errorf("RiskProfile = %q, want conservative", opts.RiskProfile)
	}
	if len(opts.ExcludeCategories) != 1 || opts.ExcludeCategories[0] != "python-venv" {
		t.Errorf("ExcludeCategories = %v, want [python-venv]", opts.ExcludeCategories)
	}
	if len(opts.ExcludeGroups) != 1 || opts.ExcludeGroups[0] != "test" {
		t.Errorf("ExcludeGroups = %v, want [test]", opts.ExcludeGroups)
	}
}

func TestWriteSelection(t *testing.T) {
	var buf bytes.Buffer
	selection := tui.Selection{
		ExcludedGroups: []string{"group1"},
		ExcludedPaths:  []string{"/path1"},
	}
	cfg := cli.Options{Root: "/tmp/test"}
	err := writeSelection(&buf, cfg, selection)
	if err != nil {
		t.Fatalf("writeSelection returned error: %v", err)
	}
	if !strings.Contains(buf.String(), "Selection") {
		t.Error("expected 'Selection' in output")
	}
	if !strings.Contains(buf.String(), "group1") {
		t.Error("expected group1 in output")
	}
	if !strings.Contains(buf.String(), "/path1") {
		t.Error("expected /path1 in output")
	}
}

func TestWriteOutput_ToFile(t *testing.T) {
	tmpDir := t.TempDir()
	outFile := filepath.Join(tmpDir, "output.txt")
	var buf bytes.Buffer

	code := writeOutput(&buf, &buf, outFile, "hello world")
	if code != 0 {
		t.Errorf("expected exit 0, got %d", code)
	}
	content, err := os.ReadFile(outFile)
	if err != nil {
		t.Fatalf("failed to read output file: %v", err)
	}
	if string(content) != "hello world" {
		t.Errorf("file content = %q, want %q", string(content), "hello world")
	}
}

func TestWriteOutput_ToStdout(t *testing.T) {
	var buf bytes.Buffer
	code := writeOutput(&buf, &buf, "", "stdout output")
	if code != 0 {
		t.Errorf("expected exit 0, got %d", code)
	}
	if buf.String() != "stdout output" {
		t.Errorf("stdout = %q, want %q", buf.String(), "stdout output")
	}
}

func TestWriteOutput_FileErrorUsesStderrAndFails(t *testing.T) {
	var stdout, stderr bytes.Buffer
	outFile := filepath.Join(t.TempDir(), "missing", "report.txt")
	code := writeOutput(&stdout, &stderr, outFile, "report")
	if code != 1 {
		t.Fatalf("expected exit 1, got %d", code)
	}
	if stdout.Len() != 0 {
		t.Fatalf("expected stdout to remain empty, got %q", stdout.String())
	}
	if !strings.Contains(stderr.String(), "error: writing report:") {
		t.Fatalf("expected write error on stderr, got %q", stderr.String())
	}
}

func TestHumanizeBytes(t *testing.T) {
	tests := []struct {
		input    int64
		expected string
	}{
		{0, "0 B"},
		{512, "512 B"},
		{1024, "1.0 KiB"},
		{1024 * 1024, "1.0 MiB"},
		{1024 * 1024 * 1024, "1.0 GiB"},
		{1024 * 1024 * 1024 * 1024, "1.0 TiB"},
		{1536, "1.5 KiB"},
		{1048576 * 100, "100.0 MiB"},
	}
	for _, tt := range tests {
		result := humanizeBytes(tt.input)
		if result != tt.expected {
			t.Errorf("humanizeBytes(%d) = %q, want %q", tt.input, result, tt.expected)
		}
	}
}

func TestExitf(t *testing.T) {
	var buf bytes.Buffer
	code := exitf(&buf, "error: %s", "test")
	if code != 1 {
		t.Errorf("expected exit 1, got %d", code)
	}
	if !strings.Contains(buf.String(), "error: test") {
		t.Errorf("output = %q, want 'error: test'", buf.String())
	}
}

func TestWriteString(t *testing.T) {
	var buf bytes.Buffer
	err := writeString(&buf, "hello")
	if err != nil {
		t.Fatalf("writeString returned error: %v", err)
	}
	if buf.String() != "hello" {
		t.Errorf("output = %q, want %q", buf.String(), "hello")
	}
}

func TestWritef(t *testing.T) {
	var buf bytes.Buffer
	err := writef(&buf, "%d %s", 42, "test")
	if err != nil {
		t.Fatalf("writef returned error: %v", err)
	}
	if buf.String() != "42 test" {
		t.Errorf("output = %q, want %q", buf.String(), "42 test")
	}
}

func TestRun_AnalyzeInvalidFormat(t *testing.T) {
	var stderr bytes.Buffer
	code := Run([]string{"analyze", "--format", "xml", "--root", t.TempDir()}, &bytes.Buffer{}, &stderr)
	if code != 1 {
		t.Fatalf("expected exit code 1, got %d", code)
	}
	if !strings.Contains(stderr.String(), "unsupported format") {
		t.Fatalf("expected error about unsupported format, got %q", stderr.String())
	}
}

func TestRun_AnalyzeMissingRoot(t *testing.T) {
	// analyze without -root: the flag package doesn't error on missing required flags
	// it just runs with zero value (empty string)
	var stdout, stderr bytes.Buffer
	code := Run([]string{"analyze"}, &stdout, &stderr)
	// Should succeed (exit 0) but produce empty/minimal output
	if code != 0 {
		t.Fatalf("expected exit code 0, got %d: stderr=%q", code, stderr.String())
	}
}

func TestRun_AnalyzeQuietMode(t *testing.T) {
	var stdout, stderr bytes.Buffer
	root := t.TempDir()
	mustMkdirRootTest(t, filepath.Join(root, "node_modules"))
	code := Run([]string{"analyze", "--root", root, "--quiet", "--min-candidate-size", "0"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("expected exit code 0, got %d: stderr=%q", code, stderr.String())
	}
	// Quiet mode suppresses verbose output but still produces the report
	if stderr.String() != "" {
		t.Fatalf("quiet mode should not write to stderr: %q", stderr.String())
	}
}

func TestRun_AnalyzeWithSelection(t *testing.T) {
	root := t.TempDir()
	// Create a node_modules directory to be detected as a candidate
	mustMkdirRootTest(t, filepath.Join(root, "node_modules"))

	var stdout, stderr bytes.Buffer
	code := Run([]string{"analyze", "--root", root, "--min-candidate-size", "0"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("expected exit code 0, got %d: %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "node_modules") {
		t.Fatalf("expected node_modules in output, got: %s", stdout.String())
	}
}

func TestRun_AnalyzeWithIgnoreFile(t *testing.T) {
	root := t.TempDir()
	// Create a .reclaimitignore file
	ignoreFile := filepath.Join(root, ".reclaimitignore")
	if err := os.WriteFile(ignoreFile, []byte("node_modules\n"), 0o644); err != nil {
		t.Fatalf("write ignore file: %v", err)
	}

	var stdout, stderr bytes.Buffer
	code := Run([]string{"analyze", "--root", root, "--ignore-file", ignoreFile, "--min-candidate-size", "0"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("expected exit code 0, got %d: %s", code, stderr.String())
	}
}

func TestRun_AnalyzeWithSelectionFile(t *testing.T) {
	root := t.TempDir()
	mustMkdirRootTest(t, filepath.Join(root, "node_modules"))

	var stdout, stderr bytes.Buffer
	code := Run([]string{"analyze", "--root", root, "--min-candidate-size", "0"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("expected exit code 0, got %d: %s", code, stderr.String())
	}
}

func TestRun_AnalyzeImportsSelectionManifest(t *testing.T) {
	root := t.TempDir()
	mustMkdirRootTest(t, filepath.Join(root, "node_modules"))
	manifest := filepath.Join(root, "selection.json")

	var exportStdout, exportStderr bytes.Buffer
	exportCode := Run([]string{
		"analyze",
		"--root", root,
		"--min-candidate-size", "0",
		"--export-selection", manifest,
	}, &exportStdout, &exportStderr)
	if exportCode != 0 {
		t.Fatalf("export code=%d stderr=%q", exportCode, exportStderr.String())
	}

	var stdout, stderr bytes.Buffer
	code := Run([]string{
		"analyze",
		"--root", root,
		"--min-candidate-size", "0",
		"--import-selection", manifest,
		"--format", "json",
	}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("import code=%d stderr=%q", code, stderr.String())
	}
	if !json.Valid(stdout.Bytes()) {
		t.Fatalf("expected JSON output, got %q", stdout.String())
	}
	if !strings.Contains(stdout.String(), `"selected_candidates"`) {
		t.Fatalf("expected imported selected candidates, got %s", stdout.String())
	}
}

func TestRun_AnalyzeReportsSelectionImportError(t *testing.T) {
	root := t.TempDir()
	var stderr bytes.Buffer
	code := Run([]string{
		"analyze",
		"--root", root,
		"--import-selection", filepath.Join(root, "missing.json"),
	}, io.Discard, &stderr)
	if code != 1 {
		t.Fatalf("expected exit code 1, got %d", code)
	}
	if !strings.Contains(stderr.String(), "read selection manifest") {
		t.Fatalf("expected read selection manifest error, got %q", stderr.String())
	}
}

func TestRun_AnalyzeReportsSelectionExportError(t *testing.T) {
	root := t.TempDir()
	mustMkdirRootTest(t, filepath.Join(root, "node_modules"))

	var stderr bytes.Buffer
	code := Run([]string{
		"analyze",
		"--root", root,
		"--min-candidate-size", "0",
		"--export-selection", filepath.Join(root, "missing", "selection.json"),
	}, io.Discard, &stderr)
	if code != 1 {
		t.Fatalf("expected exit code 1, got %d", code)
	}
	if !strings.Contains(stderr.String(), "write selection manifest") {
		t.Fatalf("expected write selection manifest error, got %q", stderr.String())
	}
}

func TestRun_AnalyzeReportsCleanupPlanExportError(t *testing.T) {
	root := t.TempDir()
	mustMkdirRootTest(t, filepath.Join(root, "node_modules"))

	var stderr bytes.Buffer
	code := Run([]string{
		"analyze",
		"--root", root,
		"--min-candidate-size", "0",
		"--export-plan", filepath.Join(root, "missing", "cleanup-plan.json"),
	}, io.Discard, &stderr)
	if code != 1 {
		t.Fatalf("expected exit code 1, got %d", code)
	}
	if !strings.Contains(stderr.String(), "write cleanup plan") {
		t.Fatalf("expected write cleanup plan error, got %q", stderr.String())
	}
}

func TestRun_AnalyzeReportsSelectionRootMismatch(t *testing.T) {
	root := t.TempDir()
	otherRoot := t.TempDir()
	mustMkdirRootTest(t, filepath.Join(otherRoot, "node_modules"))
	manifest := filepath.Join(root, "selection.json")

	var exportStdout, exportStderr bytes.Buffer
	exportCode := Run([]string{
		"analyze",
		"--root", otherRoot,
		"--min-candidate-size", "0",
		"--export-selection", manifest,
	}, &exportStdout, &exportStderr)
	if exportCode != 0 {
		t.Fatalf("export code=%d stderr=%q", exportCode, exportStderr.String())
	}

	var stderr bytes.Buffer
	code := Run([]string{
		"analyze",
		"--root", root,
		"--import-selection", manifest,
	}, io.Discard, &stderr)
	if code != 1 {
		t.Fatalf("expected exit code 1, got %d", code)
	}
	if !strings.Contains(stderr.String(), "does not match scan root") {
		t.Fatalf("expected root mismatch error, got %q", stderr.String())
	}
}

func TestRun_AnalyzeWithInvalidLogLevel(t *testing.T) {
	var stderr bytes.Buffer
	code := Run([]string{"analyze", "--root", t.TempDir(), "--log-level", "invalid"}, &bytes.Buffer{}, &stderr)
	if code != 1 {
		t.Fatalf("expected exit code 1, got %d", code)
	}
	if !strings.Contains(stderr.String(), "unsupported log level") {
		t.Fatalf("expected error about unsupported log level, got %q", stderr.String())
	}
}

func TestRun_AnalyzeWithJSONOutput(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := Run([]string{"analyze", "--root", t.TempDir(), "--format", "json"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("expected exit code 0, got %d: %s", code, stderr.String())
	}
	if !json.Valid(stdout.Bytes()) {
		t.Fatalf("expected valid JSON, got %q", stdout.String())
	}
}

func TestRun_DiffReports(t *testing.T) {
	dir := t.TempDir()
	before := filepath.Join(dir, "before.json")
	after := filepath.Join(dir, "after.json")
	if err := os.WriteFile(before, []byte(`{"schema_version":1,"selected_bytes":10,"selected_candidates":[{"category_key":"node-modules","path":"/project/node_modules","bytes":10,"modified_at":"2026-01-01T00:00:00Z","is_dir":true}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(after, []byte(`{"schema_version":1,"selected_bytes":20,"selected_candidates":[{"category_key":"node-modules","path":"/project/node_modules","bytes":20,"modified_at":"2026-01-02T00:00:00Z","is_dir":true}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := Run([]string{"diff", before, after}, &stdout, &stderr); code != 0 {
		t.Fatalf("expected exit code 0, got %d: %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "+10") || !strings.Contains(stdout.String(), "1 changed") {
		t.Fatalf("unexpected diff output: %s", stdout.String())
	}
}

func TestRun_AnalyzeAnonymousJSONRedactsPaths(t *testing.T) {
	root := t.TempDir()
	mustMkdirRootTest(t, filepath.Join(root, "node_modules"))

	var stdout, stderr bytes.Buffer
	code := Run([]string{
		"analyze",
		"--root", root,
		"--format", "json",
		"--min-candidate-size", "0",
		"--anonymous",
	}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("expected exit code 0, got %d: %s", code, stderr.String())
	}
	if !json.Valid(stdout.Bytes()) {
		t.Fatalf("expected valid JSON, got %q", stdout.String())
	}
	if strings.Contains(stdout.String(), root) {
		t.Fatalf("anonymous JSON leaked path data: %s", stdout.String())
	}
	var report scanner.Report
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("decode anonymous JSON: %v", err)
	}
	if report.Root != "<redacted>" || report.Candidates[0].Path != "<redacted>" {
		t.Fatalf("anonymous JSON missing redaction marker: %+v", report)
	}
}

func TestRun_CleanAnonymousDryRunRedactsPreview(t *testing.T) {
	root := t.TempDir()
	mustMkdirRootTest(t, filepath.Join(root, "node_modules"))

	var stdout, stderr bytes.Buffer
	code := Run([]string{
		"clean",
		"--root", root,
		"--min-candidate-size", "0",
		"--dry-run",
		"--anonymous",
	}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("expected exit code 0, got %d: %s", code, stderr.String())
	}
	if strings.Contains(stdout.String(), root) {
		t.Fatalf("anonymous cleanup output leaked path data: %s", stdout.String())
	}
	if !strings.Contains(stdout.String(), "Deletion preview redacted") {
		t.Fatalf("anonymous cleanup output missing redacted preview notice: %s", stdout.String())
	}
}

func TestWriteSelectionAnonymousOmitsPaths(t *testing.T) {
	selection := tui.Selection{
		ExcludedGroups: []string{"/home/alice/project"},
		ExcludedPaths:  []string{"/home/alice/project/node_modules"},
	}
	var output bytes.Buffer
	if err := writeSelection(&output, cli.Options{Root: "/home/alice", Anonymous: true}, selection); err != nil {
		t.Fatalf("writeSelection returned error: %v", err)
	}
	if strings.Contains(output.String(), "alice") || strings.Contains(output.String(), "node_modules") {
		t.Fatalf("anonymous selection leaked path data: %s", output.String())
	}
	if !strings.Contains(output.String(), "omitted") {
		t.Fatalf("anonymous selection missing omission notice: %s", output.String())
	}
}

func TestRun_AnalyzeWithMarkdownOutput(t *testing.T) {
	root := t.TempDir()
	mustMkdirRootTest(t, filepath.Join(root, "node_modules"))

	var stdout, stderr bytes.Buffer
	code := Run([]string{"analyze", "--root", root, "--format", "markdown", "--min-candidate-size", "0"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("expected exit code 0, got %d: %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "# Disk usage report") {
		t.Fatalf("expected markdown header in output, got: %s", stdout.String())
	}
}

func TestRun_AnalyzeWithOutputFile(t *testing.T) {
	root := t.TempDir()
	mustMkdirRootTest(t, filepath.Join(root, "node_modules"))

	outputFile := filepath.Join(root, "output.txt")
	var stdout, stderr bytes.Buffer
	code := Run([]string{"analyze", "--root", root, "--format", "plain", "--out", outputFile, "--min-candidate-size", "0"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("expected exit code 0, got %d: %s", code, stderr.String())
	}
	data, err := os.ReadFile(outputFile)
	if err != nil {
		t.Fatalf("failed to read output file: %v", err)
	}
	if !strings.Contains(string(data), "Disk usage report") {
		t.Fatalf("expected output file to contain report, got: %s", string(data))
	}
}

func TestRun_AnalyzeWithMinCandidateSize(t *testing.T) {
	root := t.TempDir()
	mustMkdirRootTest(t, filepath.Join(root, "node_modules"))

	var stdout, stderr bytes.Buffer
	code := Run([]string{"analyze", "--root", root, "--min-candidate-size", "0"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("expected exit code 0, got %d: %s", code, stderr.String())
	}
}

func TestRun_AnalyzeWithExcludePath(t *testing.T) {
	root := t.TempDir()
	mustMkdirRootTest(t, filepath.Join(root, "node_modules"))

	var stdout, stderr bytes.Buffer
	code := Run([]string{"analyze", "--root", root, "--exclude-path", filepath.Join(root, "node_modules"), "--min-candidate-size", "0"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("expected exit code 0, got %d: %s", code, stderr.String())
	}
}

func TestRun_AnalyzeWithIncludeCategory(t *testing.T) {
	root := t.TempDir()
	mustMkdirRootTest(t, filepath.Join(root, "node_modules"))

	var stdout, stderr bytes.Buffer
	code := Run([]string{"analyze", "--root", root, "--include-category", "node-modules", "--min-candidate-size", "0"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("expected exit code 0, got %d: %s", code, stderr.String())
	}
}

func TestRun_CleanHelp(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := Run([]string{"clean", "--help"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("expected exit code 0, got %d: %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "reclaimit clean") {
		t.Fatalf("expected clean help text, got: %s", stdout.String())
	}
}

func TestRun_AnalyzeWithGroupModeDepth(t *testing.T) {
	root := t.TempDir()
	mustMkdirRootTest(t, filepath.Join(root, "node_modules"))

	var stdout, stderr bytes.Buffer
	code := Run([]string{"analyze", "--root", root, "--group-mode", "depth", "--group-depth", "2", "--min-candidate-size", "0"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("expected exit code 0, got %d: %s", code, stderr.String())
	}
}

func TestRun_AnalyzeWithGroupModeRepo(t *testing.T) {
	root := t.TempDir()
	mustMkdirRootTest(t, filepath.Join(root, "node_modules"))

	var stdout, stderr bytes.Buffer
	code := Run([]string{"analyze", "--root", root, "--group-mode", "repo", "--min-candidate-size", "0"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("expected exit code 0, got %d: %s", code, stderr.String())
	}
}

func TestRun_AnalyzeWithTopEntries(t *testing.T) {
	root := t.TempDir()
	mustMkdirRootTest(t, filepath.Join(root, "node_modules"))

	var stdout, stderr bytes.Buffer
	code := Run([]string{"analyze", "--root", root, "--top-entries", "5", "--min-candidate-size", "0"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("expected exit code 0, got %d: %s", code, stderr.String())
	}
}

func TestRun_AnalyzeWithTopFiles(t *testing.T) {
	root := t.TempDir()
	mustMkdirRootTest(t, filepath.Join(root, "node_modules"))

	var stdout, stderr bytes.Buffer
	code := Run([]string{"analyze", "--root", root, "--top-files", "10", "--min-candidate-size", "0"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("expected exit code 0, got %d: %s", code, stderr.String())
	}
}

func TestRun_AnalyzeWithTopGroups(t *testing.T) {
	root := t.TempDir()
	mustMkdirRootTest(t, filepath.Join(root, "node_modules"))

	var stdout, stderr bytes.Buffer
	code := Run([]string{"analyze", "--root", root, "--top-groups", "3", "--min-candidate-size", "0"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("expected exit code 0, got %d: %s", code, stderr.String())
	}
}

func TestRun_AnalyzeWithExcludeGroup(t *testing.T) {
	root := t.TempDir()
	mustMkdirRootTest(t, filepath.Join(root, "node_modules"))

	var stdout, stderr bytes.Buffer
	code := Run([]string{"analyze", "--root", root, "--exclude-group", filepath.Join(root, "node_modules"), "--min-candidate-size", "0"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("expected exit code 0, got %d: %s", code, stderr.String())
	}
}

func TestRun_AnalyzeWithExcludeCategory(t *testing.T) {
	root := t.TempDir()
	mustMkdirRootTest(t, filepath.Join(root, "node_modules"))

	var stdout, stderr bytes.Buffer
	code := Run([]string{"analyze", "--root", root, "--exclude-category", "generic-cache", "--min-candidate-size", "0"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("expected exit code 0, got %d: %s", code, stderr.String())
	}
}

func TestRun_AnalyzeWithMultipleCategories(t *testing.T) {
	root := t.TempDir()
	mustMkdirRootTest(t, filepath.Join(root, "node_modules"))

	var stdout, stderr bytes.Buffer
	code := Run([]string{"analyze", "--root", root, "--include-category", "node-modules", "--include-category", "js-build", "--min-candidate-size", "0"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("expected exit code 0, got %d: %s", code, stderr.String())
	}
}

func TestRun_VersionFlag(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := Run([]string{"--version"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("expected exit code 0, got %d: %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "reclaimit") {
		t.Fatalf("expected version output, got: %s", stdout.String())
	}
}

func TestRun_HelpFlag(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := Run([]string{"--help"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("expected exit code 0, got %d: %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "reclaimit") {
		t.Fatalf("expected help output, got: %s", stdout.String())
	}
}

func TestRun_AnalyzeWithLogLevelWarn(t *testing.T) {
	root := t.TempDir()
	mustMkdirRootTest(t, filepath.Join(root, "node_modules"))

	var stdout, stderr bytes.Buffer
	code := Run([]string{"analyze", "--root", root, "--log-level", "warn", "--min-candidate-size", "0"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("expected exit code 0, got %d: %s", code, stderr.String())
	}
}

func TestRun_AnalyzeWithLogLevelError(t *testing.T) {
	root := t.TempDir()
	mustMkdirRootTest(t, filepath.Join(root, "node_modules"))

	var stdout, stderr bytes.Buffer
	code := Run([]string{"analyze", "--root", root, "--log-level", "error", "--min-candidate-size", "0"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("expected exit code 0, got %d: %s", code, stderr.String())
	}
}

func TestRun_CleanDryRun(t *testing.T) {
	root := t.TempDir()
	mustMkdirRootTest(t, filepath.Join(root, "node_modules"))

	var stdout, stderr bytes.Buffer
	code := Run([]string{"clean", "--root", root, "--dry-run", "--yes", "--min-candidate-size", "0"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("expected exit code 0, got %d: %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "DRY RUN") {
		t.Fatalf("expected DRY RUN output, got: %s", stdout.String())
	}
	if !strings.Contains(stdout.String(), "Disk usage report") {
		t.Fatalf("expected post-clean report, got: %s", stdout.String())
	}
}

type historyIdentifierFailWriter struct{}

func (historyIdentifierFailWriter) Write(value []byte) (int, error) {
	if bytes.Contains(value, []byte("[HISTORY] Operation")) {
		return 0, errors.New("history identifier write failed")
	}
	return len(value), nil
}

func TestRunCleanReportsHistoryIdentifierWriteFailure(t *testing.T) {
	var stderr bytes.Buffer
	code := Run([]string{"clean", "--root", t.TempDir(), "--yes"}, historyIdentifierFailWriter{}, &stderr)
	if code != 1 || !strings.Contains(stderr.String(), "writing cleanup history identifier") {
		t.Fatalf("history writer failure = (%d, %q)", code, stderr.String())
	}
}

func TestRunCleanFailsClosedWhenHistoryDirectoryIsUnavailable(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows uses APPDATA")
	}
	t.Setenv("XDG_CONFIG_HOME", "relative")
	for _, args := range [][]string{
		{"clean", "--root", t.TempDir(), "--yes"},
		{"clean", "--root", t.TempDir(), "--yes", "--anonymous"},
	} {
		var stderr bytes.Buffer
		if code := Run(args, io.Discard, &stderr); code != 1 {
			t.Fatalf("clean with unavailable history directory returned %d: %s", code, stderr.String())
		}
	}
}

func TestRun_CleanWithoutYesOrDryRun(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := Run([]string{"clean", "--root", t.TempDir()}, &stdout, &stderr)
	if code != 1 {
		t.Fatalf("expected exit code 1, got %d", code)
	}
	if !strings.Contains(stderr.String(), "clean requires --yes or --dry-run") {
		t.Fatalf("expected error about --yes/--dry-run, got %q", stderr.String())
	}
}

func TestRun_TUIHelp(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := Run([]string{"tui", "--help"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("expected exit code 0, got %d: %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "reclaimit tui") {
		t.Fatalf("expected tui help, got: %s", stdout.String())
	}
}

func TestRun_AnalyzeWithYesFlag(t *testing.T) {
	// --yes is a clean flag but should not cause issues when analyzing
	root := t.TempDir()
	mustMkdirRootTest(t, filepath.Join(root, "node_modules"))

	var stdout, stderr bytes.Buffer
	code := Run([]string{"analyze", "--root", root, "--yes", "--min-candidate-size", "0"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("expected exit code 0, got %d: %s", code, stderr.String())
	}
}

type failingWriter struct{}

type pathErrorWriter struct{}

func (pathErrorWriter) Write([]byte) (int, error) {
	return 0, errors.New("/private/sentinel/report.json")
}

func (failingWriter) Write([]byte) (int, error) {
	return 0, errors.New("write failed")
}

type failNthWriter struct {
	writes int
	failAt int
}

func (writer *failNthWriter) Write(p []byte) (int, error) {
	if writer.writes == writer.failAt {
		return 0, errors.New("write failed")
	}
	writer.writes++
	return len(p), nil
}

func TestRunReportsWriterAndRootErrors(t *testing.T) {
	for name, args := range map[string][]string{
		"help":    {"help"},
		"version": {"version"},
	} {
		t.Run(name, func(t *testing.T) {
			var stderr bytes.Buffer
			if code := Run(args, failingWriter{}, &stderr); code != 1 {
				t.Fatalf("code = %d, stderr=%q", code, stderr.String())
			}
		})
	}
	var stderr bytes.Buffer
	if code := Run([]string{"analyze", "--root", filepath.Join(t.TempDir(), "missing")}, io.Discard, &stderr); code != 1 {
		t.Fatalf("missing root code = %d", code)
	}
}

func TestRunContextReportsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var stderr bytes.Buffer
	if code := RunContext(ctx, []string{"analyze", "--root", t.TempDir()}, io.Discard, &stderr); code != 1 {
		t.Fatalf("code = %d", code)
	}
	if !strings.Contains(stderr.String(), context.Canceled.Error()) {
		t.Fatalf("stderr = %q", stderr.String())
	}
}

func TestRunTUIWithInjectedSelection(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "node_modules")
	planPath := filepath.Join(root, "cleanup-plan.json")
	mustMkdirRootTest(t, target)
	original := runTUI
	t.Cleanup(func() { runTUI = original })
	runTUI = func(report tui.Report) (tui.Selection, error) {
		if len(report.Candidates) != 1 {
			t.Fatalf("expected one TUI candidate, got %#v", report.Candidates)
		}
		return tui.Selection{ExcludedPaths: []string{target}, Saved: true}, nil
	}
	var stdout, stderr bytes.Buffer
	code := Run([]string{"tui", "--root", root, "--min-candidate-size", "0", "--export-plan", planPath}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("code=%d stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "Reproduce this selection") || !strings.Contains(stdout.String(), target) {
		t.Fatalf("selection output missing: %s", stdout.String())
	}
	if _, err := os.Stat(planPath); err != nil {
		t.Fatalf("TUI cleanup plan was not written: %v", err)
	}
}

func TestWriteSelectionUsesPasteSafeInstalledCommand(t *testing.T) {
	var output bytes.Buffer
	selection := tui.Selection{
		ExcludedGroups: []string{"/tmp/group's $(touch unsafe)"},
		ExcludedPaths:  []string{"/tmp/path with spaces"},
	}
	if err := writeSelection(&output, cli.Options{Root: "/tmp/$HOME"}, selection); err != nil {
		t.Fatal(err)
	}
	got := output.String()
	if !strings.Contains(got, "reclaimit analyze --root '/tmp/$HOME'") {
		t.Fatalf("installed command or root quoting is wrong: %s", got)
	}
	if strings.Contains(got, "./bin/reclaimit") {
		t.Fatalf("development-only binary path leaked into command: %s", got)
	}
	if !strings.Contains(got, "'/tmp/group'\"'\"'s $(touch unsafe)'") {
		t.Fatalf("single quote was not safely encoded: %s", got)
	}
}

func TestShellQuote(t *testing.T) {
	if got := shellQuote(""); got != "''" {
		t.Fatalf("shellQuote(empty) = %q", got)
	}
	if got := shellQuote("a'b"); got != "'a'\"'\"'b'" {
		t.Fatalf("shellQuote(single quote) = %q", got)
	}
}

func TestRunTUIError(t *testing.T) {
	original := runTUI
	t.Cleanup(func() { runTUI = original })
	runTUI = func(tui.Report) (tui.Selection, error) {
		return tui.Selection{}, errors.New("terminal unavailable")
	}
	var stderr bytes.Buffer
	if code := Run([]string{"tui", "--root", t.TempDir()}, io.Discard, &stderr); code != 1 {
		t.Fatalf("code=%d", code)
	}
	if !strings.Contains(stderr.String(), "terminal unavailable") {
		t.Fatalf("unexpected stderr: %q", stderr.String())
	}
}

func TestRunCleanKeepsCandidateWhenProcessActivityIsUnknown(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "node_modules")
	mustMkdirRootTest(t, target)
	if err := os.WriteFile(filepath.Join(target, "dep.js"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := Run([]string{"clean", "--root", root, "--yes", "--min-candidate-size", "1"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("code=%d stderr=%q", code, stderr.String())
	}
	if _, err := os.Stat(target); err != nil {
		t.Fatalf("candidate was removed without verified inactive activity: %v", err)
	}
	if !strings.Contains(stdout.String(), "process activity could not be verified; candidate kept") || !strings.Contains(stdout.String(), "skipped 1") {
		t.Fatalf("unexpected output: %s", stdout.String())
	}
}

func TestWriteSelectionAndOutputPropagateWriterErrors(t *testing.T) {
	if err := writeSelection(failingWriter{}, cli.Options{Root: "/tmp"}, tui.Selection{}); err == nil {
		t.Fatal("writeSelection should fail")
	}
	if code := writeOutput(failingWriter{}, io.Discard, "", "report"); code != 1 {
		t.Fatalf("writeOutput code = %d", code)
	}
}

func TestWriteSelectionPropagatesEveryWriteFailure(t *testing.T) {
	selection := tui.Selection{
		ExcludedGroups: []string{"/tmp/group"},
		ExcludedPaths:  []string{"/tmp/path"},
	}
	for failAt := 0; failAt < 6; failAt++ {
		writer := &failNthWriter{failAt: failAt}
		if err := writeSelection(writer, cli.Options{Root: "/tmp"}, selection); err == nil {
			t.Fatalf("expected failure at write %d", failAt)
		}
	}
}

func TestRunCleanPropagatesPreviewAndSummaryWriteErrors(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "node_modules")
	mustMkdirRootTest(t, target)
	if err := os.WriteFile(filepath.Join(target, "dep.js"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, dryRun := range []bool{true, false} {
		args := []string{"clean", "--root", root, "--min-candidate-size", "1"}
		if dryRun {
			args = append(args, "--dry-run")
		} else {
			args = append(args, "--yes")
		}
		writer := &failNthWriter{failAt: 1}
		if code := Run(args, writer, io.Discard); code != 1 {
			t.Fatalf("dryRun=%v code=%d", dryRun, code)
		}
		if !dryRun {
			// Recreate the candidate removed before the summary write failed.
			mustMkdirRootTest(t, target)
			if err := os.WriteFile(filepath.Join(target, "dep.js"), []byte("x"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestRun_ClassifyOrphanOnly(t *testing.T) {
	root := t.TempDir()
	mustMkdirRootTest(t, filepath.Join(root, "leftover"))
	if err := os.WriteFile(filepath.Join(root, "leftover", "notes.txt"), []byte("notes\n"), 0o644); err != nil {
		t.Fatalf("writing fixture: %v", err)
	}

	var stdout, stderr bytes.Buffer
	code := Run([]string{"classify", "--root", root}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("expected exit 0, got %d (stderr: %s)", code, stderr.String())
	}
	out := stdout.String()
	if !strings.Contains(out, "leftover") || !strings.Contains(out, "orphan-review") {
		t.Errorf("expected orphan-review verdict for leftover dir, got:\n%s", out)
	}
}

func TestRun_ClassifyRejectsMarkdown(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := Run([]string{"classify", "--format", "markdown"}, &stdout, &stderr)
	if code != 1 {
		t.Errorf("expected exit 1, got %d", code)
	}
	if !strings.Contains(stderr.String(), "does not support --format markdown") {
		t.Errorf("unexpected stderr: %s", stderr.String())
	}
}

func TestRun_ClassifyWritesOutputFile(t *testing.T) {
	root := t.TempDir()
	outFile := filepath.Join(t.TempDir(), "report.json")
	var stdout, stderr bytes.Buffer
	code := Run([]string{"classify", "--root", root, "--format", "json", "--out", outFile}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("expected exit 0, got %d (stderr: %s)", code, stderr.String())
	}
	if stdout.Len() != 0 {
		t.Errorf("expected no stdout when --out is set, got %q", stdout.String())
	}
	data, err := os.ReadFile(outFile)
	if err != nil {
		t.Fatalf("reading report file: %v", err)
	}
	var report struct {
		Root string `json:"root"`
	}
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatalf("report file is not valid JSON: %v", err)
	}
}

func TestRunHistoryPlainOutputAndWriterFailures(t *testing.T) {
	configRoot := t.TempDir()
	if runtime.GOOS == "windows" {
		t.Setenv("AppData", configRoot)
	} else {
		t.Setenv("XDG_CONFIG_HOME", configRoot)
	}
	var stdout, stderr bytes.Buffer
	if code := Run([]string{"history", "list"}, &stdout, &stderr); code != 0 ||
		!strings.Contains(stdout.String(), "No cleanup history records") {
		t.Fatalf("empty history list code=%d out=%q err=%q", code, stdout.String(), stderr.String())
	}

	root := filepath.Join(t.TempDir(), "private-project")
	operation, err := history.NewOperation(root, "", "cli", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	operation.Status = history.StatusComplete
	operation.Items = []history.Item{{
		ID:             "item-2",
		Path:           filepath.Join(root, "cache"),
		QuarantinePath: filepath.Join(root, ".quarantine", "cache"),
		Status:         history.StatusDeleted,
		Bytes:          24,
		Measured:       true,
	}}
	directory, err := history.DefaultDirectory()
	if err != nil {
		t.Fatal(err)
	}
	if err := (history.Store{Directory: directory}).Save(operation); err != nil {
		t.Fatal(err)
	}

	stdout.Reset()
	if code := Run([]string{"history", "list"}, &stdout, &stderr); code != 0 ||
		!strings.Contains(stdout.String(), operation.ID) || strings.Contains(stdout.String(), root) {
		t.Fatalf("plain history list code=%d out=%q err=%q", code, stdout.String(), stderr.String())
	}
	stdout.Reset()
	if code := Run([]string{"history", "show", "--id", operation.ID}, &stdout, &stderr); code != 0 ||
		!strings.Contains(stdout.String(), operation.Items[0].QuarantinePath) {
		t.Fatalf("plain history show code=%d out=%q err=%q", code, stdout.String(), stderr.String())
	}
	stdout.Reset()
	if code := Run([]string{"history", "show", "--id", operation.ID, "--anonymous"}, &stdout, &stderr); code != 0 ||
		strings.Contains(stdout.String(), root) || strings.Contains(stdout.String(), "quarantine") {
		t.Fatalf("anonymous plain history show code=%d out=%q err=%q", code, stdout.String(), stderr.String())
	}
	if code := Run([]string{"history", "list"}, failingWriter{}, &stderr); code != 1 {
		t.Fatalf("history list writer failure code=%d", code)
	}
	if code := Run([]string{"history", "list", "--format", "json"}, failingWriter{}, &stderr); code != 1 {
		t.Fatalf("JSON history list writer failure code=%d", code)
	}
	if code := Run([]string{"history", "show", "--id", operation.ID}, failingWriter{}, &stderr); code != 1 {
		t.Fatalf("history show writer failure code=%d", code)
	}
	if code := Run([]string{"history", "show", "--id", operation.ID, "--format", "json"}, failingWriter{}, &stderr); code != 1 {
		t.Fatalf("JSON history show writer failure code=%d", code)
	}
}

func TestRunHistoryUnavailableAndNotFoundErrors(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows accepts relative AppData values")
	}
	t.Setenv("XDG_CONFIG_HOME", "relative")
	var stderr bytes.Buffer
	if code := Run([]string{"history", "list"}, io.Discard, &stderr); code != 1 ||
		!strings.Contains(stderr.String(), "user configuration directory") {
		t.Fatalf("history list unavailable code=%d err=%q", code, stderr.String())
	}
	stderr.Reset()
	if code := Run([]string{"history", "list", "--anonymous"}, io.Discard, &stderr); code != 1 ||
		stderr.String() != "error: cleanup history unavailable\n" {
		t.Fatalf("anonymous history error code=%d err=%q", code, stderr.String())
	}

	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	stderr.Reset()
	if code := Run([]string{"history", "show", "--id", "missing"}, io.Discard, &stderr); code != 1 ||
		!strings.Contains(stderr.String(), "not found") {
		t.Fatalf("missing history record code=%d err=%q", code, stderr.String())
	}
	stderr.Reset()
	if code := Run([]string{"history", "show", "--id", "missing", "--anonymous"}, io.Discard, &stderr); code != 1 ||
		stderr.String() != "error: cleanup history unavailable\n" {
		t.Fatalf("anonymous missing record code=%d err=%q", code, stderr.String())
	}
}

func newHistoryRestoreFixture(t *testing.T) (history.Operation, string) {
	t.Helper()
	configRoot := t.TempDir()
	if runtime.GOOS == "windows" {
		t.Setenv("AppData", configRoot)
	} else {
		t.Setenv("XDG_CONFIG_HOME", configRoot)
	}
	root := filepath.Join(t.TempDir(), "approved-root")
	source := filepath.Join(root, ".quarantine", "candidate")
	if err := os.MkdirAll(source, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "data.txt"), []byte("recoverable data"), 0o600); err != nil {
		t.Fatal(err)
	}
	operation, err := history.NewOperation(root, "", "cli", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	operation.Status = history.StatusInterrupted
	operation.Items = []history.Item{{
		ID:             "item-restore",
		Path:           filepath.Join(root, "cache"),
		QuarantinePath: source,
		Status:         history.StatusQuarantined,
		Bytes:          16,
		Measured:       true,
	}}
	directory, err := history.DefaultDirectory()
	if err != nil {
		t.Fatal(err)
	}
	if err := (history.Store{Directory: directory}).Save(operation); err != nil {
		t.Fatal(err)
	}
	return operation, source
}

func TestRunHistoryRestoreMovesSelectedQuarantine(t *testing.T) {
	operation, source := newHistoryRestoreFixture(t)
	destination := filepath.Join(operation.Root, "restored")
	args := []string{"history", "restore", "--id", operation.ID, "--item-id", "item-restore", "--destination", destination}
	var stderr bytes.Buffer
	if code := Run(args, io.Discard, &stderr); code != 0 {
		t.Fatalf("restore returned %d: %s", code, stderr.String())
	}
	if data, err := os.ReadFile(filepath.Join(destination, "data.txt")); err != nil || string(data) != "recoverable data" {
		t.Fatalf("restored data = %q, err=%v", data, err)
	}
	if _, err := os.Lstat(source); !os.IsNotExist(err) {
		t.Fatalf("quarantine source remains: %v", err)
	}
	if code := Run(args, io.Discard, &stderr); code == 0 {
		t.Fatal("restoring the same item twice unexpectedly succeeded")
	}
}

func TestRunHistoryRestoreRejectsUnsafeDestinations(t *testing.T) {
	for _, kind := range []string{"existing", "outside", "symlink", "relative", "missing-item", "missing-operation", "missing-source", "missing-root"} {
		t.Run(kind, func(t *testing.T) {
			operation, source := newHistoryRestoreFixture(t)
			destination := filepath.Join(operation.Root, "target")
			itemID, operationID := "item-restore", operation.ID
			switch kind {
			case "relative":
				destination = "relative-target"
			case "missing-item":
				itemID = "missing"
			case "missing-operation":
				operationID = "missing"
			case "missing-source":
				operation.Items[0].QuarantinePath = filepath.Join(operation.Root, ".quarantine", "missing")
				directory, _ := history.DefaultDirectory()
				if err := (history.Store{Directory: directory}).Save(operation); err != nil {
					t.Fatal(err)
				}
			case "missing-root":
				operation.Root = filepath.Join(operation.Root, "gone")
				directory, _ := history.DefaultDirectory()
				if err := (history.Store{Directory: directory}).Save(operation); err != nil {
					t.Fatal(err)
				}
			case "existing":
				if err := os.Mkdir(destination, 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(destination, "keep"), []byte("keep"), 0o600); err != nil {
					t.Fatal(err)
				}
			case "outside":
				destination = filepath.Join(t.TempDir(), "outside")
			case "symlink":
				link := filepath.Join(operation.Root, "escape")
				if err := os.Symlink(t.TempDir(), link); err != nil {
					t.Skipf("symlink unavailable: %v", err)
				}
				destination = filepath.Join(link, "target")
			}
			args := []string{"history", "restore", "--id", operationID, "--item-id", itemID, "--destination", destination}
			if code := Run(args, io.Discard, io.Discard); code == 0 {
				t.Fatal("unsafe restore destination unexpectedly succeeded")
			}
			if _, err := os.Stat(filepath.Join(source, "data.txt")); err != nil {
				t.Fatalf("failed restore removed quarantine data: %v", err)
			}
			if kind == "existing" {
				data, err := os.ReadFile(filepath.Join(destination, "keep"))
				if err != nil || string(data) != "keep" {
					t.Fatalf("existing destination changed: data=%q err=%v", data, err)
				}
			}
		})
	}
}

func TestHistoryRestoreAnonymousOutputAndWriterFailure(t *testing.T) {
	operation, _ := newHistoryRestoreFixture(t)
	destination := filepath.Join(operation.Root, "anonymous-copy")
	args := []string{"history", "restore", "--id", operation.ID, "--item-id", "item-restore", "--destination", destination, "--anonymous"}
	var stdout, stderr bytes.Buffer
	if code := Run(args, &stdout, &stderr); code != 0 ||
		strings.Contains(stdout.String(), operation.Root) || strings.Contains(stdout.String(), "item-restore") {
		t.Fatalf("anonymous restore code=%d out=%q err=%q", code, stdout.String(), stderr.String())
	}

	operation, _ = newHistoryRestoreFixture(t)
	destination = filepath.Join(operation.Root, "writer-copy")
	args = []string{"history", "restore", "--id", operation.ID, "--item-id", "item-restore", "--destination", destination}
	if code := Run(args, failingWriter{}, &stderr); code != 1 {
		t.Fatalf("restore writer failure code=%d", code)
	}
}

func TestRunHistoryRestoreAnonymousErrorsHidePaths(t *testing.T) {
	operation, _ := newHistoryRestoreFixture(t)
	outside := filepath.Join(t.TempDir(), "outside")
	args := []string{"history", "restore", "--id", operation.ID, "--item-id", "missing", "--destination", outside, "--anonymous"}
	var stderr bytes.Buffer
	if code := Run(args, io.Discard, &stderr); code != 1 ||
		stderr.String() != "error: cleanup history unavailable\n" ||
		strings.Contains(stderr.String(), operation.Root) {
		t.Fatalf("anonymous restore error code=%d err=%q", code, stderr.String())
	}
}
