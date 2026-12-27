package artifacts

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// VersionInventory reports versioned install directories without granting
// permission to remove any of them. Unknown active pointers keep all versions
// review-only.
type VersionInventory struct {
	ActivePath string
	Versions   []VersionEntry
	Reason     string
}

// VersionEntry is a read-only inventory result. Keep is always true because
// inventory is informational and does not authorize deletion.
type VersionEntry struct {
	Path       string
	Active     bool
	Keep       bool
	ReviewOnly bool
	Reason     string
}

// InventoryVersions lists direct version directories under versionsRoot and
// resolves an explicit symlink pointer. Only a pointer resolving to exactly
// one direct child is considered active; all uncertainty is review-only.
func InventoryVersions(versionsRoot, activePointer string) (VersionInventory, error) {
	root, err := filepath.Abs(versionsRoot)
	if err != nil {
		return VersionInventory{}, err
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return VersionInventory{}, err
	}
	paths := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			paths = append(paths, filepath.Join(root, entry.Name()))
		}
	}
	sort.Strings(paths)

	result := VersionInventory{Versions: make([]VersionEntry, 0, len(paths))}
	active, reason := resolveActiveVersion(root, activePointer, paths)
	result.ActivePath, result.Reason = active, reason
	for _, path := range paths {
		isActive := active != "" && samePath(path, active)
		entry := VersionEntry{Path: path, Active: isActive, Keep: true, ReviewOnly: !isActive}
		if isActive {
			entry.Reason = "active target is retained"
		} else if active == "" {
			entry.Reason = reason
		} else {
			entry.Reason = "inactive version is inventory-only; review before any separate action"
		}
		result.Versions = append(result.Versions, entry)
	}
	return result, nil
}

func resolveActiveVersion(root, pointer string, versions []string) (string, string) {
	info, err := os.Lstat(pointer)
	if err != nil {
		return "", "active pointer is missing or unreadable; keep all versions"
	}
	if info.Mode()&os.ModeSymlink == 0 {
		return "", "active pointer is not a supported symlink; keep all versions"
	}
	resolved, err := filepath.EvalSymlinks(pointer)
	if err != nil {
		return "", "active pointer is dangling or cannot be resolved; keep all versions"
	}
	resolved, err = filepath.Abs(resolved)
	if err != nil {
		return "", "active pointer cannot be canonicalized; keep all versions"
	}
	if !withinRoot(root, resolved) {
		return "", "active pointer resolves outside the version root; keep all versions"
	}
	for _, version := range versions {
		if samePath(version, resolved) {
			return version, ""
		}
	}
	return "", "active pointer does not identify exactly one direct version; keep all versions"
}

func withinRoot(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	return true
}

func samePath(left, right string) bool {
	return filepath.Clean(left) == filepath.Clean(right)
}
