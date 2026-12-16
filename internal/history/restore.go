package history

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func (store Store) Restore(operationID, itemID, destination string) (Operation, error) {
	operation, err := store.Load(operationID)
	if err != nil {
		return Operation{}, err
	}
	index := -1
	for i, item := range operation.Items {
		if item.ID == itemID {
			index = i
			break
		}
	}
	if index < 0 {
		return Operation{}, errors.New("cleanup history item not found")
	}
	item := operation.Items[index]
	if item.Status != StatusQuarantined || item.QuarantinePath == "" {
		return Operation{}, errors.New("cleanup history item is not available in quarantine")
	}
	root, err := canonicalRestoreRoot(operation.Root)
	if err != nil {
		return Operation{}, err
	}
	if err := pathWithin(root, item.Path); err != nil {
		return Operation{}, errors.New("recorded candidate path is outside the approved root")
	}
	source, sourceInfo, err := validateRestorePath(root, item.QuarantinePath, false)
	if err != nil {
		return Operation{}, fmt.Errorf("validate quarantine source: %w", err)
	}
	target, _, err := validateRestorePath(root, destination, true)
	if err != nil {
		return Operation{}, fmt.Errorf("validate restore destination: %w", err)
	}
	currentInfo, err := os.Lstat(source)
	if err != nil || !os.SameFile(sourceInfo, currentInfo) {
		return Operation{}, errors.New("quarantine source changed before restore")
	}
	if err := renameNoReplace(source, target); err != nil {
		return Operation{}, fmt.Errorf("restore without overwriting destination: %w", err)
	}
	operation.Items[index].Status = StatusRestored
	operation.Items[index].RestoredPath = target
	if err := store.Save(operation); err != nil {
		return operation, fmt.Errorf("data restored but cleanup history update failed: %w", err)
	}
	return operation, nil
}

func canonicalRestoreRoot(root string) (string, error) {
	if strings.TrimSpace(root) == "" {
		return "", errors.New("cleanup history root is empty")
	}
	absolute, err := filepath.Abs(root)
	if err != nil {
		return "", fmt.Errorf("resolve approved root: %w", err)
	}
	canonical, err := filepath.EvalSymlinks(absolute)
	if err != nil {
		return "", fmt.Errorf("resolve approved root: %w", err)
	}
	info, err := os.Stat(canonical)
	if err != nil || !info.IsDir() {
		return "", errors.New("approved root is not an accessible directory")
	}
	return filepath.Clean(canonical), nil
}

func validateRestorePath(root, path string, destination bool) (string, os.FileInfo, error) {
	if strings.TrimSpace(path) == "" {
		return "", nil, errors.New("path is empty")
	}
	if !filepath.IsAbs(path) {
		return "", nil, errors.New("restore paths must be absolute")
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", nil, err
	}
	absolute = filepath.Clean(absolute)
	if err := pathWithin(root, absolute); err != nil || absolute == root {
		return "", nil, errors.New("path is outside the approved root")
	}
	parent := filepath.Dir(absolute)
	if err := checkRestoreDirectories(root, parent); err != nil {
		return "", nil, err
	}
	info, err := os.Lstat(absolute)
	if destination {
		if err == nil {
			return "", nil, errors.New("restore destination already exists")
		}
		if !errors.Is(err, os.ErrNotExist) {
			return "", nil, errors.New("restore destination cannot be inspected")
		}
		return absolute, nil, nil
	}
	if err != nil {
		return "", nil, errors.New("quarantine source is unavailable")
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() && !info.IsDir() || historyReparsePoint(absolute) {
		return "", nil, errors.New("quarantine source is not a regular file or directory")
	}
	return absolute, info, nil
}

func checkRestoreDirectories(root, directory string) error {
	directory = filepath.Clean(directory)
	if directory == root {
		return nil
	}
	if err := pathWithin(root, directory); err != nil {
		return errors.New("path parent is outside the approved root")
	}
	relative, err := filepath.Rel(root, directory)
	if err != nil {
		return errors.New("resolve path parent")
	}
	current := root
	if relative == "." {
		return nil
	}
	for _, part := range strings.Split(relative, string(os.PathSeparator)) {
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || historyReparsePoint(current) {
			return errors.New("path parent is missing, redirected, or not a directory")
		}
	}
	return nil
}

func pathWithin(root, path string) error {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	relative, err := filepath.Rel(root, filepath.Clean(absolute))
	if err != nil || relative == "." || relative == ".." ||
		strings.HasPrefix(relative, ".."+string(os.PathSeparator)) || filepath.IsAbs(relative) {
		return errors.New("path is outside the approved root")
	}
	return nil
}
