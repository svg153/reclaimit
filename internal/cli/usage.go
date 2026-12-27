package cli

import "strings"

func UsageText(topic string) string {
	topic = strings.TrimSpace(topic)
	if topic == "" {
		return `reclaimit scans a workspace for cleanup candidates.

Usage:
  reclaimit [command] [flags]

Commands:
  analyze    Scan and print a report
  clean      Delete the selected candidates after review
  classify   Classify agent worktrees and clones by git safety
  diff       Compare two versioned JSON reports without rescanning
  history    Inspect local cleanup history
  doctor     Check the local reclaimit installation
  rules      Validate, list, or explain rule packs
  providers  Read-only inventory from explicitly selected providers
  tui        Open the interactive review interface
  help       Show command help
  version    Print the version

Use "reclaimit <command> --help" for more information about a command.
`
	}
	if topic == "history" || topic == "history-list" || topic == "history-show" || topic == "history-restore" {
		return `Usage:
  reclaimit history list [--format plain|json]
  reclaimit history show --id ID [--format plain|json] [--anonymous]
  reclaimit history restore --id ID --item-id ITEM --destination PATH [--anonymous]

Lists local cleanup operation metadata. Show reads the private cleanup journal;
--anonymous omits roots, candidate and quarantine paths, and diagnostic text. Restore accepts only a missing destination under the recorded root.
`
	}
	if topic == "diff" {
		return `Usage:
  reclaimit diff BEFORE.json AFTER.json

Compares two versioned JSON reports without reading or modifying the scanned
filesystem. Anonymous reports retain aggregate comparisons but omit path-level
candidate changes.
`
	}
	if topic == "providers" || topic == "providers-docker" {
		return `Usage:
  reclaimit providers docker [--format plain|json]

Runs a bounded, read-only Docker inventory. Build Cache findings are report-only;
volumes and unknown resources remain protected. This command never deletes or
prunes Docker data. Normal analyze does not invoke Docker.
`
	}
	if topic == "rules-validate" || topic == "rules" || topic == "rules-list" || topic == "rules-explain" {
		return `Usage:
  reclaimit rules list [--rules-file PACK.json] [--format plain|json] [--anonymous]
  reclaimit rules explain PATH [--root DIR] [--rules-file PACK.json] [--format plain|json] [--anonymous]
  reclaimit rules validate --rules-file PACK.json

Lists rules and explains path matches/exclusions using project, Git, and safety evidence. Packs require explicit --rules-file and
load without network access or hooks. Anonymous output hides paths and custom rule metadata; validation rejects --anonymous.
`
	}
	if topic == "classify" {
		return `Usage:
  reclaimit classify [flags]

Classifies git worktrees and clones under the target directory so you can tell
safe leftovers from directories holding the only copy of work. This command is
read-only: it never deletes, moves, or modifies anything.

Each candidate receives one verdict:
  merged-safe   HEAD was explicitly verified in a remote branch; local worktree is clean
  unpushed-keep local commits exist on no remote; this is the only copy of the work
  cached-reachable-review HEAD is reachable from a local remote-tracking ref only
  orphan-review no valid git metadata; data provenance is unknown and requires review
  unknown       state cannot be verified; report only

Flags:
  -root PATH
      path to scan (default: current directory)
  -format plain|json
      output format (markdown is not supported)
  -workers N
      maximum concurrent classifications (default 8)
  -verify-remote
      explicitly query configured remotes to check current branch reachability; uses network but never updates refs
  -out FILE
      write the report to a file instead of stdout
`
	}

	formatHelp := "plain|markdown|json"
	if topic == "analyze" {
		formatHelp += "|sarif"
	}
	return `Usage:
  reclaimit ` + topic + ` [flags]

Flags:
  -root PATH
      path to scan
  -format ` + formatHelp + `
      output format
  -group-mode repo|depth
      group candidates by repository or path depth
  -group-depth N
      depth to use when group-mode=depth
  -top-files N
      number of largest files to show
  -top-groups N
      number of candidate groups to show
  -top-entries N
      number of largest direct children under root to show
  -min-candidate-size BYTES
      minimum candidate size in bytes
  -max-depth N
      maximum traversal depth (0 means unlimited)
  -older-than DURATION
      include only candidates older than DURATION (for example 30d or 720h)
  -inactive-projects DURATION
      report review-only projects inactive longer than DURATION (for example 90d)
  -risk-profile conservative|balanced|expanded
      choose how broad cleanup candidate detection should be
  -project-policy FILE
      explicitly load local project keep/review controls for analyze or clean
  -workers N
      maximum concurrent workers across the complete traversal
  -out FILE
      write the report to a file
  -ignore-file FILE
      path to a file containing paths to exclude (one per line)
  -export-selection FILE
      write the reviewed selection to a versioned JSON manifest
  -import-selection FILE
      load and validate a versioned JSON selection manifest
  -export-plan FILE
      write a reviewed cleanup plan for a later dry run or apply
  -target-free-bytes BYTES
      plan candidates to reach this available free-space target (requires analyze and -export-plan)
  -plan FILE
      load and validate a cleanup plan for clean
  -include-category VALUE
      limit to a category (repeatable)
  -exclude-category VALUE
      exclude a category (repeatable)
  -exclude-group PATH
      exclude a group path prefix (repeatable)
  -exclude-path PATH
      exclude a specific candidate path (repeatable)
  -yes
      confirm destructive cleanup when using clean
  -dry-run
      preview cleanup without deleting files
  -anonymous
      redact root, path, and group values in generated reports
  -quiet
      suppress non-essential output
  -log-level debug|info|warn|error
      log verbosity sent to stderr
`
}

func ValidLogLevel(name string) bool {
	name = strings.ToLower(strings.TrimSpace(name))
	return name == "debug" || name == "info" || name == "warn" || name == "error"
}
