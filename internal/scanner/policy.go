package scanner

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
)

const PolicyVersion = 1

func PolicyFingerprint(profile PolicyProfile) string {
	value := fmt.Sprintf("reclaimit-policy-%d|%s|immutable-hard-deny-v1", PolicyVersion, profile)
	digest := sha256.Sum256([]byte(value))
	return hex.EncodeToString(digest[:])
}

func PolicyFingerprintWithProject(profile PolicyProfile, projectFingerprint string) string {
	base := PolicyFingerprint(profile)
	if projectFingerprint == "" {
		return base
	}
	digest := sha256.Sum256([]byte(base + "|project:" + projectFingerprint))
	return hex.EncodeToString(digest[:])
}

func fingerprintCandidatePolicy(profile PolicyProfile, rule Rule) string {
	return fingerprintCandidatePolicySnapshot(PolicyFingerprint(profile), rule)
}

func fingerprintCandidatePolicySnapshot(snapshot string, rule Rule) string {
	value := fmt.Sprintf("%s|rule:%s", snapshot, ruleFingerprint(rule))
	digest := sha256.Sum256([]byte(value))
	return hex.EncodeToString(digest[:])
}

// Policy vocabularies keep independent safety, activity, and regeneration
// evidence separate. Unknown is explicit so callers cannot treat zero values
// as evidence of safety.
type PolicyRisk string

const (
	PolicyRiskUnknown   PolicyRisk = "unknown"
	PolicyRiskLow       PolicyRisk = "low"
	PolicyRiskReview    PolicyRisk = "review"
	PolicyRiskOptIn     PolicyRisk = "opt-in"
	PolicyRiskProtected PolicyRisk = "protected"
)

type ActivityState string

const (
	ActivityUnknown  ActivityState = "unknown"
	ActivityActive   ActivityState = "active"
	ActivityInactive ActivityState = "inactive"
)

type RegenerationCost string

const (
	CostUnknown RegenerationCost = "unknown"
	CostLow     RegenerationCost = "low"
	CostMedium  RegenerationCost = "medium"
	CostHigh    RegenerationCost = "high"
)

type PolicyProfile string

const (
	ProfileConservative PolicyProfile = "conservative"
	ProfileBalanced     PolicyProfile = "balanced"
	ProfileExpanded     PolicyProfile = "expanded"
)

type ProjectOverrideMode string

const (
	OverrideNone   ProjectOverrideMode = ""
	OverrideKeep   ProjectOverrideMode = "keep"
	OverrideReview ProjectOverrideMode = "review"
)

type PolicyInput struct {
	Risk               PolicyRisk
	Activity           ActivityState
	Cost               RegenerationCost
	Profile            PolicyProfile
	ExplicitlySelected bool
	HardDeny           bool
	ProjectOverride    ProjectOverrideMode
}

type PolicyDecision struct {
	Included     bool
	ReviewOnly   bool
	AutoEligible bool
	Keep         bool
	HardDenied   bool
	Reasons      []string
}

// EvaluatePolicy applies the immutable hard-deny floor before any profile or
// evidence. AutoEligible means the finding may be admitted without an explicit
// review-only hold; it never authorizes deletion or bypasses a later approval.
func EvaluatePolicy(input PolicyInput) PolicyDecision {
	decision := PolicyDecision{Keep: true, ReviewOnly: true}
	if input.HardDeny || input.Risk == PolicyRiskProtected {
		decision.HardDenied = true
		decision.Reasons = []string{"immutable hard-deny floor protects this resource"}
		return decision
	}
	if !knownRisk(input.Risk) || !knownProfile(input.Profile) {
		decision.Reasons = []string{"unknown policy evidence requires review and keep"}
		return decision
	}
	if input.Risk == PolicyRiskOptIn && !input.ExplicitlySelected {
		decision.Reasons = []string{"opt-in risk requires explicit selection"}
		return decision
	}
	if input.ProjectOverride != OverrideNone && input.ProjectOverride != OverrideKeep && input.ProjectOverride != OverrideReview {
		decision.Reasons = []string{"unknown project override requires review and keep"}
		return decision
	}
	if !profileAllows(input.Risk, input.Profile) && (input.Risk != PolicyRiskOptIn || !input.ExplicitlySelected) {
		decision.Reasons = []string{"risk profile excludes this resource"}
		return decision
	}
	decision.Included = true
	if input.ProjectOverride == OverrideKeep {
		decision.Reasons = []string{"project policy explicitly keeps this resource"}
		return decision
	}
	if input.ProjectOverride == OverrideReview {
		decision.Keep = false
		decision.Reasons = []string{"project policy requires review before cleanup"}
		return decision
	}
	if !knownActivity(input.Activity) || !knownCost(input.Cost) || input.Risk != PolicyRiskLow || input.Activity != ActivityActive || input.Cost != CostLow || input.Risk == PolicyRiskOptIn {
		decision.Reasons = []string{"resource remains report-only for review"}
		return decision
	}
	decision.ReviewOnly = false
	decision.Keep = false
	decision.AutoEligible = true
	decision.Reasons = []string{"known low-risk, active, low-cost evidence"}
	return decision
}

func knownRisk(risk PolicyRisk) bool {
	return risk == PolicyRiskLow || risk == PolicyRiskReview || risk == PolicyRiskOptIn || risk == PolicyRiskProtected
}

func knownActivity(activity ActivityState) bool {
	return activity == ActivityActive || activity == ActivityInactive
}

func knownCost(cost RegenerationCost) bool {
	return cost == CostLow || cost == CostMedium || cost == CostHigh
}

func knownProfile(profile PolicyProfile) bool {
	return profile == ProfileConservative || profile == ProfileBalanced || profile == ProfileExpanded
}

func profileAllows(risk PolicyRisk, profile PolicyProfile) bool {
	switch profile {
	case ProfileConservative:
		return risk == PolicyRiskLow
	case ProfileBalanced:
		return risk == PolicyRiskLow || risk == PolicyRiskReview
	case ProfileExpanded:
		return risk == PolicyRiskLow || risk == PolicyRiskReview || risk == PolicyRiskOptIn

	default:
		return false
	}
}
