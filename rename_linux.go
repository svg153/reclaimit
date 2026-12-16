//go:build linux

package reclaimit

import "golang.org/x/sys/unix"

func renameNoReplace(source, destination string) error {
	return unix.Renameat2(unix.AT_FDCWD, source, unix.AT_FDCWD, destination, unix.RENAME_NOREPLACE)
}

func historyReparsePoint(string) bool {
	return false
}
