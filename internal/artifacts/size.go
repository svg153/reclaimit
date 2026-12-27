package artifacts

import (
	"io/fs"
	"path/filepath"
)

// dirSize walks dir and sums the ByteSize of regular files. Non-regular
// entries and unreadable paths contribute 0 bytes and do not cause errors.
func dirSize(dir string) (int64, error) {
	var size int64
	err := walkSize(dir, &size)
	return size, err
}

func walkSize(dir string, size *int64) error {
	return filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if d == nil {
				// Root-level failure (for example a missing directory).
				return err
			}
			return nil
		}
		if d != nil && d.Type().IsRegular() {
			info, walkErr := d.Info()
			if walkErr == nil {
				*size += info.Size()
			}
		}
		return nil
	})
}
