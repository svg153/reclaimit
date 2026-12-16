package scanner

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProjectOverridesRemainVisibleButCannotEnterCleanup(t *testing.T) {
	root := t.TempDir()
	project := filepath.Join(root, "project")
	mustMkdir(t, filepath.Join(project, ".git"))
	mustWriteFile(t, filepath.Join(project, "package.json"), "{}")
	target := filepath.Join(project, "node_modules")
	mustMkdir(t, filepath.Join(target, "pkg"))
	mustWriteFile(t, filepath.Join(target, "pkg", "index.js"), strings.Repeat("x", 256))
	policyFile := filepath.Join(root, "policy.json")
	if err := os.WriteFile(policyFile, []byte(`{"version":1,"projects":[{"path":"project","mode":"review"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	report, err := AnalyzeWithOptions("analyze", AnalyzeOptions{Root: root, GroupMode: "depth", GroupDepth: 2, MinCandidateSize: 1, ProjectPolicyFile: policyFile}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Candidates) != 1 || report.Candidates[0].ProjectOverride != OverrideReview || !report.Candidates[0].PolicyReviewOnly {
		t.Fatalf("review override not visible as report-only: %+v", report.Candidates)
	}
	if len(report.SelectedCandidates) != 0 {
		t.Fatalf("review override entered selection: %+v", report.SelectedCandidates)
	}
	if _, err := NewCleanupPlanWithPolicy(root, report.Candidates, report.PolicyVersion, report.PolicyFingerprint); err == nil {
		t.Fatal("review-only candidate admitted to cleanup plan")
	}
	planCandidate := report.Candidates[0]
	planCandidate.ProjectOverride = OverrideNone
	plan, err := NewCleanupPlanWithPolicy(root, []Candidate{planCandidate}, report.PolicyVersion, report.PolicyFingerprint)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := ValidateCleanupPlan(plan, root, report.Candidates); err == nil {
		t.Fatal("review-only candidate admitted by cleanup plan validation")
	}
	applyCandidate := report.Candidates[0]
	applyCandidate.ProjectOverride = OverrideNone // Apply must resolve the explicit policy again.
	result, err := CleanWithOptions([]Candidate{applyCandidate}, CleanOptions{Root: root, ProjectPolicyFile: policyFile})
	if err != nil || result.DeletedCandidates != 0 {
		t.Fatalf("review override clean result = %+v, %v", result, err)
	}
	if _, err := os.Stat(target); err != nil {
		t.Fatalf("review override deleted target: %v", err)
	}
}

func TestProjectPolicyChangeInvalidatesCleanupPlan(t *testing.T) {
	root := t.TempDir()
	first := filepath.Join(root, "first")
	second := filepath.Join(root, "second")
	for _, project := range []string{first, second} {
		mustMkdir(t, filepath.Join(project, ".git"))
		mustWriteFile(t, filepath.Join(project, "package.json"), "{}")
	}
	target := filepath.Join(first, "node_modules")
	mustMkdir(t, filepath.Join(target, "pkg"))
	mustWriteFile(t, filepath.Join(target, "pkg", "index.js"), strings.Repeat("x", 256))
	policyFile := filepath.Join(root, "policy.json")
	write := func(body string) {
		t.Helper()
		if err := os.WriteFile(policyFile, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"version":1,"projects":[]}`)
	firstReport, err := AnalyzeWithOptions("analyze", AnalyzeOptions{Root: root, GroupMode: "repo", GroupDepth: 1, MinCandidateSize: 1, ProjectPolicyFile: policyFile}, nil)
	if err != nil || len(firstReport.SelectedCandidates) != 1 {
		t.Fatalf("initial scan = %+v, %v", firstReport, err)
	}
	plan, err := NewCleanupPlanWithPolicy(root, firstReport.SelectedCandidates, firstReport.PolicyVersion, firstReport.PolicyFingerprint)
	if err != nil {
		t.Fatal(err)
	}
	write(`{"version":1,"projects":[{"path":"second","mode":"keep"}]}`)
	updated, err := AnalyzeWithOptions("analyze", AnalyzeOptions{Root: root, GroupMode: "repo", GroupDepth: 1, MinCandidateSize: 1, ProjectPolicyFile: policyFile}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := ValidateCleanupPlan(plan, root, updated.Candidates); err == nil || !strings.Contains(err.Error(), "policy fingerprint changed") {
		t.Fatalf("changed project policy plan validation error = %v", err)
	}
}

func TestProjectKeepOverrideCannotEnterPlanOrClean(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "project", "node_modules")
	mustMkdir(t, filepath.Join(root, "project", ".git"))
	mustWriteFile(t, filepath.Join(root, "project", "package.json"), "{}")
	mustMkdir(t, target)
	candidate := Candidate{Path: target, Group: filepath.Dir(target), Bytes: 1, ProjectOverride: OverrideKeep}
	if _, err := NewCleanupPlan(root, []Candidate{candidate}); err == nil {
		t.Fatal("keep candidate admitted to cleanup plan")
	}
	result, err := CleanWithOptions([]Candidate{candidate}, CleanOptions{Root: root})
	if err != nil || result.DeletedCandidates != 0 || result.SkippedCandidates != 1 {
		t.Fatalf("keep override clean result = %+v, %v", result, err)
	}
	if _, err := os.Stat(target); err != nil {
		t.Fatalf("keep override deleted target: %v", err)
	}
}
