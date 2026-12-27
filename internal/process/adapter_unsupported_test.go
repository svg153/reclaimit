//go:build !linux

package process

import (
	"context"
	"errors"
	"testing"
)

func TestUnsupportedPlatformAdapterFailsClosed(t *testing.T) {
	cases := []struct {
		name  string
		ctx   context.Context
		state State
		err   error
	}{
		{name: "nil context", state: StateUnsupported},
		{name: "available", ctx: context.Background(), state: StateUnsupported},
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	cases = append(cases, struct {
		name  string
		ctx   context.Context
		state State
		err   error
	}{name: "cancelled", ctx: cancelled, state: StateUnknown, err: context.Canceled})
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			evidence, err := NewAdapter().Inspect(test.ctx, t.TempDir())
			if evidence.State != test.state || !errors.Is(err, test.err) || len(evidence.Matches) != 0 {
				t.Fatalf("unsupported platform adapter = %+v, %v; want state %q", evidence, err, test.state)
			}
		})
	}
}
