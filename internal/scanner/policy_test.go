package scanner

import "testing"

func TestEvaluatePolicyUnknownValuesFailClosed(t *testing.T) {
	cases := []struct {
		name  string
		input PolicyInput
	}{
		{"unknown risk", PolicyInput{Risk: PolicyRiskUnknown, Activity: ActivityActive, Cost: CostLow, Profile: ProfileBalanced}},
		{"unknown activity", PolicyInput{Risk: PolicyRiskLow, Activity: ActivityUnknown, Cost: CostLow, Profile: ProfileBalanced}},
		{"unknown cost", PolicyInput{Risk: PolicyRiskLow, Activity: ActivityActive, Cost: CostUnknown, Profile: ProfileBalanced}},
		{"all unknown", PolicyInput{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			decision := EvaluatePolicy(tc.input)
			if decision.AutoEligible || !decision.Keep || !decision.ReviewOnly {
				t.Fatalf("unknown policy state did not fail closed: %+v", decision)
			}
		})
	}
}

func TestEvaluatePolicyHardDenyFloor(t *testing.T) {
	for _, input := range []PolicyInput{
		{Risk: PolicyRiskProtected, Activity: ActivityInactive, Cost: CostLow, Profile: ProfileExpanded, ExplicitlySelected: true},
		{Risk: PolicyRiskLow, Activity: ActivityInactive, Cost: CostLow, Profile: ProfileExpanded, ExplicitlySelected: true, HardDeny: true},
		{Risk: PolicyRiskOptIn, Activity: ActivityInactive, Cost: CostLow, Profile: ProfileExpanded, ExplicitlySelected: true, HardDeny: true},
	} {
		decision := EvaluatePolicy(input)
		if decision.AutoEligible || decision.Included || !decision.Keep || !decision.HardDenied {
			t.Fatalf("hard-deny floor was relaxed by input %+v: %+v", input, decision)
		}
	}
}

func TestEvaluatePolicyPreservesRiskProfileCompatibility(t *testing.T) {
	cases := []struct {
		profile string
		risk    PolicyRisk
		want    bool
	}{
		{"conservative", PolicyRiskLow, true},
		{"conservative", PolicyRiskReview, false},
		{"balanced", PolicyRiskReview, true},
		{"expanded", PolicyRiskReview, true},
		{"balanced", PolicyRiskOptIn, false},
		{"expanded", PolicyRiskOptIn, true},
		{"reckless", PolicyRiskLow, false},
	}
	for _, tc := range cases {
		t.Run(tc.profile+"/"+string(tc.risk), func(t *testing.T) {
			decision := EvaluatePolicy(PolicyInput{Risk: tc.risk, Activity: ActivityActive, Cost: CostLow, Profile: PolicyProfile(tc.profile), ExplicitlySelected: tc.profile == "expanded"})
			if decision.Included != tc.want {
				t.Fatalf("included=%t, want %t (%+v)", decision.Included, tc.want, decision)
			}
		})
	}
}

func TestEvaluatePolicyKnownDimensionsRemainIndependent(t *testing.T) {
	cases := []struct {
		name     string
		input    PolicyInput
		included bool
		auto     bool
	}{
		{"low active cheap", PolicyInput{Risk: PolicyRiskLow, Activity: ActivityActive, Cost: CostLow, Profile: ProfileBalanced}, true, true},
		{"review risk", PolicyInput{Risk: PolicyRiskReview, Activity: ActivityActive, Cost: CostLow, Profile: ProfileBalanced}, true, false},
		{"medium cost", PolicyInput{Risk: PolicyRiskLow, Activity: ActivityActive, Cost: CostMedium, Profile: ProfileBalanced}, true, false},
		{"high cost", PolicyInput{Risk: PolicyRiskLow, Activity: ActivityActive, Cost: CostHigh, Profile: ProfileExpanded}, true, false},
		{"inactive activity", PolicyInput{Risk: PolicyRiskLow, Activity: ActivityInactive, Cost: CostLow, Profile: ProfileBalanced}, true, false},
		{"opt-in explicit", PolicyInput{Risk: PolicyRiskOptIn, Activity: ActivityActive, Cost: CostLow, Profile: ProfileExpanded, ExplicitlySelected: true}, true, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			decision := EvaluatePolicy(tc.input)
			if decision.Included != tc.included || decision.AutoEligible != tc.auto || decision.Keep == tc.auto || decision.ReviewOnly == tc.auto {
				t.Fatalf("decision = %+v; want included=%t auto=%t", decision, tc.included, tc.auto)
			}
		})
	}
}

func TestProfileAllowsRejectsUnknownValues(t *testing.T) {
	if profileAllows(PolicyRiskLow, PolicyProfile("reckless")) || profileAllows(PolicyRiskUnknown, ProfileExpanded) {
		t.Fatal("unknown policy values must never be allowed")
	}
}

func TestEvaluatePolicyUnknownProjectOverrideFailsClosed(t *testing.T) {
	decision := EvaluatePolicy(PolicyInput{
		Risk: PolicyRiskLow, Activity: ActivityActive, Cost: CostLow,
		Profile: ProfileExpanded, ProjectOverride: ProjectOverrideMode("delete"),
	})
	if decision.Included || decision.AutoEligible || !decision.Keep || !decision.ReviewOnly {
		t.Fatalf("unknown project override did not fail closed: %+v", decision)
	}
}

func TestProjectPolicyFingerprintIsBoundedToExplicitContent(t *testing.T) {
	base := PolicyFingerprint(ProfileBalanced)
	if got := PolicyFingerprintWithProject(ProfileBalanced, ""); got != base {
		t.Fatalf("empty project policy fingerprint = %q, want base %q", got, base)
	}
	first := PolicyFingerprintWithProject(ProfileBalanced, "project-policy-a")
	if first == base || first == PolicyFingerprintWithProject(ProfileBalanced, "project-policy-b") {
		t.Fatalf("project policy was not included in policy fingerprint: %q", first)
	}
}
