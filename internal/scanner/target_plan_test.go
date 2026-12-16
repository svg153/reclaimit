package scanner

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/svg153/reclaimit/internal/process"
)

func TestPlanForTargetSelectsLeastRegretDeterministically(t *testing.T) {
	root := t.TempDir()
	items := []Candidate{
		{Path: filepath.Join(root, "review-large"), Bytes: 20, RiskLevel: RiskReview, ActivityState: process.StateInactive, RegenerationCost: CostLow},
		{Path: filepath.Join(root, "low-b"), Bytes: 6, RiskLevel: RiskLow, ActivityState: process.StateInactive, RegenerationCost: CostMedium},
		{Path: filepath.Join(root, "low-a"), Bytes: 5, RiskLevel: RiskLow, ActivityState: process.StateInactive, RegenerationCost: CostLow},
		{Path: filepath.Join(root, "low-c"), Bytes: 5, RiskLevel: RiskLow, ActivityState: process.StateInactive, RegenerationCost: CostLow},
	}
	want := []string{items[2].Path, items[3].Path}
	for i := 0; i < 3; i++ {
		report := Report{AvailableBytes: 100, SelectedCandidates: append([]Candidate(nil), items...)}
		plan, err := PlanForTarget(report, 110)
		if err != nil {
			t.Fatalf("PlanForTarget returned error: %v", err)
		}
		got := candidatePaths(plan.Candidates)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("selected paths = %v, want deterministic least-regret order %v", got, want)
		}
		if plan.RequiredReclaimBytes != 10 || plan.EstimatedReclaimBytes != 10 || plan.UnmetTargetBytes != 0 {
			t.Fatalf("target accounting = %+v", plan)
		}
	}
}

func TestPlanForTargetReportsAlreadyMetAndInsufficientTargets(t *testing.T) {
	report := Report{AvailableBytes: 100, SelectedCandidates: []Candidate{
		{Path: filepath.Join(t.TempDir(), "safe"), Bytes: 4, RiskLevel: RiskLow, ActivityState: process.StateInactive, RegenerationCost: CostLow},
		{Path: filepath.Join(t.TempDir(), "protected"), Bytes: 100, RiskLevel: string(PolicyRiskProtected), ActivityState: process.StateInactive, RegenerationCost: CostLow},
		{Path: filepath.Join(t.TempDir(), "review-risk"), Bytes: 100, RiskLevel: RiskReview, ActivityState: process.StateInactive, RegenerationCost: CostLow},
		{Path: filepath.Join(t.TempDir(), "opt-in"), Bytes: 100, RiskLevel: RiskOptIn, ActivityState: process.StateInactive, RegenerationCost: CostLow},
		{Path: filepath.Join(t.TempDir(), "kept"), Bytes: 100, RiskLevel: RiskLow, ProjectOverride: OverrideKeep, ActivityState: process.StateInactive, RegenerationCost: CostLow},
		{Path: filepath.Join(t.TempDir(), "review-only"), Bytes: 100, RiskLevel: RiskLow, PolicyReviewOnly: true, ActivityState: process.StateInactive, RegenerationCost: CostLow},
		{Path: filepath.Join(t.TempDir(), "active"), Bytes: 100, RiskLevel: RiskLow, ActivityState: process.StateActive, RegenerationCost: CostLow},
		{Path: filepath.Join(t.TempDir(), "unknown-cost"), Bytes: 100, RiskLevel: RiskLow, ActivityState: process.StateInactive, RegenerationCost: CostUnknown},
	}}

	met, err := PlanForTarget(report, 90)
	if err != nil {
		t.Fatalf("PlanForTarget below current capacity returned error: %v", err)
	}
	if len(met.Candidates) != 0 || met.RequiredReclaimBytes != 0 || met.UnmetTargetBytes != 0 {
		t.Fatalf("already-met target selected candidates: %+v", met)
	}

	short, err := PlanForTarget(report, 110)
	if err != nil {
		t.Fatalf("PlanForTarget insufficient capacity returned error: %v", err)
	}
	if len(short.Candidates) != 1 || short.Candidates[0].Bytes != 4 || short.EstimatedReclaimBytes != 4 || short.UnmetTargetBytes != 6 {
		t.Fatalf("insufficient target widened eligibility or misreported shortfall: %+v", short)
	}
}

func TestPlanForTargetRejectsNegativeTarget(t *testing.T) {
	if _, err := PlanForTarget(Report{}, -1); err == nil {
		t.Fatal("PlanForTarget accepted a negative free-space target")
	}
}

func TestTargetPlanSummaryCopiesAccounting(t *testing.T) {
	plan := TargetPlan{
		CurrentAvailableBytes: 2,
		TargetAvailableBytes:  8,
		RequiredReclaimBytes:  6,
		EstimatedReclaimBytes: 4,
		UnmetTargetBytes:      2,
	}
	if got, want := plan.Summary(), (TargetPlanSummary{
		CurrentAvailableBytes: 2,
		TargetAvailableBytes:  8,
		RequiredReclaimBytes:  6,
		EstimatedReclaimBytes: 4,
		UnmetTargetBytes:      2,
	}); got != want {
		t.Fatalf("summary = %+v, want %+v", got, want)
	}
}

func TestEligibleTargetCandidatesExcludesUnsafeOrUnknownEvidence(t *testing.T) {
	safe := Candidate{Path: "safe", Bytes: 1, RiskLevel: RiskLow, ActivityState: process.StateInactive, RegenerationCost: CostLow}
	input := []Candidate{
		safe,
		{Path: "empty", Bytes: 0, RiskLevel: RiskLow, ActivityState: process.StateInactive, RegenerationCost: CostLow},
		{Path: "project-kept", Bytes: 1, RiskLevel: RiskLow, ProjectOverride: OverrideKeep, ActivityState: process.StateInactive, RegenerationCost: CostLow},
		{Path: "project-review", Bytes: 1, RiskLevel: RiskLow, ProjectOverride: OverrideReview, ActivityState: process.StateInactive, RegenerationCost: CostLow},
		{Path: "report-only", Bytes: 1, RiskLevel: RiskLow, PolicyReviewOnly: true, ActivityState: process.StateInactive, RegenerationCost: CostLow},
		{Path: "unknown-activity", Bytes: 1, RiskLevel: RiskLow, ActivityState: process.StateUnknown, RegenerationCost: CostLow},
		{Path: "unknown-cost", Bytes: 1, RiskLevel: RiskLow, ActivityState: process.StateInactive, RegenerationCost: CostUnknown},
		{Path: "unknown-risk", Bytes: 1, RiskLevel: "unknown", ActivityState: process.StateInactive, RegenerationCost: CostLow},
		{Path: "review-risk", Bytes: 1, RiskLevel: RiskReview, ActivityState: process.StateInactive, RegenerationCost: CostLow},
		{Path: "opt-in", Bytes: 1, RiskLevel: RiskOptIn, ActivityState: process.StateInactive, RegenerationCost: CostLow},
	}
	got := eligibleTargetCandidates(input)
	if len(got) != 1 || got[0].Path != safe.Path {
		t.Fatalf("eligible candidates = %+v, want only safe evidence", got)
	}
}

func TestTargetPlanRankingHelpers(t *testing.T) {
	for _, test := range []struct {
		name string
		got  int
		want int
	}{
		{name: "inactive", got: activityRank(process.StateInactive), want: 0},
		{name: "other activity", got: activityRank(process.StateActive), want: 1},
		{name: "low cost", got: costRank(CostLow), want: 0},
		{name: "medium cost", got: costRank(CostMedium), want: 1},
		{name: "high cost", got: costRank(CostHigh), want: 2},
		{name: "unknown cost", got: costRank(CostUnknown), want: 3},
	} {
		t.Run(test.name, func(t *testing.T) {
			if test.got != test.want {
				t.Fatalf("rank = %d, want %d", test.got, test.want)
			}
		})
	}
}

func TestPlanForTargetDeduplicatesNestedCandidatePaths(t *testing.T) {
	root := t.TempDir()
	parent := filepath.Join(root, "target")
	child := filepath.Join(parent, "debug")
	report := Report{AvailableBytes: 10, SelectedCandidates: []Candidate{
		{Path: child, Bytes: 6, RiskLevel: RiskLow, ActivityState: process.StateInactive, RegenerationCost: CostLow},
		{Path: parent, Bytes: 10, RiskLevel: RiskLow, ActivityState: process.StateInactive, RegenerationCost: CostLow},
	}}

	plan, err := PlanForTarget(report, 20)
	if err != nil {
		t.Fatalf("PlanForTarget returned error: %v", err)
	}
	if len(plan.Candidates) != 1 || plan.Candidates[0].Path != parent || plan.EstimatedReclaimBytes != 10 {
		t.Fatalf("nested candidates counted more than once: %+v", plan)
	}
}

func TestPlanForTargetKeepsNonNestedCandidates(t *testing.T) {
	root := t.TempDir()
	first := filepath.Join(root, "cache-a")
	second := filepath.Join(root, "cache-b")
	report := Report{AvailableBytes: 1, SelectedCandidates: []Candidate{
		{Path: first, Bytes: 2, RiskLevel: RiskLow, ActivityState: process.StateInactive, RegenerationCost: CostLow},
		{Path: second, Bytes: 3, RiskLevel: RiskLow, ActivityState: process.StateInactive, RegenerationCost: CostLow},
	}}
	plan, err := PlanForTarget(report, 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Candidates) != 2 || plan.EstimatedReclaimBytes != 5 {
		t.Fatalf("independent candidate paths were not both planned: %+v", plan)
	}
}

func TestPlanForTargetDoesNotMutateInputOrFilesystem(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cache")
	original := Candidate{Path: path, Bytes: 7, RiskLevel: RiskLow, ActivityState: process.StateInactive, RegenerationCost: CostLow}
	report := Report{AvailableBytes: 1, SelectedCandidates: []Candidate{original}}

	plan, err := PlanForTarget(report, 8)
	if err != nil {
		t.Fatalf("PlanForTarget returned error: %v", err)
	}
	if !reflect.DeepEqual(report.SelectedCandidates[0], original) {
		t.Fatalf("planner mutated input candidate: %+v", report.SelectedCandidates[0])
	}
	if len(plan.Candidates) != 1 {
		t.Fatalf("selected candidates = %+v, want one planned item", plan.Candidates)
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("planner touched filesystem path, lstat error = %v", err)
	}
}

func candidatePaths(candidates []Candidate) []string {
	paths := make([]string, len(candidates))
	for index, candidate := range candidates {
		paths[index] = candidate.Path
	}
	return paths
}
