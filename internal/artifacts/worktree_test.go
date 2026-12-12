package artifacts

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestInspectWorktree(t *testing.T) {
	const normal = "H 100644 1234 0\tpath\x00"
	for _, tc := range []struct {
		name, status, index string
		want                worktreeEvidence
		wantError           bool
	}{
		{name: "clean", index: normal},
		{name: "rename with opaque source", status: "R  destination\x00?? source\x00", want: worktreeChanged},
		{name: "ignored after untracked", status: "?? file\x00!! other\x00", want: worktreeUntracked},
		{name: "truncated status", status: "?? file", wantError: true},
		{name: "malformed record", status: "bad\x00", wantError: true},
		{name: "unknown status", status: "XY file\x00", wantError: true},
		{name: "missing rename source", status: "R  destination\x00", wantError: true},
		{name: "clean submodule", index: "H 160000 1234 0\tsubmodule\x00", want: worktreeProtected},
		{name: "assume unchanged", index: "h 100644 1234 0\tpath\x00", want: worktreeProtected},
		{name: "skip worktree", index: "S 100644 1234 0\tpath\x00", want: worktreeProtected},
		{name: "truncated index", index: "H 100644 1234 0\tpath", wantError: true},
		{name: "malformed index", index: "bad\x00", wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			run := func(_ context.Context, _ string, args ...string) (string, error) {
				if args[0] == "ls-files" {
					return tc.index, nil
				}
				return tc.status, nil
			}
			got, err := inspectWorktree(context.Background(), run, "")
			if (err != nil) != tc.wantError || got != tc.want {
				t.Fatalf("inspectWorktree = %q, %v; want %q, error=%v", got, err, tc.want, tc.wantError)
			}
		})
	}
}

func TestClassifyUnverifiableWorktree(t *testing.T) {
	for _, failure := range []string{"status", "index", "canceled"} {
		t.Run(failure, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			run := func(_ context.Context, _ string, args ...string) (string, error) {
				switch args[0] {
				case "remote":
					return "origin", nil
				case "rev-parse":
					return testSHA, nil
				case "branch":
					return "origin/main", nil
				case "--no-optional-locks":
					if failure == "status" {
						return "", errors.New("git unavailable")
					}
				case "ls-files":
					if failure == "index" {
						return "", errors.New("index unavailable")
					}
					cancel()
				}
				return "", nil
			}
			got := classifyRepo(ctx, run, t.TempDir())
			if got.Verdict != VerdictUnknown || !strings.Contains(got.Reason, "local worktree verification failed") {
				t.Fatalf("classification = %+v", got)
			}
		})
	}
}
