package scanner

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSelectionManifestRoundTripAndValidation(t *testing.T) {
	root := t.TempDir()
	modified := time.Date(2026, 8, 20, 12, 0, 0, 123, time.UTC)
	candidates := []Candidate{{Path: filepath.Join(root, "node_modules"), Group: root, CategoryKey: "node-modules", Bytes: 42, ModifiedAt: modified, IsDir: true}}
	path := filepath.Join(root, "selection.json")
	if err := WriteSelectionManifest(path, root, candidates, SelectionExclusions{Groups: []string{filepath.Join(root, "vendor")}}); err != nil {
		t.Fatal(err)
	}
	manifest, err := ReadSelectionManifest(path)
	if err != nil {
		t.Fatal(err)
	}
	selected, mismatches, err := ValidateSelectionManifest(manifest, root, candidates)
	if err != nil || len(mismatches) != 0 || len(selected) != 1 {
		t.Fatalf("validation failed: selected=%+v mismatches=%+v err=%v", selected, mismatches, err)
	}
}

func TestCleanupPlanRoundTripAndValidation(t *testing.T) {
	root := t.TempDir()
	modified := time.Date(2026, 8, 20, 12, 0, 0, 123, time.UTC)
	candidate := Candidate{Path: filepath.Join(root, "node_modules"), Group: root, CategoryKey: "node-modules", Bytes: 42, ModifiedAt: modified, IsDir: true}
	path := filepath.Join(root, "cleanup-plan.json")
	if err := WriteCleanupPlan(path, root, []Candidate{candidate}); err != nil {
		t.Fatal(err)
	}
	plan, err := ReadCleanupPlan(path)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Action != "delete" || plan.SchemaVersion != CleanupPlanSchemaVersion || plan.RuleCatalogVersion != RuleCatalogVersion || len(plan.Candidates) != 1 {
		t.Fatalf("unexpected cleanup plan: %+v", plan)
	}
	if plan.PolicyVersion != PolicyVersion || plan.PolicyFingerprint == "" {
		t.Fatalf("cleanup plan omitted policy identity: %+v", plan)
	}
	selected, mismatches, err := ValidateCleanupPlan(plan, root, []Candidate{candidate})
	if err != nil || len(mismatches) != 0 || len(selected) != 1 {
		t.Fatalf("cleanup plan validation failed: selected=%+v mismatches=%+v err=%v", selected, mismatches, err)
	}
}

func TestCleanupPlanRejectsStalePolicyFingerprint(t *testing.T) {
	root := t.TempDir()
	candidate := Candidate{Path: filepath.Join(root, "node_modules"), Group: root, CategoryKey: "node-modules", Bytes: 5, policy: "candidate-fingerprint", policyVersion: PolicyVersion, policySnapshot: PolicyFingerprint(ProfileBalanced)}
	plan, err := NewCleanupPlan(root, []Candidate{candidate})
	if err != nil {
		t.Fatal(err)
	}
	plan.PolicyFingerprint = "stale-policy"
	if _, _, err := ValidateCleanupPlan(plan, root, []Candidate{candidate}); err == nil || !strings.Contains(err.Error(), "policy") {
		t.Fatalf("stale policy was accepted, err=%v", err)
	}
}

func TestCleanupPlanWithPolicyAndCandidateSnapshot(t *testing.T) {
	root := t.TempDir()
	profile := ProfileConservative
	fingerprint := PolicyFingerprint(profile)
	candidate := Candidate{Path: filepath.Join(root, "node_modules"), Group: root, CategoryKey: "node-modules", Bytes: 5, policy: "candidate-fp", policyVersion: PolicyVersion, policySnapshot: fingerprint}
	path := filepath.Join(root, "conservative-plan.json")
	if err := WriteCleanupPlanWithPolicy(path, root, []Candidate{candidate}, PolicyVersion, fingerprint); err != nil {
		t.Fatal(err)
	}
	plan, err := ReadCleanupPlan(path)
	if err != nil || plan.PolicyFingerprint != fingerprint || plan.PolicyVersion != PolicyVersion {
		t.Fatalf("policy plan read = %+v, %v", plan, err)
	}
	if _, _, err := ValidateCleanupPlan(plan, root, []Candidate{candidate}); err != nil {
		t.Fatalf("valid plan rejected: %v", err)
	}
	if _, err := NewCleanupPlanWithPolicy(root, []Candidate{candidate}, PolicyVersion, PolicyFingerprint(ProfileBalanced)); err == nil {
		t.Fatal("plan accepted candidates scanned under a different policy")
	}
	if _, err := NewCleanupPlanWithPolicy(root, nil, PolicyVersion+1, fingerprint); err == nil {
		t.Fatal("plan accepted unsupported policy version")
	}
	if _, err := NewCleanupPlanWithPolicy(root, nil, PolicyVersion, ""); err == nil {
		t.Fatal("plan accepted an empty policy fingerprint")
	}
	if err := WriteCleanupPlanWithPolicy(filepath.Join(root, "invalid.json"), root, []Candidate{candidateWithStalePolicy(root)}, PolicyVersion, fingerprint); err == nil {
		t.Fatal("write accepted candidates from a different policy snapshot")
	}
}

func candidateWithStalePolicy(root string) Candidate {
	return Candidate{Path: filepath.Join(root, "stale"), policyVersion: PolicyVersion, policySnapshot: "stale"}
}

func TestCleanupPlanRejectsTraversalCandidate(t *testing.T) {
	root := t.TempDir()
	plan, err := NewCleanupPlan(root, []Candidate{{Path: filepath.Join(root, "candidate"), Bytes: 1}})
	if err != nil {
		t.Fatal(err)
	}
	plan.Candidates[0].Path = filepath.Join(root, "..", "outside")
	if _, _, err := ValidateCleanupPlan(plan, root, nil); err == nil || !strings.Contains(err.Error(), "escapes plan root") {
		t.Fatalf("expected traversal rejection, got %v", err)
	}
}

func TestCleanupPlanReportsWriteAndEncodeErrors(t *testing.T) {
	root := t.TempDir()
	if err := WriteCleanupPlan(filepath.Join(root, "missing", "plan.json"), root, nil); err == nil || !strings.Contains(err.Error(), "write cleanup plan") {
		t.Fatalf("expected cleanup plan write error, got %v", err)
	}

	oldMarshal := marshalSelectionManifest
	marshalSelectionManifest = func(any, string, string) ([]byte, error) {
		return nil, errors.New("boom")
	}
	t.Cleanup(func() { marshalSelectionManifest = oldMarshal })
	if err := WriteCleanupPlan(filepath.Join(root, "plan.json"), root, nil); err == nil || !strings.Contains(err.Error(), "encode cleanup plan") {
		t.Fatalf("expected cleanup plan encode error, got %v", err)
	}
}

func TestReadCleanupPlanRejectsInvalidFiles(t *testing.T) {
	root := t.TempDir()
	for name, content := range map[string]string{
		"invalid-json":    `{`,
		"old-schema":      `{"schema_version":1,"root":"/tmp","action":"delete"}`,
		"bad-schema":      `{"schema_version":4,"root":"/tmp","action":"delete"}`,
		"missing-policy":  `{"schema_version":3,"rule_catalog_version":2,"root":"/tmp","action":"delete"}`,
		"bad-action":      `{"schema_version":3,"rule_catalog_version":2,"policy_version":1,"policy_fingerprint":"abc","root":"/tmp","action":"inspect"}`,
		"missing-root":    `{"schema_version":3,"rule_catalog_version":2,"policy_version":1,"policy_fingerprint":"abc","action":"delete"}`,
		"old-catalog":     `{"schema_version":3,"rule_catalog_version":1,"policy_version":1,"policy_fingerprint":"abc","root":"/tmp","action":"delete"}`,
		"missing-catalog": `{"schema_version":3,"policy_version":1,"policy_fingerprint":"abc","root":"/tmp","action":"delete"}`,
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(root, name+".json")
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := ReadCleanupPlan(path); err == nil {
				t.Fatal("expected cleanup plan validation error")
			}
		})
	}
	if _, err := ReadCleanupPlan(filepath.Join(root, "missing.json")); err == nil || !strings.Contains(err.Error(), "read cleanup plan") {
		t.Fatalf("expected cleanup plan read error, got %v", err)
	}
}

func TestValidateCleanupPlanRejectsInvalidValues(t *testing.T) {
	root := t.TempDir()
	plan, err := NewCleanupPlan(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	plan.SchemaVersion++
	if _, _, err := ValidateCleanupPlan(plan, root, nil); err == nil || !strings.Contains(err.Error(), "unsupported cleanup plan schema") {
		t.Fatalf("expected schema error, got %v", err)
	}
	plan.SchemaVersion = CleanupPlanSchemaVersion
	plan.RuleCatalogVersion = RuleCatalogVersion + 1
	if _, _, err := ValidateCleanupPlan(plan, root, nil); err == nil || !strings.Contains(err.Error(), "rule catalog version") {
		t.Fatalf("expected catalog version error, got %v", err)
	}
	plan.RuleCatalogVersion = RuleCatalogVersion
	plan.Action = "inspect"
	if _, _, err := ValidateCleanupPlan(plan, root, nil); err == nil || !strings.Contains(err.Error(), "unsupported cleanup plan action") {
		t.Fatalf("expected action error, got %v", err)
	}
	plan.Action = "delete"
	if _, _, err := ValidateCleanupPlan(plan, filepath.Join(root, "other"), nil); err == nil || !strings.Contains(err.Error(), "root") {
		t.Fatalf("expected root error, got %v", err)
	}
}

func TestSelectionManifestFailsClosed(t *testing.T) {
	root := t.TempDir()
	modified := time.Now().UTC()
	candidate := Candidate{Path: filepath.Join(root, "candidate"), Bytes: 1, ModifiedAt: modified}
	manifest, err := NewSelectionManifest(root, []Candidate{candidate}, SelectionExclusions{})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := ValidateSelectionManifest(manifest, filepath.Join(root, "other"), []Candidate{candidate}); err == nil {
		t.Fatal("expected root mismatch")
	}
	candidate.Bytes = 2
	selected, mismatches, err := ValidateSelectionManifest(manifest, root, []Candidate{candidate})
	if err != nil || len(selected) != 0 || len(mismatches) != 1 || mismatches[0].Status != "changed" {
		t.Fatalf("expected changed audit entry: selected=%+v mismatches=%+v err=%v", selected, mismatches, err)
	}
}

func TestSelectionManifestRejectsUnsupportedSchema(t *testing.T) {
	root := t.TempDir()
	manifest, err := NewSelectionManifest(root, nil, SelectionExclusions{})
	if err != nil {
		t.Fatal(err)
	}
	manifest.SchemaVersion++
	if _, _, err := ValidateSelectionManifest(manifest, root, nil); err == nil {
		t.Fatal("expected unsupported schema error")
	}
}

func TestReadSelectionManifestRejectsInvalidFiles(t *testing.T) {
	root := t.TempDir()
	for name, tt := range map[string]struct {
		content string
		want    string
	}{
		"invalid-json": {content: "{", want: "decode selection manifest"},
		"missing-root": {content: `{"schema_version":1}`, want: "selection manifest root is required"},
		"bad-schema":   {content: `{"schema_version":2,"root":"/tmp"}`, want: "unsupported selection manifest schema version 2"},
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(root, name+".json")
			if err := os.WriteFile(path, []byte(tt.content), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := ReadSelectionManifest(path); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("ReadSelectionManifest error = %v, want %q", err, tt.want)
			}
		})
	}

	if _, err := ReadSelectionManifest(filepath.Join(root, "missing.json")); err == nil || !strings.Contains(err.Error(), "read selection manifest") {
		t.Fatalf("expected read selection manifest error, got %v", err)
	}
}

func TestWriteSelectionManifestReportsRootAndWriteErrors(t *testing.T) {
	root := t.TempDir()
	if err := WriteSelectionManifest(filepath.Join(root, "missing", "selection.json"), root, nil, SelectionExclusions{}); err == nil ||
		!strings.Contains(err.Error(), "write selection manifest") {
		t.Fatalf("expected write selection manifest error, got %v", err)
	}
}

func TestWriteSelectionManifestReportsEncodeErrors(t *testing.T) {
	oldMarshal := marshalSelectionManifest
	marshalSelectionManifest = func(any, string, string) ([]byte, error) {
		return nil, errors.New("boom")
	}
	t.Cleanup(func() {
		marshalSelectionManifest = oldMarshal
	})

	err := WriteSelectionManifest(filepath.Join(t.TempDir(), "selection.json"), t.TempDir(), nil, SelectionExclusions{})
	if err == nil || !strings.Contains(err.Error(), "encode selection manifest") {
		t.Fatalf("expected encode selection manifest error, got %v", err)
	}
}

func TestSelectionManifestReportsMissingCandidate(t *testing.T) {
	root := t.TempDir()
	candidate := Candidate{Path: filepath.Join(root, "node_modules"), Bytes: 1, ModifiedAt: time.Now().UTC(), IsDir: true}
	manifest, err := NewSelectionManifest(root, []Candidate{candidate}, SelectionExclusions{})
	if err != nil {
		t.Fatal(err)
	}

	selected, mismatches, err := ValidateSelectionManifest(manifest, root, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(selected) != 0 || len(mismatches) != 1 || mismatches[0].Status != "missing" {
		t.Fatalf("expected missing mismatch: selected=%+v mismatches=%+v", selected, mismatches)
	}
}
