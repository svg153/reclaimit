package artifacts

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"
)

// GitRunner executes one git command inside dir and returns its trimmed
// stdout. Implementations must respect ctx cancellation.
type GitRunner func(ctx context.Context, dir string, args ...string) (string, error)

// ExecGit runs the real git binary. It is the default GitRunner.
func ExecGit(ctx context.Context, dir string, args ...string) (string, error) {
	full := make([]string, 0, len(args)+2)
	full = append(full, "-C", dir)
	full = append(full, args...)
	// #nosec G204 -- the git binary is fixed to the constant "git"; the
	// variable arguments are user-supplied paths, which is the whole point
	// of a git artifact classifier.
	cmd := exec.CommandContext(ctx, "git", full...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if ctxErr := ctx.Err(); ctxErr != nil {
		return "", ctxErr
	}
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("git %s: %s", strings.Join(args, " "), msg)
	}
	return stdout.String(), nil
}
