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
	"sync"
	"sync/atomic"
	"time"

	"github.com/svg153/reclaimit/internal/filesystem"
	"github.com/svg153/reclaimit/internal/process"
)

const defaultWorkers = 8

// ErrTraversalBudgetExceeded is returned when MaxEntries prevents a complete scan.
var ErrTraversalBudgetExceeded = errors.New("traversal entry budget exceeded")

// TraversalBudgetError reports bounded work completed before the scan was stopped.
type TraversalBudgetError struct {
	Limit            int64
	EntriesRead      int64
	EntriesQueued    int64
	EntriesInspected int64
}

func (e *TraversalBudgetError) Error() string {
	return fmt.Sprintf("%v (limit %d)", ErrTraversalBudgetExceeded, e.Limit)
}

func (e *TraversalBudgetError) Unwrap() error { return ErrTraversalBudgetExceeded }

type directoryReader interface {
	ReadDir(int) ([]os.DirEntry, error)
	Close() error
}

const directoryReadChunk = 64

// AnalyzeOptions are scanner-specific options independent from CLI routing.
// MaxDepth is the maximum traversal depth below Root; zero means unlimited.
// Workers controls the traversal-wide worker pool.
// MaxEntries caps discovered entries; zero means unlimited.
type AnalyzeOptions struct {
	Root              string
	Catalog           RuleCatalog
	GroupMode         string
	GroupDepth        int
	TopFiles          int
	TopGroups         int
	TopEntries        int
	MinCandidateSize  int64
	MaxDepth          int
	Workers           int
	MaxEntries        int64
	OlderThan         time.Duration
	InactiveProjects  time.Duration
	TargetPlanning    bool
	RiskProfile       string
	ProjectPolicyFile string
	ProcessAdapter    process.Adapter
	IncludeCategories []string
	ExcludeCategories []string
	ExcludeGroups     []string
	ExcludePaths      []string
}

type scanSummary struct {
	bytes      int64
	modifiedAt time.Time
}

type projectActivity struct {
	path           string
	hasMarker      bool
	latestActivity time.Time
	generatedBytes int64
	generatedCount int
	activityState  process.State
}

type scanChildResult struct {
	path    string
	summary scanSummary
}

type scanTask struct {
	id             int
	parentID       int
	path           string
	inCandidateDir bool
	depth          int
}

type scanInspection struct {
	task            scanTask
	summary         scanSummary
	entries         []os.DirEntry
	dirCategory     Category
	dirIsCandidate  bool
	nextInCandidate bool
	isDirectory     bool
	err             error
}

type directoryState struct {
	task           scanTask
	summary        scanSummary
	remaining      int
	dirCategory    Category
	dirIsCandidate bool
}

type scanOperations struct {
	lstat   func(string) (os.FileInfo, error)
	openDir func(string) (directoryReader, error)
}

var defaultScanOperations = scanOperations{
	lstat: os.Lstat,
	openDir: func(path string) (directoryReader, error) {
		return os.Open(path)
	},
}

func AnalyzeWithOptions(command string, opts AnalyzeOptions, logger *slog.Logger) (Report, error) {
	return AnalyzeWithContext(context.Background(), command, opts, logger)
}

// AnalyzeWithContext runs a scan with traversal-wide cancellation. At most
// opts.Workers filesystem entries are inspected concurrently.
func AnalyzeWithContext(ctx context.Context, command string, opts AnalyzeOptions, logger *slog.Logger) (Report, error) {
	if err := ctx.Err(); err != nil {
		return Report{}, err
	}
	if opts.Catalog.Version == 0 {
		opts.Catalog = BuiltInRuleCatalog()
	}
	if err := validateCategoryFiltersForCatalog(opts.IncludeCategories, opts.ExcludeCategories, opts.Catalog); err != nil {
		return Report{}, err
	}
	if err := validateRiskProfile(opts.RiskProfile); err != nil {
		return Report{}, err
	}
	if opts.MinCandidateSize < 0 {
		return Report{}, fmt.Errorf("minimum candidate size must be >= 0")
	}
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	if opts.MaxDepth < 0 {
		return Report{}, fmt.Errorf("max depth must be >= 0")
	}
	if opts.MaxEntries < 0 {
		return Report{}, fmt.Errorf("max entries must be >= 0")
	}
	if opts.Workers <= 0 {
		opts.Workers = defaultWorkers
	}

	rootInfo, err := os.Lstat(opts.Root)
	if err != nil {
		return Report{}, err
	}
	if !rootInfo.IsDir() {
		return Report{}, fmt.Errorf("%s is not a directory", opts.Root)
	}

	started := time.Now()
	projectPolicy := ProjectPolicy{Overrides: map[string]ProjectOverride{}}
	if opts.ProjectPolicyFile != "" {
		projectPolicy, err = LoadProjectPolicy(opts.ProjectPolicyFile, opts.Root)
		if err != nil {
			return Report{}, err
		}
	}
	policyFingerprint := PolicyFingerprintWithProject(legacyProfile(opts.RiskProfile), projectPolicy.Fingerprint)
	report := Report{
		Command:            command,
		Root:               opts.Root,
		RuleCatalogVersion: RuleCatalogVersion,
		PolicyVersion:      PolicyVersion,
		PolicyFingerprint:  policyFingerprint,
	}
	filesystemBytes, freeBytes, availableBytes := filesystem.FilesystemUsage(opts.Root)
	report.FilesystemBytes = filesystemBytes
	report.FreeBytes = freeBytes
	report.AvailableBytes = availableBytes

	sc := &scanContext{
		opts:           opts,
		report:         &report,
		candidateByKey: make(map[string]int),
		groupCache:     map[string]string{},
		includeSet:     ListToSet(opts.IncludeCategories),
		excludeSet:     ListToSet(opts.ExcludeCategories),
		logger:         logger,
		operations:     defaultScanOperations,
		projects:       make(map[string]*projectActivity),
		projectPolicy:  projectPolicy,
	}

	entries, err := sc.readDir(ctx, opts.Root)
	if err != nil {
		return Report{}, err
	}

	logger.Debug("scan started", "root", opts.Root, "entries", len(entries), "workers", opts.Workers, "max_depth", opts.MaxDepth)
	rootResults, err := sc.scanTree(ctx, opts.Root, entries)
	if err != nil {
		return Report{}, err
	}
	for _, result := range rootResults {
		report.TotalBytes += result.summary.bytes
		if result.summary.bytes > 0 {
			sc.mu.Lock()
			report.TopEntries = PushTop(report.TopEntries, PathSize{Path: result.path, Bytes: result.summary.bytes}, opts.TopEntries)
			sc.mu.Unlock()
		}
	}

	SortPathSizes(report.TopEntries)
	if len(report.TopEntries) > opts.TopEntries {
		report.TopEntries = report.TopEntries[:opts.TopEntries]
	}
	SortPathSizes(report.TopFiles)
	if len(report.TopFiles) > opts.TopFiles {
		report.TopFiles = report.TopFiles[:opts.TopFiles]
	}

	if opts.OlderThan > 0 {
		FilterCandidatesByAge(&report, opts.OlderThan, time.Now().UTC())
	}
	if opts.InactiveProjects > 0 || opts.TargetPlanning {
		if opts.ProcessAdapter == nil {
			opts.ProcessAdapter = process.NewAdapter()
			sc.opts.ProcessAdapter = opts.ProcessAdapter
		}
		if err := sc.inspectProjectActivity(ctx); err != nil {
			return Report{}, err
		}
		if opts.InactiveProjects > 0 {
			report.InactiveProjects = sc.inactiveProjects(time.Now().UTC().Add(-opts.InactiveProjects))
		}
	}
	SortCandidates(report.Candidates)
	report.CandidateBytes = SumCandidateBytes(report.Candidates)
	report.CategorySummaries = SummarizeCategories(report.Candidates)
	report.GroupSummaries = SummarizeGroups(report.Candidates, opts.TopGroups)
	ApplySelection(&report, opts.ExcludeGroups, opts.ExcludePaths)
	report.SelectedGroupSummaries = SummarizeGroups(report.SelectedCandidates, opts.TopGroups)
	report.EntriesScanned = sc.entriesScanned.Load()
	report.EntriesSkipped = sc.entriesSkipped.Load()
	report.TruncatedDirectories = sc.truncatedDirectories.Load()
	report.MaxDepthReached = int(sc.maxDepthReached.Load())
	logger.Info("scan completed",
		"candidates", len(report.Candidates),
		"reclaimable_bytes", report.CandidateBytes,
		"selected", len(report.SelectedCandidates),
		"selected_bytes", report.SelectedBytes,
		"entries_scanned", report.EntriesScanned,
		"entries_skipped", report.EntriesSkipped,
		"truncated_directories", report.TruncatedDirectories,
		"max_depth_reached", report.MaxDepthReached,
		"duration_ms", time.Since(started).Milliseconds(),
	)
	return report, nil
}

// scanContext carries the per-invocation state for a filesystem walk.
type scanContext struct {
	opts           AnalyzeOptions
	report         *Report
	candidateByKey map[string]int
	groupCache     map[string]string
	includeSet     map[string]struct{}
	excludeSet     map[string]struct{}
	logger         *slog.Logger
	operations     scanOperations
	projects       map[string]*projectActivity
	projectPolicy  ProjectPolicy

	mu                   sync.Mutex
	budgetMu             sync.Mutex
	budgetExceeded       bool
	entriesRead          atomic.Int64
	entriesQueued        atomic.Int64
	entriesInspected     atomic.Int64
	entriesScanned       atomic.Int64
	entriesSkipped       atomic.Int64
	truncatedDirectories atomic.Int64
	maxDepthReached      atomic.Int64
}

func (sc *scanContext) readDir(ctx context.Context, path string) (entries []os.DirEntry, err error) {
	if sc.opts.MaxEntries > 0 {
		sc.budgetMu.Lock()
		defer sc.budgetMu.Unlock()
		if sc.budgetExceeded {
			return nil, sc.traversalBudgetError()
		}
	}
	reader, err := sc.operations.openDir(path)
	if err != nil {
		return nil, err
	}
	defer func() {
		if closeErr := reader.Close(); err == nil && closeErr != nil {
			err = closeErr
		}
	}()
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		chunkSize := directoryReadChunk
		remaining := int64(0)
		if sc.opts.MaxEntries > 0 {
			remaining = sc.opts.MaxEntries - sc.entriesRead.Load()
			if remaining < 0 {
				remaining = 0
			}
			if remaining < int64(chunkSize) {
				chunkSize = int(remaining + 1)
			}
		}
		chunk, readErr := reader.ReadDir(chunkSize)
		sc.entriesRead.Add(int64(len(chunk)))
		if sc.opts.MaxEntries > 0 && int64(len(chunk)) > remaining {
			sc.budgetExceeded = true
			return nil, sc.traversalBudgetError()
		}
		entries = append(entries, chunk...)
		if errors.Is(readErr, io.EOF) {
			return entries, nil
		}
		if readErr != nil {
			return nil, readErr
		}
		if len(chunk) == 0 {
			return nil, fmt.Errorf("directory read returned no entries without EOF")
		}
	}
}

func (sc *scanContext) traversalBudgetError() *TraversalBudgetError {
	return &TraversalBudgetError{
		Limit:            sc.opts.MaxEntries,
		EntriesRead:      sc.entriesRead.Load(),
		EntriesQueued:    sc.entriesQueued.Load(),
		EntriesInspected: sc.entriesInspected.Load(),
	}
}

func (sc *scanContext) scanTree(ctx context.Context, parent string, entries []os.DirEntry) ([]scanChildResult, error) {
	if len(entries) == 0 {
		return nil, nil
	}
	workerCount := sc.opts.Workers
	if workerCount <= 0 {
		workerCount = defaultWorkers
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	jobs := make(chan scanTask)
	results := make(chan scanInspection, workerCount)
	var wg sync.WaitGroup
	for i := 0; i < workerCount; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-ctx.Done():
					return
				case task, ok := <-jobs:
					if !ok {
						return
					}
					inspection := sc.inspect(ctx, task)
					select {
					case results <- inspection:
					case <-ctx.Done():
						return
					}
				}
			}
		}()
	}

	nextID := 0
	queue := make([]scanTask, 0, len(entries))
	for _, entry := range entries {
		queue = append(queue, scanTask{
			id:       nextID,
			parentID: -1,
			path:     filepath.Join(parent, entry.Name()),
			depth:    1,
		})
		nextID++
		sc.entriesQueued.Add(1)
	}

	states := make(map[int]*directoryState)
	collected := make([]scanChildResult, 0, len(entries))

	finalizeDirectory := func(state *directoryState) {
		if state.dirIsCandidate && (!state.task.inCandidateDir || len(state.dirCategory.DirectoryPaths) > 0) &&
			hasCategoryEvidenceInCatalog(ctx, state.task.path, state.dirCategory.Key, sc.opts.Root, sc.opts.Catalog) &&
			(!isCustomRuleID(state.dirCategory.Key) || !isProtectedUserDataPath(state.task.path)) &&
			IncludeCandidate(state.dirCategory, sc.includeSet, sc.excludeSet, sc.opts.RiskProfile) && state.summary.bytes >= sc.opts.MinCandidateSize {
			sc.addCandidate(Candidate{
				root:        sc.opts.Root,
				Category:    state.dirCategory.Display,
				CategoryKey: state.dirCategory.Key,
				Path:        state.task.path,
				Group:       sc.groupFor(state.task.path),
				Bytes:       state.summary.bytes,
				Description: state.dirCategory.Description,
				SafetyNote:  state.dirCategory.SafetyNote,
				RiskLevel:   state.dirCategory.RiskLevel,
				ModifiedAt:  state.summary.modifiedAt,
				IsDir:       true,
			})
		}
	}

	complete := func(parentID int, path string, summary scanSummary) {
		for parentID >= 0 {
			state := states[parentID]
			state.summary.bytes += summary.bytes
			if summary.modifiedAt.After(state.summary.modifiedAt) {
				state.summary.modifiedAt = summary.modifiedAt
			}
			state.remaining--
			if state.remaining > 0 {
				return
			}
			finalizeDirectory(state)
			delete(states, parentID)
			path = state.task.path
			summary = state.summary
			parentID = state.task.parentID
		}
		collected = append(collected, scanChildResult{path: path, summary: summary})
	}

	stopWorkers := func() {
		close(jobs)
		wg.Wait()
	}

	for len(collected) < len(entries) {
		var jobsOut chan<- scanTask
		var next scanTask
		if len(queue) > 0 {
			jobsOut = jobs
			next = queue[0]
		}
		select {
		case <-ctx.Done():
			cancel()
			stopWorkers()
			return nil, ctx.Err()
		case jobsOut <- next:
			queue = queue[1:]
		case inspection := <-results:
			if inspection.err != nil {
				if errors.Is(inspection.err, ErrTraversalBudgetExceeded) {
					cancel()
					stopWorkers()
					return nil, inspection.err
				}
				sc.skip(inspection.task.path, inspection.err)
				complete(inspection.task.parentID, inspection.task.path, scanSummary{})
				continue
			}
			if !inspection.isDirectory {
				complete(inspection.task.parentID, inspection.task.path, inspection.summary)
				continue
			}

			state := &directoryState{
				task:           inspection.task,
				summary:        inspection.summary,
				remaining:      len(inspection.entries),
				dirCategory:    inspection.dirCategory,
				dirIsCandidate: inspection.dirIsCandidate,
			}
			if state.remaining == 0 {
				finalizeDirectory(state)
				complete(state.task.parentID, state.task.path, state.summary)
				continue
			}
			states[state.task.id] = state
			for _, entry := range inspection.entries {
				queue = append(queue, scanTask{
					id:             nextID,
					parentID:       state.task.id,
					path:           filepath.Join(state.task.path, entry.Name()),
					inCandidateDir: inspection.nextInCandidate,
					depth:          state.task.depth + 1,
				})
				nextID++
				sc.entriesQueued.Add(1)
			}
		}
	}

	stopWorkers()
	return collected, nil
}

func (sc *scanContext) inspect(ctx context.Context, task scanTask) scanInspection {
	inspection := scanInspection{task: task}
	sc.entriesInspected.Add(1)
	info, err := sc.operations.lstat(task.path)
	if err != nil {
		inspection.err = err
		return inspection
	}
	sc.entriesScanned.Add(1)
	sc.updateMaxDepth(task.depth)
	if info.Mode()&os.ModeSymlink != 0 {
		sc.logger.Debug("skipping symlink", "path", task.path)
		return inspection
	}
	if info.IsDir() && sc.opts.MaxDepth > 0 && task.depth >= sc.opts.MaxDepth {
		sc.truncatedDirectories.Add(1)
		inspection.summary.modifiedAt = info.ModTime()
		return inspection
	}
	if info.IsDir() {
		inspection.isDirectory = true
		inspection.summary.modifiedAt = info.ModTime()
		inspection.dirCategory, inspection.dirIsCandidate = MatchDirectoryWithEvidence(task.path, sc.opts.Root, sc.opts.Catalog)
		inspection.nextInCandidate = task.inCandidateDir || inspection.dirIsCandidate
		inspection.entries, inspection.err = sc.readDir(ctx, task.path)
		if filepath.Base(task.path) == ".git" {
			sc.recordProjectMarker(filepath.Dir(task.path), info.ModTime())
		}
		return inspection
	}
	if !info.Mode().IsRegular() {
		return inspection
	}
	inspection.summary = sc.scanFile(ctx, task.path, info, task.inCandidateDir)
	return inspection
}

func (sc *scanContext) scanFile(ctx context.Context, path string, info os.FileInfo, inCandidateDir bool) scanSummary {
	size := info.Size()
	sc.mu.Lock()
	sc.report.TopFiles = PushTop(sc.report.TopFiles, PathSize{Path: path, Bytes: size}, sc.opts.TopFiles)
	sc.mu.Unlock()

	fileCategory, fileIsCandidate := MatchFileForCatalog(path, sc.opts.Catalog)
	customFileEvidence := true
	if fileIsCandidate && isCustomRuleID(fileCategory.Key) {
		customFileEvidence = hasCategoryEvidenceInCatalog(ctx, path, fileCategory.Key, sc.opts.Root, sc.opts.Catalog) && !isProtectedUserDataPath(path)
	}
	if fileIsCandidate && customFileEvidence && !inCandidateDir && IncludeCandidate(fileCategory, sc.includeSet, sc.excludeSet, sc.opts.RiskProfile) && size >= sc.opts.MinCandidateSize {
		sc.addCandidate(Candidate{
			root:        sc.opts.Root,
			Category:    fileCategory.Display,
			CategoryKey: fileCategory.Key,
			Path:        path,
			Group:       sc.groupFor(path),
			Bytes:       size,
			Description: fileCategory.Description,
			SafetyNote:  fileCategory.SafetyNote,
			RiskLevel:   fileCategory.RiskLevel,
			ModifiedAt:  info.ModTime(),
			IsDir:       false,
		})
	}
	if !inCandidateDir && !isVCSMetadataPath(path) {
		group := sc.groupFor(path)
		if isProjectMarker(filepath.Base(path)) || isProjectSource(path) {
			sc.recordProjectActivity(group, group, info.ModTime(), isProjectMarker(filepath.Base(path)))
		}
	}
	return scanSummary{bytes: size, modifiedAt: info.ModTime()}
}

func isCustomRuleID(id string) bool {
	if id == "" {
		return false
	}
	_, builtIn := builtInRuleByID(id)
	return !builtIn
}

func isProtectedUserDataPath(path string) bool {
	parts := strings.FieldsFunc(filepath.Clean(path), func(r rune) bool { return r == '/' || r == '\\' })
	for _, part := range parts {
		switch strings.ToLower(part) {
		case ".ssh", ".aws", ".gnupg", ".kube", ".azure":
			return true
		}
	}
	return false
}

func (sc *scanContext) groupFor(path string) string {
	sc.mu.Lock()
	defer sc.mu.Unlock()
	return DetermineGroup(path, sc.opts, sc.groupCache)
}

func (sc *scanContext) addCandidate(candidate Candidate) {
	sc.mu.Lock()
	defer sc.mu.Unlock()
	candidate.policyVersion = PolicyVersion
	candidate.policySnapshot = sc.report.PolicyFingerprint
	if rule, ok := ruleByID(sc.opts.Catalog, candidate.CategoryKey); ok {
		candidate.RegenerationCost = RegenerationCost(rule.Cost)
		candidate.policy = fingerprintCandidatePolicySnapshot(candidate.policySnapshot, rule)
		if override, found := sc.projectPolicy.OverrideFor(candidate.Path); found {
			candidate.ProjectOverride = override.Mode
			candidate.PolicyReviewOnly = true
		}
	}
	key := candidate.CategoryKey + ":" + candidate.Path
	if _, exists := sc.candidateByKey[key]; exists {
		return
	}
	sc.candidateByKey[key] = len(sc.report.Candidates)
	sc.report.Candidates = append(sc.report.Candidates, candidate)
	project := sc.projects[candidate.Group]
	if project == nil {
		project = &projectActivity{path: candidate.Group}
		sc.projects[candidate.Group] = project
	}
	project.generatedBytes += candidate.Bytes
	project.generatedCount++
	sc.logger.Debug("candidate found",
		"category", candidate.CategoryKey,
		"path", candidate.Path,
		"bytes", candidate.Bytes,
	)
}

func (sc *scanContext) recordProjectMarker(path string, modifiedAt time.Time) {
	sc.recordProjectActivity(path, path, modifiedAt, true)
}

func (sc *scanContext) recordProjectActivity(group, path string, modifiedAt time.Time, marker bool) {
	sc.mu.Lock()
	defer sc.mu.Unlock()
	project := sc.projects[group]
	if project == nil {
		project = &projectActivity{path: path}
		sc.projects[group] = project
	}
	if marker {
		project.hasMarker = true
	}
	if modifiedAt.After(project.latestActivity) {
		project.latestActivity = modifiedAt
	}
}

func (sc *scanContext) inactiveProjects(cutoff time.Time) []InactiveProject {
	sc.mu.Lock()
	defer sc.mu.Unlock()
	projects := make([]InactiveProject, 0)
	for _, project := range sc.projects {
		if !project.hasMarker || project.generatedCount == 0 || project.latestActivity.IsZero() || !project.latestActivity.Before(cutoff) {
			continue
		}
		if project.activityState == process.StateActive || project.activityState == process.StateRecent {
			continue
		}
		reason := "project markers and relevant source files are older than the configured threshold; review generated artifacts manually"
		if project.activityState != process.StateInactive {
			reason = "process activity could not be verified; review generated artifacts manually"
		}
		projects = append(projects, InactiveProject{
			Path:           project.path,
			GeneratedBytes: project.generatedBytes,
			GeneratedCount: project.generatedCount,
			LastActivity:   project.latestActivity,
			ActivityState:  project.activityState,
			ReviewOnly:     true,
			Reason:         reason,
		})
	}
	sort.Slice(projects, func(i, j int) bool { return projects[i].Path < projects[j].Path })
	return projects
}

func (sc *scanContext) inspectProjectActivity(ctx context.Context) error {
	sc.mu.Lock()
	projects := make([]*projectActivity, 0, len(sc.projects))
	for _, project := range sc.projects {
		projects = append(projects, project)
	}
	sc.mu.Unlock()

	for _, project := range projects {
		if err := ctx.Err(); err != nil {
			return err
		}
		evidence, err := sc.opts.ProcessAdapter.Inspect(ctx, project.path)
		if err != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return ctxErr
			}
			evidence = process.Evidence{State: process.StateUnknown}
		}
		evidence = evidence.Normalize()
		if evidence.State == process.StateActive && !hasVerifiedProcessMatch(project.path, evidence.Matches) {
			evidence = process.Evidence{State: process.StateUnknown}
		}
		sc.mu.Lock()
		project.activityState = evidence.State
		for i := range sc.report.Candidates {
			if sc.report.Candidates[i].Group == project.path {
				sc.report.Candidates[i].ActivityState = evidence.State
			}
		}
		sc.mu.Unlock()
	}
	return nil
}

func hasVerifiedProcessMatch(projectRoot string, matches []process.ProcessContext) bool {
	for _, match := range matches {
		if !filepath.IsAbs(match.WorkingDirectory) || !pathWithinRoot(match.WorkingDirectory, projectRoot) {
			continue
		}
		root, rootErr := filepath.EvalSymlinks(projectRoot)
		workingDirectory, workingErr := filepath.EvalSymlinks(match.WorkingDirectory)
		if rootErr == nil && workingErr == nil && pathWithinRoot(workingDirectory, root) {
			return true
		}
	}
	return false
}

func isProjectMarker(name string) bool {
	switch name {
	case "package.json", "go.mod", "Cargo.toml", "pyproject.toml", "requirements.txt", "pom.xml", "build.gradle", "build.gradle.kts", "Gemfile", "composer.json", "mix.exs", "Makefile", "CMakeLists.txt":
		return true
	default:
		return false
	}
}

func isProjectSource(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".go", ".js", ".jsx", ".ts", ".tsx", ".py", ".rs", ".java", ".kt", ".kts", ".rb", ".php", ".cs", ".c", ".h", ".cpp", ".cc", ".swift", ".m", ".mm", ".ex", ".exs":
		return true
	default:
		return false
	}
}

func isVCSMetadataPath(path string) bool {
	for _, part := range strings.Split(filepath.Clean(path), string(filepath.Separator)) {
		if part == ".git" || part == ".hg" || part == ".svn" {
			return true
		}
	}
	return false
}

func (sc *scanContext) skip(path string, err error) {
	sc.entriesSkipped.Add(1)
	sc.logger.Warn("skipping unreadable entry", "path", path, "error", err)
}

func (sc *scanContext) updateMaxDepth(depth int) {
	for {
		current := sc.maxDepthReached.Load()
		if int64(depth) <= current || sc.maxDepthReached.CompareAndSwap(current, int64(depth)) {
			return
		}
	}
}
