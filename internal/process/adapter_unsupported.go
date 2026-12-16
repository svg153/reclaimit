//go:build !linux

package process

import "context"

type unsupportedAdapter struct{}

// NewAdapter returns a conservative fallback on platforms where this package
// has no reliable, unprivileged process-context source. It never guesses.
func NewAdapter() Adapter { return unsupportedAdapter{} }

func (unsupportedAdapter) Inspect(ctx context.Context, _ string) (Evidence, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return Evidence{State: StateUnknown}, err
		}
	}
	return Evidence{State: StateUnsupported}, nil
}
