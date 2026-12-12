package artifacts

import (
	"context"
	"fmt"
	"strings"
)

type worktreeEvidence string

const (
	worktreeClean     worktreeEvidence = ""
	worktreeChanged   worktreeEvidence = "local worktree has uncommitted changes"
	worktreeUntracked worktreeEvidence = "local worktree has untracked data"
	worktreeIgnored   worktreeEvidence = "local worktree has ignored data with unverified recoverability"
	worktreeProtected worktreeEvidence = "local index has a submodule or paths excluded from ordinary status checks"
)

func inspectWorktree(ctx context.Context, git GitRunner, path string) (worktreeEvidence, error) {
	status, err := git(ctx, path, "--no-optional-locks", "status", "--porcelain=v1", "-z", "--untracked-files=all", "--ignored=matching", "--ignore-submodules=none")
	if err != nil {
		return worktreeClean, err
	}
	if status != "" {
		return parseWorktreeStatus(status)
	}

	index, err := git(ctx, path, "ls-files", "-v", "--stage", "-z")
	if err != nil {
		return worktreeClean, err
	}
	if err := ctx.Err(); err != nil {
		return worktreeClean, err
	}
	return inspectWorktreeIndex(index)
}

func parseWorktreeStatus(status string) (worktreeEvidence, error) {
	records := strings.Split(status, "\x00")
	if records[len(records)-1] != "" {
		return worktreeClean, fmt.Errorf("unterminated Git status")
	}
	evidence := worktreeClean
	for i := 0; i < len(records)-1; i++ {
		record := records[i]
		if len(record) < 4 || record[2] != ' ' {
			return worktreeClean, fmt.Errorf("malformed Git status record")
		}
		switch record[:2] {
		case "??":
			evidence = worktreeUntracked
		case "!!":
			if evidence == worktreeClean {
				evidence = worktreeIgnored
			}
		default:
			if record[:2] == "  " || !strings.ContainsRune(" MTADRCU", rune(record[0])) || !strings.ContainsRune(" MTADRCU", rune(record[1])) {
				return worktreeClean, fmt.Errorf("unrecognized Git status code")
			}
			evidence = worktreeChanged
			if strings.ContainsAny(record[:2], "RC") {
				i++
				if i >= len(records)-1 || records[i] == "" {
					return worktreeClean, fmt.Errorf("missing Git rename or copy source")
				}
			}
		}
	}
	return evidence, nil
}

func inspectWorktreeIndex(index string) (worktreeEvidence, error) {
	records := strings.Split(index, "\x00")
	if records[len(records)-1] != "" {
		return worktreeClean, fmt.Errorf("unterminated Git index listing")
	}
	for _, record := range records[:len(records)-1] {
		header, name, found := strings.Cut(record, "\t")
		fields := strings.Fields(header)
		if !found || name == "" || len(fields) != 4 {
			return worktreeClean, fmt.Errorf("malformed Git index record")
		}
		if fields[0] != "H" || fields[1] == "160000" || fields[3] != "0" {
			return worktreeProtected, nil
		}
	}
	return worktreeClean, nil
}
