//go:build !windows

package scanner

import (
	"os"
	"path/filepath"
	"testing"
)

func createDirectoryLinkFixture(t *testing.T, root, target string) string {
	t.Helper()
	link := filepath.Join(root, "project")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("directory symlinks are unavailable: %v", err)
	}
	return link
}
