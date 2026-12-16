package scanner

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/svg153/reclaimit/internal/history"
	"github.com/svg153/reclaimit/internal/process"
)

type CleanOptions struct {
	DryRun            bool
	Logger            *slog.Logger
	Root              string
	Catalog           RuleCatalog
	RiskProfile       string
	ProjectPolicyFile string
	ProcessAdapter    process.Adapter
	HistoryDirectory  string
	PlanID            string
}

type CleanIssue struct {
	Path           string `json:"path"`
	QuarantinePath string `json:"quarantine_path,omitempty"`
	Status         string `json:"status"`
	Reason         string `json:"reason"`
	Bytes          int64  `json:"bytes"`
}

type CleanResult struct {
	Candidates        int
	ExpectedBytes     int64
	VerifiedBytes     int64
	DeletedBytes      int64
	DeletedCandidates int
	SkippedBytes      int64
	SkippedCandidates int
	FailedBytes       int64
	FailedCandidates  int
	OperationID       string
	Issues            []CleanIssue
}

type verifiedCandidate struct {
	candidate      Candidate
	actualBytes    int64
	info           os.FileInfo
	root           string
	catalog        RuleCatalog
	profile        PolicyProfile
	policySnapshot string
	processRoot    string
	processAdapter process.Adapter
	recordState    func(status, quarantinePath, message string) error
}

type cleanOperations struct {
	lstat     func(string) (os.FileInfo, error)
	mkdirTemp func(string, string) (string, error)
	rename    func(string, string) error
	removeAll func(string) error
	remove    func(string) error
}

var defaultCleanOperations = cleanOperations{
	lstat:     os.Lstat,
	mkdirTemp: os.MkdirTemp,
	rename:    os.Rename,
	removeAll: os.RemoveAll,
	remove:    os.Remove,
}

// Clean removes verified candidates and keeps processing after an individual
// candidate fails. It preserves the historical API; callers that need the
// per-candidate audit trail should use CleanWithOptions.
func Clean(candidates []Candidate) (int64, error) {
	result, _ := CleanWithOptions(candidates, CleanOptions{})
	if result.FailedCandidates > 0 {
		return result.DeletedBytes, fmt.Errorf("clean failed for %d candidate(s)", result.FailedCandidates)
	}
	return result.DeletedBytes, nil
}

// DryRun validates candidates without removing anything. Missing or changed
// candidates are skipped, while filesystem failures are returned.
func DryRun(candidates []Candidate) (int64, error) {
	result, _ := CleanWithOptions(candidates, CleanOptions{DryRun: true})
	if result.FailedCandidates > 0 {
		return result.VerifiedBytes, fmt.Errorf("dry-run failed for %d candidate(s)", result.FailedCandidates)
	}
	return result.VerifiedBytes, nil
}

// CleanWithOptions performs a full preflight before deletion, records every
// candidate outcome, and verifies that successful deletions removed the path.
// DryRun uses the same preflight and reporting path without deleting anything.
func CleanWithOptions(candidates []Candidate, options CleanOptions) (CleanResult, error) {
	return CleanWithContext(context.Background(), candidates, options)
}

func cleanWithOperations(candidates []Candidate, options CleanOptions, operations cleanOperations) (CleanResult, error) {
	return cleanWithContextAndOperations(context.Background(), candidates, options, operations)
}

func CleanWithContext(ctx context.Context, candidates []Candidate, options CleanOptions) (CleanResult, error) {
	return cleanWithContextAndOperations(ctx, candidates, options, defaultCleanOperations)
}

func cleanWithContextAndOperations(ctx context.Context, candidates []Candidate, options CleanOptions, operations cleanOperations) (CleanResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if options.Catalog.Version == 0 {
		options.Catalog = BuiltInRuleCatalog()
	}
	if options.ProcessAdapter == nil {
		options.ProcessAdapter = process.NewAdapter()
	}
	if err := validateRiskProfile(options.RiskProfile); err != nil {
		return CleanResult{}, err
	}
	profile := legacyProfile(options.RiskProfile)
	projectPolicy := ProjectPolicy{Overrides: map[string]ProjectOverride{}}
	if options.ProjectPolicyFile != "" {
		policyRoot := options.Root
		if policyRoot == "" && len(candidates) > 0 {
			policyRoot = candidates[0].root
		}
		var err error
		projectPolicy, err = LoadProjectPolicy(options.ProjectPolicyFile, policyRoot)
		if err != nil {
			return CleanResult{}, err
		}
	}
	policySnapshot := PolicyFingerprintWithProject(profile, projectPolicy.Fingerprint)
	logger := options.Logger
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}

	normalized := collapseNestedCandidates(candidates)
	result := CleanResult{
		Candidates:    len(normalized),
		ExpectedBytes: sumCandidateBytes(normalized),
	}
	verified := make([]verifiedCandidate, 0, len(normalized))

	// Preflight every candidate before deleting any candidate.
	for _, candidate := range normalized {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		if candidate.ProjectOverride == OverrideNone {
			if override, ok := projectPolicy.OverrideFor(candidate.Path); ok {
				candidate.ProjectOverride = override.Mode
			}
		}
		rootValue := options.Root
		if rootValue == "" {
			rootValue = candidate.root
		}
		root, rootError := canonicalPath(rootValue)
		var actualBytes int64
		var info os.FileInfo
		var issue *CleanIssue
		if rootValue == "" {
			issue = &CleanIssue{Status: "skipped", Reason: "candidate has no verified scan root", Bytes: candidate.Bytes}
		} else if rootError != nil {
			issue = &CleanIssue{Status: "failed", Reason: fmt.Sprintf("resolve scan root: %v", rootError), Bytes: candidate.Bytes}
		} else if candidate.root != "" && options.Root != "" {
			scannedRoot, err := canonicalPath(candidate.root)
			if err != nil || scannedRoot != root {
				issue = &CleanIssue{Status: "skipped", Reason: "candidate scan root changed", Bytes: candidate.Bytes}
			} else {
				actualBytes, info, issue = verifyCandidateAtRoot(ctx, candidate, root, options.Catalog, profile, policySnapshot)
			}
		} else {
			actualBytes, info, issue = verifyCandidateAtRoot(ctx, candidate, root, options.Catalog, profile, policySnapshot)
		}
		if err := ctx.Err(); err != nil {
			return result, err
		}
		if issue != nil {
			result.addIssue(candidate, *issue)
			logger.Warn("clean candidate skipped",
				"path", candidate.Path,
				"status", issue.Status,
				"reason", issue.Reason,
			)
			continue
		}
		result.VerifiedBytes += actualBytes
		candidate.root = root
		processRoot := candidate.Group
		if processRoot == "" {
			processRoot = root
		}
		verified = append(verified, verifiedCandidate{candidate: candidate, actualBytes: actualBytes, info: info, root: root, catalog: options.Catalog, profile: profile, policySnapshot: policySnapshot, processRoot: processRoot, processAdapter: options.ProcessAdapter})
		logger.Info("clean candidate verified",
			"path", candidate.Path,
			"bytes", actualBytes,
		)
	}

	if options.DryRun {
		logger.Info("clean dry-run completed",
			"candidates", result.Candidates,
			"verified", len(verified),
			"verified_bytes", result.VerifiedBytes,
			"skipped", result.SkippedCandidates,
			"failed", result.FailedCandidates,
		)
		return result, nil
	}
	var store history.Store
	var operation history.Operation
	if options.HistoryDirectory != "" {
		var err error
		store, operation, err = startHistory(options, result, normalized, verified)
		if err != nil {
			return result, err
		}
		result.OperationID = operation.ID
	}

	for _, item := range verified {
		if err := ctx.Err(); err != nil {
			if options.HistoryDirectory != "" {
				operation.Status = history.StatusInterrupted
				operation.Error = "cleanup canceled"
				_ = store.Save(operation)
			}
			return result, err
		}
		if options.HistoryDirectory != "" {
			itemIndex := historyItemIndex(operation.Items, item.candidate.Path)
			item.recordState = func(status, quarantinePath, message string) error {
				if itemIndex < 0 {
					return errors.New("cleanup history item is missing")
				}
				operation.Items[itemIndex].Status = status
				operation.Items[itemIndex].QuarantinePath = quarantinePath
				operation.Items[itemIndex].Error = message
				return store.Save(operation)
			}
		}
		deleted, issue := quarantineAndDeleteWithContext(ctx, item, operations)
		if err := ctx.Err(); err != nil {
			if options.HistoryDirectory != "" {
				operation.Status = history.StatusInterrupted
				operation.Error = "cleanup canceled"
				_ = store.Save(operation)
			}
			return result, err
		}
		if issue != nil {
			if item.recordState != nil {
				_ = item.recordState(issue.Status, issue.QuarantinePath, issue.Reason)
			}
			result.addIssue(item.candidate, *issue)
			logger.Warn("clean candidate outcome",
				"path", item.candidate.Path,
				"quarantine_path", issue.QuarantinePath,
				"status", issue.Status,
				"reason", issue.Reason,
			)
		}
		if !deleted {
			continue
		}
		if item.recordState != nil {
			if err := item.recordState(history.StatusDeleted, "", ""); err != nil {
				result.addIssue(item.candidate, CleanIssue{Status: "warning", Reason: "candidate deleted but cleanup history update failed", Bytes: item.actualBytes})
			}
		}

		result.DeletedCandidates++
		result.DeletedBytes += item.actualBytes
		logger.Info("clean candidate deleted",
			"path", item.candidate.Path,
			"bytes", item.actualBytes,
		)
	}
	if options.HistoryDirectory != "" {
		operation.Status = history.StatusComplete
		if result.FailedCandidates > 0 || result.SkippedCandidates > 0 {
			operation.Status = history.StatusFailed
		}
		if err := store.Save(operation); err != nil {
			logger.Error("cleanup history final update failed", "operation_id", operation.ID)
		}
	}

	logger.Info("clean completed",
		"candidates", result.Candidates,
		"deleted", result.DeletedCandidates,
		"deleted_bytes", result.DeletedBytes,
		"skipped", result.SkippedCandidates,
		"failed", result.FailedCandidates,
	)
	return result, nil
}

func recheckProcessActivity(ctx context.Context, adapter process.Adapter, projectRoot, scanRoot string, bytes int64) *CleanIssue {
	if err := ctx.Err(); err != nil {
		return &CleanIssue{Status: "skipped", Reason: "cleanup canceled before process activity could be verified", Bytes: bytes}
	}
	if !pathWithinRoot(projectRoot, scanRoot) {
		return &CleanIssue{Status: "skipped", Reason: "project process activity could not be verified; candidate kept", Bytes: bytes}
	}
	evidence, err := adapter.Inspect(ctx, projectRoot)
	if err != nil {
		return &CleanIssue{Status: "skipped", Reason: "project process activity could not be verified; candidate kept", Bytes: bytes}
	}
	if err := ctx.Err(); err != nil {
		return &CleanIssue{Status: "skipped", Reason: "cleanup canceled before process activity could be verified", Bytes: bytes}
	}
	evidence = evidence.Normalize()
	if evidence.State != process.StateInactive {
		reason := "project process activity could not be verified; candidate kept"
		if evidence.State == process.StateActive {
			reason = "active project process detected; candidate kept"
		}
		return &CleanIssue{Status: "skipped", Reason: reason, Bytes: bytes}
	}
	return nil
}

// quarantineAndDelete atomically detaches a candidate from its public path by
// renaming it into a private sibling directory. Identity and contents are
// checked again after the rename; changed data is left recoverable instead of
// being recursively deleted.
func quarantineAndDelete(item verifiedCandidate, operations cleanOperations) (bool, *CleanIssue) {
	if item.catalog.Version == 0 {
		item.catalog = BuiltInRuleCatalog()
	}
	return quarantineAndDeleteWithContext(context.Background(), item, operations)
}

func quarantineAndDeleteWithContext(ctx context.Context, item verifiedCandidate, operations cleanOperations) (bool, *CleanIssue) {
	actualBytes, currentInfo, issue := verifyCandidateAtRoot(ctx, item.candidate, item.root, item.catalog, item.profile, item.policySnapshot)
	if issue != nil {
		return false, issue
	}
	if !os.SameFile(item.info, currentInfo) {
		return false, &CleanIssue{
			Status: "skipped",
			Reason: "path identity changed since preflight",
			Bytes:  item.actualBytes,
		}
	}
	if actualBytes != item.actualBytes {
		return false, &CleanIssue{
			Status: "skipped",
			Reason: "path contents changed since preflight",
			Bytes:  item.actualBytes,
		}
	}

	parent := filepath.Dir(filepath.Clean(item.candidate.Path))
	quarantineDir, err := operations.mkdirTemp(parent, ".reclaimit-quarantine-")
	if err != nil {
		return false, &CleanIssue{Status: "failed", Reason: fmt.Sprintf("create quarantine: %v", err), Bytes: item.actualBytes}
	}
	quarantinePath := filepath.Join(quarantineDir, "candidate")
	if issue := validateCandidateScope(Candidate{Path: quarantinePath}, item.root); issue != nil {
		return false, &CleanIssue{Status: "failed", Reason: "unsafe quarantine path: " + issue.Reason, Bytes: item.actualBytes, QuarantinePath: quarantinePath}
	}
	if item.recordState != nil {
		if err := item.recordState(history.StatusPrepared, quarantinePath, ""); err != nil {
			_ = operations.remove(quarantineDir)
			return false, &CleanIssue{Status: "failed", Reason: "cleanup history write failed before quarantine", Bytes: item.actualBytes}
		}
	}
	// Repeat admission immediately before detaching the candidate. A marker,
	// Git index, ignore rule, or ancestor may have changed since preflight.
	if err := ctx.Err(); err != nil {
		if cleanupErr := operations.remove(quarantineDir); cleanupErr != nil {
			return false, &CleanIssue{Status: "failed", Reason: fmt.Sprintf("%v; empty quarantine cleanup: %v", err, cleanupErr), Bytes: item.actualBytes, QuarantinePath: quarantinePath}
		}
		return false, &CleanIssue{Status: "skipped", Reason: err.Error(), Bytes: item.actualBytes}
	}
	if _, _, issue := verifyCandidateAtRoot(ctx, item.candidate, item.root, item.catalog, item.profile, item.policySnapshot); issue != nil {
		if cleanupErr := operations.remove(quarantineDir); cleanupErr != nil {
			issue.Reason += fmt.Sprintf("; empty quarantine cleanup: %v", cleanupErr)
		}
		return false, issue
	}
	adapter := item.processAdapter
	if adapter == nil {
		adapter = process.NewAdapter()
	}
	projectRoot := item.processRoot
	if projectRoot == "" {
		projectRoot = item.candidate.Group
	}
	if projectRoot == "" {
		projectRoot = item.root
	}
	if processIssue := recheckProcessActivity(ctx, adapter, projectRoot, item.root, item.candidate.Bytes); processIssue != nil {
		if cleanupErr := operations.remove(quarantineDir); cleanupErr != nil {
			processIssue.Reason += fmt.Sprintf("; empty quarantine cleanup: %v", cleanupErr)
		}
		return false, processIssue
	}
	if err := ctx.Err(); err != nil {
		if cleanupErr := operations.remove(quarantineDir); cleanupErr != nil {
			return false, &CleanIssue{Status: "skipped", Reason: fmt.Sprintf("%v; empty quarantine cleanup: %v", err, cleanupErr), Bytes: item.actualBytes, QuarantinePath: quarantinePath}
		}
		return false, &CleanIssue{Status: "skipped", Reason: err.Error(), Bytes: item.actualBytes}
	}
	if err := operations.rename(item.candidate.Path, quarantinePath); err != nil {
		reason := fmt.Sprintf("quarantine rename: %v", err)
		if cleanupErr := operations.remove(quarantineDir); cleanupErr != nil {
			reason += fmt.Sprintf("; empty quarantine cleanup: %v", cleanupErr)
		}
		return false, &CleanIssue{Status: "failed", Reason: reason, Bytes: item.actualBytes}
	}
	if item.recordState != nil {
		if err := item.recordState(history.StatusQuarantined, quarantinePath, ""); err != nil {
			return false, &CleanIssue{Status: "failed", Reason: "cleanup history update failed after quarantine; data was preserved", Bytes: item.actualBytes, QuarantinePath: quarantinePath}
		}
	}

	quarantinedInfo, err := operations.lstat(quarantinePath)
	if err != nil {
		return false, quarantinedIssue(quarantinePath, item.actualBytes, "inspect quarantined candidate", err)
	}
	if !os.SameFile(currentInfo, quarantinedInfo) {
		return false, &CleanIssue{
			Status:         "failed",
			Reason:         "candidate identity changed during quarantine; data was not deleted",
			Bytes:          item.actualBytes,
			QuarantinePath: quarantinePath,
		}
	}
	if issue := validateCandidateScope(item.candidate, item.root); issue != nil {
		return false, &CleanIssue{Status: "failed", Reason: "candidate parent changed during quarantine; data was not deleted", Bytes: item.actualBytes, QuarantinePath: quarantinePath}
	}

	quarantinedCandidate := item.candidate
	quarantinedCandidate.Path = quarantinePath
	quarantinedBytes, _, changed := verifyCandidate(quarantinedCandidate)
	if changed != nil || quarantinedBytes != item.actualBytes {
		reason := "candidate contents changed during quarantine; data was not deleted"
		if changed != nil {
			reason += ": " + changed.Reason
		}
		return false, &CleanIssue{
			Status:         "failed",
			Reason:         reason,
			Bytes:          item.actualBytes,
			QuarantinePath: quarantinePath,
		}
	}
	if issue := validateCandidateScope(quarantinedCandidate, item.root); issue != nil {
		return false, &CleanIssue{Status: "failed", Reason: "unsafe quarantine path before deletion: " + issue.Reason, Bytes: item.actualBytes, QuarantinePath: quarantinePath}
	}

	if err := operations.removeAll(quarantinePath); err != nil {
		return false, quarantinedIssue(quarantinePath, item.actualBytes, "delete quarantined candidate", err)
	}
	if _, err := operations.lstat(quarantinePath); err == nil {
		return false, quarantinedIssue(quarantinePath, item.actualBytes, "verify quarantined deletion", errors.New("path still exists"))
	} else if !os.IsNotExist(err) {
		return false, quarantinedIssue(quarantinePath, item.actualBytes, "verify quarantined deletion", err)
	}

	if err := operations.remove(quarantineDir); err != nil {
		return true, &CleanIssue{
			Status:         "warning",
			Reason:         fmt.Sprintf("candidate deleted but empty quarantine cleanup failed: %v", err),
			Bytes:          item.actualBytes,
			QuarantinePath: quarantineDir,
		}
	}
	return true, nil
}

func quarantinedIssue(path string, bytes int64, action string, err error) *CleanIssue {
	return &CleanIssue{
		Status:         "failed",
		Reason:         fmt.Sprintf("%s: %v; data may remain recoverable at quarantine path", action, err),
		Bytes:          bytes,
		QuarantinePath: path,
	}
}

func startHistory(options CleanOptions, result CleanResult, candidates []Candidate, verified []verifiedCandidate) (history.Store, history.Operation, error) {
	root := options.Root
	if root == "" {
		if len(candidates) > 0 {
			root = candidates[0].root
		}
	}
	if root == "" {
		return history.Store{}, history.Operation{}, errors.New("cleanup history requires a verified root")
	}
	operation, err := history.NewOperation(root, options.PlanID, "cli", time.Now().UTC())
	if err != nil {
		return history.Store{}, history.Operation{}, err
	}
	if operation.PlanID == "" {
		operation.PlanID = operation.ID
	}
	for index, candidate := range candidates {
		item := history.Item{ID: fmt.Sprintf("item-%d", index+1), Path: candidate.Path, Status: history.StatusPending, Bytes: candidate.Bytes}
		for _, verifiedItem := range verified {
			if verifiedItem.candidate.Path == candidate.Path {
				item.Bytes = verifiedItem.actualBytes
				item.Measured = true
				break
			}
		}
		for _, issue := range result.Issues {
			if issue.Path == candidate.Path {
				item.Status = issue.Status
				item.Error = issue.Reason
				break
			}
		}
		operation.Items = append(operation.Items, item)
	}
	store := history.Store{Directory: options.HistoryDirectory}
	if err := store.Save(operation); err != nil {
		return history.Store{}, history.Operation{}, fmt.Errorf("persist cleanup history before mutation: %w", err)
	}
	return store, operation, nil
}

func historyItemIndex(items []history.Item, path string) int {
	for index, item := range items {
		if item.Path == path {
			return index
		}
	}
	return -1
}

func (result *CleanResult) addIssue(candidate Candidate, issue CleanIssue) {
	if issue.Bytes == 0 {
		issue.Bytes = candidate.Bytes
	}
	issue.Path = candidate.Path
	result.Issues = append(result.Issues, issue)
	switch issue.Status {
	case "skipped":
		result.SkippedCandidates++
		result.SkippedBytes += issue.Bytes
	case "failed":
		result.FailedCandidates++
		result.FailedBytes += issue.Bytes
	}
}

func verifyCandidate(candidate Candidate) (int64, os.FileInfo, *CleanIssue) {
	if issue := validateCandidateScope(candidate, ""); issue != nil {
		return 0, nil, issue
	}
	return verifyCandidateContents(candidate)
}

func verifyCandidateAtRoot(ctx context.Context, candidate Candidate, root string, catalog RuleCatalog, profile PolicyProfile, policySnapshot string) (int64, os.FileInfo, *CleanIssue) {
	if candidate.ProjectOverride != OverrideNone {
		return 0, nil, &CleanIssue{Status: "skipped", Reason: "project policy requires keep or review", Bytes: candidate.Bytes}
	}
	if issue := validateCandidateScope(candidate, root); issue != nil {
		return 0, nil, issue
	}
	if err := ctx.Err(); err != nil {
		return 0, nil, &CleanIssue{Status: "skipped", Reason: err.Error(), Bytes: candidate.Bytes}
	}
	rule, ruleExists := ruleByID(catalog, candidate.CategoryKey)
	if candidate.policyVersion != 0 && (candidate.policyVersion != PolicyVersion || candidate.policySnapshot != policySnapshot || !ruleExists || candidate.policy != fingerprintCandidatePolicySnapshot(policySnapshot, rule)) {
		return 0, nil, &CleanIssue{Status: "skipped", Reason: "policy changed since selection", Bytes: candidate.Bytes}
	}
	if candidate.policyVersion == 0 && isCustomRuleID(candidate.CategoryKey) && (isProtectedUserDataPath(candidate.Path) || !ruleExists || candidate.policy == "" || candidate.policy != ruleFingerprint(rule)) {
		return 0, nil, &CleanIssue{Status: "skipped", Reason: "custom rule policy changed since selection", Bytes: candidate.Bytes}
	}
	if root != "" && ruleExists && ruleNeedsEvidence(rule.Evidence) && !hasCategoryEvidenceInCatalog(ctx, candidate.Path, candidate.CategoryKey, root, catalog) {
		return 0, nil, &CleanIssue{Status: "skipped", Reason: "project or Git evidence changed since selection", Bytes: candidate.Bytes}
	}
	return verifyCandidateContents(candidate)
}

func validateCandidateScope(candidate Candidate, root string) *CleanIssue {
	cleanedPath := filepath.Clean(candidate.Path)
	if candidate.Path == "" || cleanedPath == "." || filepath.Dir(cleanedPath) == cleanedPath {
		return &CleanIssue{Status: "skipped", Reason: "filesystem roots and empty paths are protected", Bytes: candidate.Bytes}
	}
	absolutePath, err := canonicalPath(candidate.Path)
	if err != nil {
		return &CleanIssue{Status: "failed", Reason: fmt.Sprintf("resolve candidate path: %v", err), Bytes: candidate.Bytes}
	}
	if hasProtectedMetadataComponent(absolutePath) {
		return &CleanIssue{Status: "skipped", Reason: "repository metadata paths are protected", Bytes: candidate.Bytes}
	}
	if root == "" {
		return nil
	}
	if absolutePath == root || !pathWithinRoot(absolutePath, root) {
		return &CleanIssue{Status: "skipped", Reason: "candidate is outside or equal to the scan root", Bytes: candidate.Bytes}
	}
	if info, err := os.Lstat(absolutePath); err == nil {
		reparse, err := isReparsePoint(absolutePath)
		if err != nil {
			return &CleanIssue{Status: "failed", Reason: fmt.Sprintf("inspect candidate path %q: %v", absolutePath, err), Bytes: candidate.Bytes}
		}
		if info.Mode()&os.ModeSymlink != 0 || reparse {
			return &CleanIssue{Status: "skipped", Reason: "symbolic links and reparse points are not cleanup candidates", Bytes: candidate.Bytes}
		}
	} else if !os.IsNotExist(err) {
		return &CleanIssue{Status: "failed", Reason: fmt.Sprintf("inspect candidate path %q: %v", absolutePath, err), Bytes: candidate.Bytes}
	}
	for directory := filepath.Dir(absolutePath); ; directory = filepath.Dir(directory) {
		info, err := os.Lstat(directory)
		if err != nil {
			return &CleanIssue{Status: "failed", Reason: fmt.Sprintf("inspect candidate parent %q: %v", directory, err), Bytes: candidate.Bytes}
		}
		reparse, err := isReparsePoint(directory)
		if err != nil {
			return &CleanIssue{Status: "failed", Reason: fmt.Sprintf("inspect candidate parent %q: %v", directory, err), Bytes: candidate.Bytes}
		}
		if info.Mode()&os.ModeSymlink != 0 || reparse {
			return &CleanIssue{Status: "skipped", Reason: "symbolic link or reparse-point parent is protected", Bytes: candidate.Bytes}
		}
		if directory == root {
			break
		}
		if filepath.Dir(directory) == directory {
			return &CleanIssue{Status: "skipped", Reason: "candidate parent chain does not reach the scan root", Bytes: candidate.Bytes}
		}
	}
	return nil
}

func hasProtectedMetadataComponent(path string) bool {
	for _, component := range strings.Split(filepath.Clean(path), string(os.PathSeparator)) {
		switch strings.ToLower(component) {
		case ".git", ".hg", ".svn":
			return true
		}
	}
	return false
}

func verifyCandidateContents(candidate Candidate) (int64, os.FileInfo, *CleanIssue) {
	info, err := os.Lstat(candidate.Path)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, nil, &CleanIssue{Status: "skipped", Reason: "path no longer exists", Bytes: candidate.Bytes}
		}
		return 0, nil, &CleanIssue{Status: "failed", Reason: fmt.Sprintf("stat: %v", err), Bytes: candidate.Bytes}
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return 0, nil, &CleanIssue{Status: "skipped", Reason: "symbolic links are not cleanup candidates", Bytes: candidate.Bytes}
	}
	if !info.IsDir() && !info.Mode().IsRegular() {
		return 0, nil, &CleanIssue{Status: "skipped", Reason: "special files are not cleanup candidates", Bytes: candidate.Bytes}
	}
	if info.IsDir() != candidate.IsDir {
		return 0, nil, &CleanIssue{
			Status: "skipped",
			Reason: "path type changed since scan",
			Bytes:  candidate.Bytes,
		}
	}

	actualBytes, latestModified, err := pathUsage(candidate.Path, info)
	if err != nil {
		return 0, nil, &CleanIssue{
			Status: "failed",
			Reason: fmt.Sprintf("measure: %v", err),
			Bytes:  candidate.Bytes,
		}
	}
	if actualBytes != candidate.Bytes {
		return 0, nil, &CleanIssue{
			Status: "skipped",
			Reason: fmt.Sprintf("size changed since scan: expected %d, found %d", candidate.Bytes, actualBytes),
			Bytes:  candidate.Bytes,
		}
	}
	if !candidate.ModifiedAt.IsZero() && !latestModified.Equal(candidate.ModifiedAt) {
		return 0, nil, &CleanIssue{
			Status: "skipped",
			Reason: "modified since scan",
			Bytes:  candidate.Bytes,
		}
	}
	return actualBytes, info, nil
}

func pathUsage(path string, info os.FileInfo) (int64, time.Time, error) {
	if !info.IsDir() {
		if !info.Mode().IsRegular() {
			return 0, time.Time{}, nil
		}
		return info.Size(), info.ModTime(), nil
	}

	total := int64(0)
	latest := info.ModTime()
	entries, err := os.ReadDir(path)
	if err != nil {
		return 0, time.Time{}, err
	}
	for _, entry := range entries {
		childPath := filepath.Join(path, entry.Name())
		childInfo, err := os.Lstat(childPath)
		if err != nil {
			return 0, time.Time{}, err
		}
		if childInfo.Mode()&os.ModeSymlink != 0 {
			continue
		}
		childBytes, childModified, err := pathUsage(childPath, childInfo)
		if err != nil {
			return 0, time.Time{}, err
		}
		total += childBytes
		if childModified.After(latest) {
			latest = childModified
		}
	}
	return total, latest, nil
}

func collapseNestedCandidates(candidates []Candidate) []Candidate {
	normalized := append([]Candidate(nil), candidates...)
	sort.SliceStable(normalized, func(i, j int) bool {
		iDepth := pathDepth(normalized[i].Path)
		jDepth := pathDepth(normalized[j].Path)
		if iDepth != jDepth {
			return iDepth < jDepth
		}
		return normalized[i].Path < normalized[j].Path
	})

	selected := make([]Candidate, 0, len(normalized))
	for _, candidate := range normalized {
		if candidate.Path == "" {
			selected = append(selected, candidate)
			continue
		}
		nested := false
		for _, parent := range selected {
			if isDescendant(candidate.Path, parent.Path) {
				nested = true
				break
			}
		}
		if !nested {
			selected = append(selected, candidate)
		}
	}
	return selected
}

func isDescendant(path, parent string) bool {
	relative, err := filepath.Rel(filepath.Clean(parent), filepath.Clean(path))
	if err != nil || relative == "." || relative == ".." {
		return false
	}
	return !strings.HasPrefix(relative, ".."+string(os.PathSeparator))
}

func pathDepth(path string) int {
	cleaned := filepath.Clean(path)
	if cleaned == "." || cleaned == string(filepath.Separator) {
		return 0
	}
	return strings.Count(cleaned, string(filepath.Separator))
}

// filesystemUsage is implemented per-OS in filesystem_*.go
