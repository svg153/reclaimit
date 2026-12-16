package scanner

import (
	"errors"
	"path/filepath"
	"sort"
	"strings"

	"github.com/svg153/reclaimit/internal/process"
)

// TargetPlan is a read-only estimate for reaching a requested available-space
// target with candidates that already passed scan selection and policy.
type TargetPlan struct {
	CurrentAvailableBytes int64       `json:"current_available_bytes"`
	TargetAvailableBytes  int64       `json:"target_available_bytes"`
	RequiredReclaimBytes  int64       `json:"required_reclaim_bytes"`
	EstimatedReclaimBytes int64       `json:"estimated_reclaim_bytes"`
	UnmetTargetBytes      int64       `json:"unmet_target_bytes"`
	TargetMet             bool        `json:"target_met"`
	Candidates            []Candidate `json:"candidates"`
}

// TargetPlanSummary contains target accounting without duplicating candidate
// paths already present in the report's selected-candidate list.
type TargetPlanSummary struct {
	CurrentAvailableBytes int64 `json:"current_available_bytes"`
	TargetAvailableBytes  int64 `json:"target_available_bytes"`
	RequiredReclaimBytes  int64 `json:"required_reclaim_bytes"`
	EstimatedReclaimBytes int64 `json:"estimated_reclaim_bytes"`
	UnmetTargetBytes      int64 `json:"unmet_target_bytes"`
	TargetMet             bool  `json:"target_met"`
}

func (plan TargetPlan) Summary() TargetPlanSummary {
	return TargetPlanSummary{
		CurrentAvailableBytes: plan.CurrentAvailableBytes,
		TargetAvailableBytes:  plan.TargetAvailableBytes,
		RequiredReclaimBytes:  plan.RequiredReclaimBytes,
		EstimatedReclaimBytes: plan.EstimatedReclaimBytes,
		UnmetTargetBytes:      plan.UnmetTargetBytes,
		TargetMet:             plan.TargetMet,
	}
}

// PlanForTarget selects candidates from the report's existing selection. It
// neither broadens scanner policy nor accesses or mutates the filesystem.
func PlanForTarget(report Report, targetAvailableBytes int64) (TargetPlan, error) {
	if targetAvailableBytes < 0 {
		return TargetPlan{}, errors.New("target available bytes must be non-negative")
	}
	plan := TargetPlan{
		CurrentAvailableBytes: report.AvailableBytes,
		TargetAvailableBytes:  targetAvailableBytes,
		Candidates:            make([]Candidate, 0),
	}
	if targetAvailableBytes > report.AvailableBytes {
		plan.RequiredReclaimBytes = targetAvailableBytes - report.AvailableBytes
	}
	if plan.RequiredReclaimBytes == 0 {
		plan.TargetMet = true
		return plan, nil
	}

	candidates := eligibleTargetCandidates(report.SelectedCandidates)
	for _, candidate := range candidates {
		if overlapsPlannedPath(candidate.Path, plan.Candidates) {
			continue
		}
		plan.Candidates = append(plan.Candidates, candidate)
		plan.EstimatedReclaimBytes += candidate.Bytes
		if plan.EstimatedReclaimBytes >= plan.RequiredReclaimBytes {
			break
		}
	}
	if plan.EstimatedReclaimBytes < plan.RequiredReclaimBytes {
		plan.UnmetTargetBytes = plan.RequiredReclaimBytes - plan.EstimatedReclaimBytes
	} else {
		plan.TargetMet = true
	}
	return plan, nil
}

func eligibleTargetCandidates(candidates []Candidate) []Candidate {
	eligible := make([]Candidate, 0, len(candidates))
	for _, candidate := range candidates {
		if candidate.Bytes <= 0 || candidate.ProjectOverride != OverrideNone || candidate.PolicyReviewOnly {
			continue
		}
		if candidate.ActivityState != process.StateInactive || !knownCost(candidate.RegenerationCost) {
			continue
		}
		// Target plans can only estimate candidates that meet the low-risk
		// cleanup contract. Review and opt-in findings remain report-only.
		if candidate.RiskLevel != RiskLow {
			continue
		}
		eligible = append(eligible, candidate)
	}
	sort.Slice(eligible, func(i, j int) bool {
		left, right := eligible[i], eligible[j]
		if riskRank(left.RiskLevel) != riskRank(right.RiskLevel) {
			return riskRank(left.RiskLevel) < riskRank(right.RiskLevel)
		}
		if activityRank(left.ActivityState) != activityRank(right.ActivityState) {
			return activityRank(left.ActivityState) < activityRank(right.ActivityState)
		}
		if costRank(left.RegenerationCost) != costRank(right.RegenerationCost) {
			return costRank(left.RegenerationCost) < costRank(right.RegenerationCost)
		}
		return filepath.Clean(left.Path) < filepath.Clean(right.Path)
	})
	return eligible
}

func activityRank(state process.State) int {
	if state == process.StateInactive {
		return 0
	}
	return 1
}

func costRank(cost RegenerationCost) int {
	switch cost {
	case CostLow:
		return 0
	case CostMedium:
		return 1
	case CostHigh:
		return 2
	default:
		return 3
	}
}

func overlapsPlannedPath(path string, planned []Candidate) bool {
	for _, existing := range planned {
		if sameOrNestedPath(path, existing.Path) || sameOrNestedPath(existing.Path, path) {
			return true
		}
	}
	return false
}

func sameOrNestedPath(ancestor, candidate string) bool {
	ancestor = filepath.Clean(ancestor)
	candidate = filepath.Clean(candidate)
	relative, err := filepath.Rel(ancestor, candidate)
	if err != nil {
		return false
	}
	return relative == "." || (relative != ".." && !filepath.IsAbs(relative) && !strings.HasPrefix(relative, ".."+string(filepath.Separator)))
}
