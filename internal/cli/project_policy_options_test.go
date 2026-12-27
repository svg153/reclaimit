package cli

import (
	"strings"
	"testing"
)

func TestParseProjectPolicyFlagIsExplicit(t *testing.T) {
	cfg, err := ParseConfig([]string{"analyze", "--project-policy", "policy.json"})
	if err != nil || cfg.ProjectPolicyFile != "policy.json" {
		t.Fatalf("project policy config = %+v, %v", cfg, err)
	}
	if _, err := ParseConfig([]string{"analyze", "--project-policy"}); err == nil {
		t.Fatal("missing explicit project policy path was accepted")
	}
	cfg, err = ParseConfig([]string{"clean", "--project-policy", "policy.json", "--dry-run"})
	if err != nil || cfg.ProjectPolicyFile != "policy.json" {
		t.Fatalf("clean project policy config = %+v, %v", cfg, err)
	}
	if _, err := ParseConfig([]string{"classify", "--project-policy", "policy.json"}); err == nil {
		t.Fatal("project policy was accepted by an unrelated command")
	}
	if !strings.Contains(UsageText("analyze"), "-project-policy FILE") {
		t.Fatal("project policy flag is missing from CLI help")
	}
}
