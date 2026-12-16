//go:build !linux && !darwin && !windows

package reclaimit

import "fmt"

func renameNoReplace(string, string) error {
	return fmt.Errorf("safe restore is unsupported on this platform")
}

func historyReparsePoint(string) bool {
	return false
}
