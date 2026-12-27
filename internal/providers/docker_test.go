package providers

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
)

type call struct {
	name string
	args []string
}

type fakeRunner struct {
	calls []call
	outs  [][]byte
	errs  []error
}

type runnerFunc func(context.Context, string, ...string) ([]byte, error)

func (f runnerFunc) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	return f(ctx, name, args...)
}

func (r *fakeRunner) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	r.calls = append(r.calls, call{name, append([]string(nil), args...)})
	i := len(r.calls) - 1
	if i < len(r.errs) && r.errs[i] != nil {
		return nil, r.errs[i]
	}
	if i < len(r.outs) {
		return r.outs[i], nil
	}
	return nil, nil
}

func TestDockerInventoryFixedCommandsAndBuildCacheOnly(t *testing.T) {
	runner := &fakeRunner{outs: [][]byte{[]byte("27.0.3\n"), []byte("{\"Type\":\"Images\",\"TotalCount\":3,\"Active\":1,\"Size\":\"10B\",\"Reclaimable\":\"4B\"}\n{\"Type\":\"Build Cache\",\"TotalCount\":5,\"Active\":2,\"Size\":\"100B\",\"Reclaimable\":\"70B\"}\n{\"Type\":\"Local Volumes\",\"TotalCount\":2,\"Active\":1,\"Size\":\"20B\",\"Reclaimable\":\"8B\"}\n")}}
	provider := Docker{Runner: runner}
	result := provider.Inventory(context.Background())
	wantCalls := []call{{"docker", []string{"version", "--format={{.Server.Version}}"}}, {"docker", []string{"system", "df", "--format={{json .}}"}}}
	if !reflect.DeepEqual(runner.calls, wantCalls) {
		t.Fatalf("calls = %#v, want %#v", runner.calls, wantCalls)
	}
	if result.Status != StatusAvailable || result.Version != "27.0.3" || len(result.Resources) != 3 || !result.Capabilities.ReadOnlyInventory || !result.Capabilities.BuildCache {
		t.Fatalf("result = %+v", result)
	}
	if result.Resources[1].Kind != ResourceBuildCache || !result.Resources[1].ReportOnly || !result.Resources[1].Keep || result.Resources[1].Reclaimable != "70B" {
		t.Errorf("build cache not report-only: %+v", result.Resources[1])
	}
	if result.Resources[2].Kind != ResourceProtected || !result.Resources[2].Keep || result.Resources[2].ReportOnly {
		t.Errorf("volume not protected: %+v", result.Resources[2])
	}
}

func TestDockerInventoryFailsClosed(t *testing.T) {
	cases := []struct {
		name  string
		outs  [][]byte
		errs  []error
		calls int
	}{
		{name: "missing cli", errs: []error{errors.New("exec: file not found")}, calls: 1},
		{name: "daemon unavailable", outs: [][]byte{[]byte("27.0.3\n")}, errs: []error{nil, errors.New("daemon error secret")}, calls: 2},
		{name: "bad version", outs: [][]byte{[]byte("nonsense")}, calls: 1},
		{name: "malformed json", outs: [][]byte{[]byte("27.0.3"), []byte("{bad}\n")}, calls: 2},
		{name: "unknown fields", outs: [][]byte{[]byte("27.0.3"), []byte("{\"Type\":\"Build Cache\",\"secret\":\"no\"}\n")}, calls: 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			runner := &fakeRunner{outs: tc.outs, errs: tc.errs}
			result := (Docker{Runner: runner}).Inventory(context.Background())
			if result.Status == StatusAvailable || len(result.Resources) != 0 {
				t.Fatalf("unsafe result: %+v", result)
			}
			if len(runner.calls) != tc.calls {
				t.Fatalf("calls = %d, want %d", len(runner.calls), tc.calls)
			}
			if result.Message == "" || result.Message == "daemon error secret" {
				t.Errorf("unsafe error message: %q", result.Message)
			}
		})
	}
}

func TestDockerInventoryUnknownResourceIsProtected(t *testing.T) {
	runner := &fakeRunner{outs: [][]byte{[]byte("27.0.3"), []byte("{\"Type\":\"Desktop VM Disk\"}\n")}}
	result := (Docker{Runner: runner}).Inventory(context.Background())
	if result.Status != StatusAvailable || len(result.Resources) != 1 || result.Resources[0].Kind != ResourceProtected || !result.Resources[0].Keep || result.Resources[0].ReportOnly {
		t.Fatalf("unknown resource not protected: %+v", result)
	}
}

func TestParseDiskUsageRejectsInvalidRowsAndTrailingValues(t *testing.T) {
	for _, input := range []string{
		"",
		"{\"Type\":\"Build Cache\",\"TotalCount\":-1}\n",
		"{\"Type\":\"Build Cache\",\"TotalCount\":1,\"Active\":2}\n",
		"{\"Type\":\"Build Cache\"} {}\n",
		strings.Repeat("x", (1<<20)+1),
	} {
		_, err := parseDiskUsage([]byte(input))
		if input == "" {
			if err != nil {
				t.Errorf("empty report should be a valid empty inventory: %v", err)
			}
		} else if err == nil {
			t.Errorf("parseDiskUsage(%q) unexpectedly succeeded", input[:min(len(input), 40)])
		}
	}
}

func TestDockerInventoryContextTimeout(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	runner := runnerFunc(func(ctx context.Context, _ string, _ ...string) ([]byte, error) {
		cancel()
		<-ctx.Done()
		return nil, ctx.Err()
	})
	result := (Docker{Runner: runner, Timeout: time.Second}).Inventory(ctx)
	if result.Status == StatusAvailable || result.Message == "" {
		t.Fatalf("cancellation did not fail safely: %+v", result)
	}
}
