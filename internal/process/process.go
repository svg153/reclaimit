// Package process provides a read-only, injectable adapter for recognized
// process activity. It never requests privileges or exposes raw process data
// through JSON reports.
package process

import "context"

type State string

const (
	StateActive       State = "active"
	StateRecent       State = "recent"
	StateInactive     State = "inactive"
	StateInaccessible State = "inaccessible"
	StateUnsupported  State = "unsupported"
	StateAmbiguous    State = "ambiguous"
	StateUnknown      State = "unknown"
)

type Tool string

const (
	ToolGo     Tool = "go"
	ToolCargo  Tool = "cargo"
	ToolNPM    Tool = "npm"
	ToolNode   Tool = "node"
	ToolPython Tool = "python"
	ToolMaven  Tool = "maven"
	ToolGradle Tool = "gradle"
	ToolDotNet Tool = "dotnet"
	ToolClaude Tool = "claude"
	ToolCodex  Tool = "codex"
)

// ProcessContext contains only a recognized tool and its verified working
// directory. Both fields are excluded from JSON reports.
type ProcessContext struct {
	Tool             Tool   `json:"-"`
	WorkingDirectory string `json:"-"`
}

// Evidence describes process activity for a caller-supplied project root.
// Matches are internal context and are never serialized.
type Evidence struct {
	State   State            `json:"state"`
	Matches []ProcessContext `json:"-"`
}

// Normalize keeps process matches only for verified active evidence and maps
// invalid state values to Unknown. Callers should normalize injected evidence
// before using it for project activity decisions.
func (evidence Evidence) Normalize() Evidence {
	switch evidence.State {
	case StateActive, StateRecent, StateInactive, StateInaccessible, StateUnsupported, StateAmbiguous, StateUnknown:
	default:
		evidence.State = StateUnknown
	}
	if evidence.State != StateActive {
		evidence.Matches = nil
	}
	return evidence
}

// Adapter inspects activity without changing process state. Unsupported or
// unverifiable observations must use a conservative State and remain kept.
type Adapter interface {
	Inspect(context.Context, string) (Evidence, error)
}
