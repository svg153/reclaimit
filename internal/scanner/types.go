package scanner

import (
	"time"

	"github.com/svg153/reclaimit/internal/process"
)

const (
	RiskLow    = "low"
	RiskReview = "review"
	RiskOptIn  = "opt-in"
)

type Category struct {
	Key            string
	Display        string
	Description    string
	SafetyNote     string
	RiskLevel      string
	DirectoryNames map[string]struct{}
	DirectoryPaths map[string]struct{}
	FileExtensions map[string]struct{}
}

type PathSize struct {
	Path  string
	Bytes int64
}

type Candidate struct {
	Category         string
	CategoryKey      string
	Path             string
	Group            string
	Bytes            int64
	ActivityState    process.State    `json:"activity_state,omitempty"`
	RegenerationCost RegenerationCost `json:"regeneration_cost,omitempty"`
	Description      string
	SafetyNote       string
	RiskLevel        string
	ProjectOverride  ProjectOverrideMode `json:"project_override,omitempty"`
	PolicyReviewOnly bool                `json:"policy_review_only,omitempty"`
	ModifiedAt       time.Time
	IsDir            bool
	root             string
	policy           string
	policyVersion    int
	policySnapshot   string
}

type CategorySummary struct {
	Category    string
	CategoryKey string
	Bytes       int64
	Count       int
	Description string
}

type GroupSummary struct {
	Group      string
	Bytes      int64
	Count      int
	ModifiedAt time.Time
}

type InactiveProject struct {
	Path           string        `json:"path"`
	GeneratedBytes int64         `json:"generated_bytes"`
	GeneratedCount int           `json:"generated_count"`
	LastActivity   time.Time     `json:"last_activity"`
	ActivityState  process.State `json:"activity_state"`
	ReviewOnly     bool          `json:"review_only"`
	Reason         string        `json:"reason"`
}

type Report struct {
	Anonymous                 bool
	PolicyVersion             int    `json:"policy_version"`
	PolicyFingerprint         string `json:"policy_fingerprint"`
	RuleCatalogVersion        int
	Command                   string
	Root                      string
	TotalBytes                int64
	FreeBytes                 int64
	AvailableBytes            int64
	FilesystemBytes           int64
	TopEntries                []PathSize
	TopFiles                  []PathSize
	Candidates                []Candidate
	SelectedCandidates        []Candidate
	CandidateBytes            int64
	SelectedBytes             int64
	CategorySummaries         []CategorySummary
	GroupSummaries            []GroupSummary
	SelectedCategorySummaries []CategorySummary
	SelectedGroupSummaries    []GroupSummary
	TargetPlan                *TargetPlanSummary `json:"target_plan,omitempty"`
	DeletedBytes              int64
	ExpectedDeletedBytes      int64
	VerifiedDeletedBytes      int64
	SkippedCleanCandidates    int
	FailedCleanCandidates     int
	CleanIssues               []CleanIssue
	SelectionMismatches       []SelectionMismatch
	InactiveProjects          []InactiveProject
	EntriesScanned            int64
	EntriesSkipped            int64
	TruncatedDirectories      int64
	MaxDepthReached           int
}
