package scanner

import (
	"os"
	"path/filepath"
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
