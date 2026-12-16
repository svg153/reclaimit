package process

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

type fixtureAdapter struct {
	evidence Evidence
	err      error
}

func (adapter fixtureAdapter) Inspect(context.Context, string) (Evidence, error) {
	return adapter.evidence, adapter.err
}

func TestInjectedAdapterPreservesTypedActivityStates(t *testing.T) {
	states := []State{StateActive, StateRecent, StateInactive, StateInaccessible, StateUnsupported, StateAmbiguous, StateUnknown}
	for _, state := range states {
		t.Run(string(state), func(t *testing.T) {
			adapter := fixtureAdapter{evidence: Evidence{State: state}}
			got, err := adapter.Inspect(context.Background(), "/workspace/project")
			if err != nil || got.State != state {
				t.Fatalf("Inspect() = %+v, %v; want state %q", got, err, state)
			}
		})
	}
}

func TestProcessEvidenceDoesNotSerializeSensitiveContext(t *testing.T) {
	evidence := Evidence{
		State:   StateActive,
		Matches: []ProcessContext{{Tool: ToolGo, WorkingDirectory: "/private/worktree"}},
	}
	encoded, err := json.Marshal(evidence)
	if err != nil {
		t.Fatal(err)
	}
	for _, privateValue := range []string{"go", "/private/worktree", "working_directory", "tool"} {
		if strings.Contains(string(encoded), privateValue) {
			t.Fatalf("serialized evidence contains private process context %q: %s", privateValue, encoded)
		}
	}
}
