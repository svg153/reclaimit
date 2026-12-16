package scanner

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const ProjectPolicyVersion = 1

type ProjectOverride struct {
	Mode ProjectOverrideMode `json:"mode"`
}

type ProjectPolicy struct {
	Version     int
	Fingerprint string
	Overrides   map[string]ProjectOverride
}

type projectPolicyFile struct {
	Version  int                     `json:"version"`
	Projects []projectPolicyDocument `json:"projects"`
}

type projectPolicyDocument struct {
	Path string              `json:"path"`
	Mode ProjectOverrideMode `json:"mode"`
}

func LoadProjectPolicy(path, root string) (ProjectPolicy, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return ProjectPolicy{}, fmt.Errorf("read project policy: %w", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var document projectPolicyFile
	if err := decoder.Decode(&document); err != nil {
		return ProjectPolicy{}, fmt.Errorf("decode project policy: %w", err)
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return ProjectPolicy{}, errors.New("project policy contains trailing data")
	}
	if document.Version != ProjectPolicyVersion {
		return ProjectPolicy{}, fmt.Errorf("unsupported project policy version %d", document.Version)
	}
	canonicalRoot, err := filepath.Abs(root)
	if err != nil {
		return ProjectPolicy{}, err
	}
	canonicalRoot, err = filepath.EvalSymlinks(canonicalRoot)
	if err != nil {
		return ProjectPolicy{}, fmt.Errorf("resolve scan root for project policy: %w", err)
	}
	policy := ProjectPolicy{Version: document.Version, Overrides: make(map[string]ProjectOverride, len(document.Projects))}
	canonicalEntries := make([]projectPolicyDocument, 0, len(document.Projects))
	for _, entry := range document.Projects {
		if entry.Path == "" || filepath.IsAbs(entry.Path) || filepath.Clean(entry.Path) != entry.Path || entry.Path == ".." || strings.HasPrefix(entry.Path, ".."+string(filepath.Separator)) {
			return ProjectPolicy{}, errors.New("project policy path must be a clean path inside the scan root")
		}
		if entry.Mode != OverrideKeep && entry.Mode != OverrideReview {
			return ProjectPolicy{}, fmt.Errorf("unsupported project policy mode %q", entry.Mode)
		}
		projectRoot := filepath.Join(canonicalRoot, entry.Path)
		resolved, err := filepath.EvalSymlinks(projectRoot)
		if err != nil {
			return ProjectPolicy{}, fmt.Errorf("project policy references an unknown project %q", entry.Path)
		}
		resolved, err = filepath.Abs(resolved)
		if err != nil || !pathWithinRoot(resolved, canonicalRoot) || !recognizedPolicyProject(resolved) {
			return ProjectPolicy{}, fmt.Errorf("project policy path %q is outside the root or is not a recognized project", entry.Path)
		}
		key := filepath.Clean(resolved)
		if _, exists := policy.Overrides[key]; exists {
			return ProjectPolicy{}, fmt.Errorf("ambiguous duplicate project policy path %q", entry.Path)
		}
		policy.Overrides[key] = ProjectOverride{Mode: entry.Mode}
		relative, err := filepath.Rel(canonicalRoot, key)
		if err != nil {
			return ProjectPolicy{}, err
		}
		canonicalEntries = append(canonicalEntries, projectPolicyDocument{Path: filepath.ToSlash(relative), Mode: entry.Mode})
	}
	sort.Slice(canonicalEntries, func(i, j int) bool { return canonicalEntries[i].Path < canonicalEntries[j].Path })
	canonical, err := json.Marshal(projectPolicyFile{Version: document.Version, Projects: canonicalEntries})
	if err != nil {
		return ProjectPolicy{}, err
	}
	digest := sha256.Sum256(canonical)
	policy.Fingerprint = hex.EncodeToString(digest[:])
	return policy, nil
}

func (p ProjectPolicy) OverrideFor(path string) (ProjectOverride, bool) {
	key, err := filepath.EvalSymlinks(path)
	if err != nil {
		return ProjectOverride{}, false
	}
	key, err = filepath.Abs(key)
	if err != nil {
		return ProjectOverride{}, false
	}
	key = filepath.Clean(key)
	if override, ok := p.Overrides[key]; ok {
		return override, true
	}
	var selected ProjectOverride
	selectedRoot := ""
	for projectRoot, override := range p.Overrides {
		if len(projectRoot) > len(selectedRoot) && pathWithinRoot(key, projectRoot) {
			selected, selectedRoot = override, projectRoot
		}
	}
	return selected, selectedRoot != ""
}

func recognizedPolicyProject(path string) bool {
	info, err := os.Stat(path)
	if err != nil || !info.IsDir() {
		return false
	}
	for _, marker := range []string{".git", "go.mod", "package.json", "pyproject.toml", "Cargo.toml", "pom.xml", "Makefile", "CMakeLists.txt", ".sln", "composer.json"} {
		if _, err := os.Lstat(filepath.Join(path, marker)); err == nil {
			return true
		}
	}
	return false
}
