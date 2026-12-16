package scanner

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadProjectPolicyValidatesRootScopedOverrides(t *testing.T) {
	root := t.TempDir()
	project := filepath.Join(root, "project")
	mustMkdir(t, filepath.Join(project, ".git"))
	path := filepath.Join(root, "policy.json")
	if err := os.WriteFile(path, []byte(`{"version":1,"projects":[{"path":"project","mode":"keep"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	policy, err := LoadProjectPolicy(path, root)
	if err != nil {
		t.Fatal(err)
	}
	override, ok := policy.OverrideFor(project)
	if !ok || override.Mode != OverrideKeep {
		t.Fatalf("override = %+v, %t", override, ok)
	}
}

func TestLoadProjectPolicyFailsClosedOnMalformedAmbiguousOrUnknownProjects(t *testing.T) {
	root := t.TempDir()
	project := filepath.Join(root, "project")
	mustMkdir(t, filepath.Join(project, ".git"))
	cases := []struct {
		name string
		body string
	}{
		{"unknown version", `{"version":9,"projects":[]}`},
		{"path escape", `{"version":1,"projects":[{"path":"../outside","mode":"keep"}]}`},
		{"absolute path", `{"version":1,"projects":[{"path":"/tmp","mode":"keep"}]}`},
		{"duplicate", `{"version":1,"projects":[{"path":"project","mode":"keep"},{"path":"project","mode":"review"}]}`},
		{"unknown project", `{"version":1,"projects":[{"path":"missing","mode":"keep"}]}`},
		{"bad mode", `{"version":1,"projects":[{"path":"project","mode":"delete"}]}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "policy.json")
			if err := os.WriteFile(path, []byte(tc.body), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := LoadProjectPolicy(path, root); err == nil {
				t.Fatal("invalid project policy was accepted")
			}
		})
	}
}

func TestProjectOverridesCannotRelaxOptInOrHardDeny(t *testing.T) {
	for _, override := range []ProjectOverrideMode{OverrideKeep, OverrideReview} {
		decision := EvaluatePolicy(PolicyInput{Risk: PolicyRiskProtected, Profile: ProfileExpanded, ProjectOverride: override})
		if !decision.HardDenied || !decision.Keep || decision.AutoEligible {
			t.Fatalf("override %s relaxed hard deny: %+v", override, decision)
		}
		decision = EvaluatePolicy(PolicyInput{Risk: PolicyRiskOptIn, Profile: ProfileExpanded, ProjectOverride: override})
		if decision.Included || decision.AutoEligible {
			t.Fatalf("override %s bypassed opt-in selection: %+v", override, decision)
		}
	}
}

func TestLoadProjectPolicyRejectsDecodeTrailingAndRootErrors(t *testing.T) {
	root := t.TempDir()
	for name, content := range map[string]string{
		"invalid JSON":  `{`,
		"unknown field": `{"version":1,"unknown":true,"projects":[]}`,
		"trailing JSON": `{"version":1,"projects":[]} {}`,
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "policy.json")
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := LoadProjectPolicy(path, root); err == nil {
				t.Fatal("invalid policy document was accepted")
			}
		})
	}
	if _, err := LoadProjectPolicy(filepath.Join(root, "missing.json"), root); err == nil || !strings.Contains(err.Error(), "read project policy") {
		t.Fatalf("missing policy read error = %v", err)
	}
	if _, err := LoadProjectPolicy(writeProjectPolicyFixture(t, `{"version":1,"projects":[]}`), filepath.Join(root, "missing-root")); err == nil || !strings.Contains(err.Error(), "resolve scan root") {
		t.Fatalf("missing root resolution error = %v", err)
	}
}

func TestLoadProjectPolicyRejectsUnrecognizedAndEscapingProjects(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "plain"), 0o700); err != nil {
		t.Fatal(err)
	}
	path := writeProjectPolicyFixture(t, `{"version":1,"projects":[{"path":"plain","mode":"keep"}]}`)
	if _, err := LoadProjectPolicy(path, root); err == nil || !strings.Contains(err.Error(), "not a recognized project") {
		t.Fatalf("unrecognized project error = %v", err)
	}
	outside := t.TempDir()
	if err := os.Mkdir(filepath.Join(outside, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "linked-project")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("symlink creation unavailable: %v", err)
	}
	path = writeProjectPolicyFixture(t, `{"version":1,"projects":[{"path":"linked-project","mode":"review"}]}`)
	if _, err := LoadProjectPolicy(path, root); err == nil || !strings.Contains(err.Error(), "outside the root") {
		t.Fatalf("out-of-root project symlink error = %v", err)
	}
	if _, ok := (ProjectPolicy{}).OverrideFor(filepath.Join(root, "missing")); ok {
		t.Fatal("unresolvable project path matched an override")
	}
}

func writeProjectPolicyFixture(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "policy.json")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}
