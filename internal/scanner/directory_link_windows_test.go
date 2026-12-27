//go:build windows

package scanner

import (
	"os/exec"
	"path/filepath"
	"testing"
)

func createDirectoryLinkFixture(t *testing.T, root, target string) string {
	t.Helper()
	link := filepath.Join(root, "project")
	// #nosec G204 -- invokes fixed cmd.exe junction creation with temporary fixture paths.
	if output, err := exec.Command("cmd.exe", "/c", "mklink", "/J", link, target).CombinedOutput(); err != nil {
		t.Skipf("directory junctions are unavailable: %v: %s", err, output)
	}
	return link
}
