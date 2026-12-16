//go:build !linux && !darwin && !windows

package history

import "errors"

func renameNoReplace(string, string) error {
	return errors.New("safe restore is unsupported on this platform")
}

func historyReparsePoint(string) bool {
	return false
}
