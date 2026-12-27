package providers

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

const (
	StatusAvailable    = "available"
	StatusUnavailable  = "unavailable"
	StatusFailed       = "failed"
	ResourceBuildCache = "build-cache"
	ResourceProtected  = "protected"
	defaultTimeout     = 8 * time.Second
	maxTimeout         = 15 * time.Second
)

type Resource struct {
	Kind        ResourceKind `json:"kind"`
	TotalCount  int64        `json:"total_count,omitempty"`
	ActiveCount int64        `json:"active_count,omitempty"`
	Size        string       `json:"size,omitempty"`
	Reclaimable string       `json:"reclaimable,omitempty"`
	ReportOnly  bool         `json:"report_only"`
	Keep        bool         `json:"keep"`
}

type ResourceKind string

type Capabilities struct {
	ReadOnlyInventory bool `json:"read_only_inventory"`
	BuildCache        bool `json:"build_cache"`
}

type Result struct {
	SchemaVersion int          `json:"schema_version"`
	Provider      string       `json:"provider"`
	Status        string       `json:"status"`
	Version       string       `json:"version,omitempty"`
	Capabilities  Capabilities `json:"capabilities"`
	Resources     []Resource   `json:"resources,omitempty"`
	Message       string       `json:"message,omitempty"`
}

type Runner interface {
	Run(context.Context, string, ...string) ([]byte, error)
}

type Provider interface {
	Inventory(context.Context) Result
}

type Docker struct {
	Runner  Runner
	Timeout time.Duration
}

type commandRunner struct{}

func (commandRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	return exec.CommandContext(ctx, name, args...).Output()
}

type diskUsageRow struct {
	Type        string `json:"Type"`
	TotalCount  int64  `json:"TotalCount"`
	ActiveCount int64  `json:"Active"`
	Size        string `json:"Size"`
	Reclaimable string `json:"Reclaimable"`
}

var serverVersion = regexp.MustCompile(`^\d+\.\d+(?:\.\d+)?(?:[-+][0-9A-Za-z.-]+)?$`)

// Inventory performs only docker version and docker system df read operations.
// It returns a sanitized status report on all command and parsing failures.
func (d Docker) Inventory(ctx context.Context) Result {
	result := Result{SchemaVersion: 1, Provider: "docker", Status: StatusUnavailable}
	runner := d.Runner
	if runner == nil {
		runner = commandRunner{}
	}
	timeout := d.Timeout
	if timeout <= 0 || timeout > maxTimeout {
		timeout = defaultTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	version, err := runner.Run(ctx, "docker", "version", "--format={{.Server.Version}}")
	if err != nil {
		result.Message = "Docker CLI or daemon unavailable"
		return result
	}
	result.Version = strings.TrimSpace(string(version))
	if !serverVersion.MatchString(result.Version) {
		result.Status = StatusFailed
		result.Message = "unsupported Docker server version output"
		return result
	}
	output, err := runner.Run(ctx, "docker", "system", "df", "--format={{json .}}")
	if err != nil {
		result.Status = StatusUnavailable
		result.Message = "Docker disk usage inventory unavailable"
		return result
	}
	resources, err := parseDiskUsage(output)
	if err != nil {
		result.Status = StatusFailed
		result.Message = "unsupported Docker disk usage output"
		return result
	}
	result.Status = StatusAvailable
	result.Capabilities = Capabilities{ReadOnlyInventory: true, BuildCache: true}
	result.Resources = resources
	return result
}

func parseDiskUsage(output []byte) ([]Resource, error) {
	resources := make([]Resource, 0)
	scanner := bufio.NewScanner(bytes.NewReader(output))
	scanner.Buffer(make([]byte, 1024), 1<<20)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		decoder := json.NewDecoder(strings.NewReader(line))
		decoder.DisallowUnknownFields()
		var row diskUsageRow
		if err := decoder.Decode(&row); err != nil {
			return nil, errors.New("invalid row")
		}
		var extra any
		if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
			return nil, errors.New("multiple JSON values")
		}
		if row.Type == "" || row.TotalCount < 0 || row.ActiveCount < 0 || row.ActiveCount > row.TotalCount {
			return nil, errors.New("invalid Docker row")
		}
		resource := Resource{Kind: ResourceProtected, TotalCount: row.TotalCount, ActiveCount: row.ActiveCount, Size: row.Size, Reclaimable: row.Reclaimable, Keep: true}
		if row.Type == "Build Cache" {
			resource.Kind, resource.ReportOnly = ResourceBuildCache, true
		}
		resources = append(resources, resource)
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return resources, nil
}
