package renderer

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/svg153/reclaimit/internal/scanner"
)

const sarifSchema = "https://raw.githubusercontent.com/oasis-tcs/sarif-spec/master/Schemata/sarif-schema-2.1.0.json"

func TestRenderSARIFIncludesInRootCandidate(t *testing.T) {
	root := filepath.Join(t.TempDir(), "repo")
	report := scanner.Report{
		Root: root,
		SelectedCandidates: []scanner.Candidate{{
			CategoryKey: "node-modules",
			Path:        filepath.Join(root, "node_modules"),
			Bytes:       128,
		}},
	}

	output, err := RenderReport(report, "sarif")
	if err != nil {
		t.Fatalf("RenderReport(sarif): %v", err)
	}
	var decoded struct {
		Schema  string `json:"$schema"`
		Version string `json:"version"`
		Runs    []struct {
			Tool struct {
				Driver struct {
					Name  string `json:"name"`
					Rules []struct {
						ID string `json:"id"`
					} `json:"rules"`
				} `json:"driver"`
			} `json:"tool"`
			Results []struct {
				RuleID    string `json:"ruleId"`
				Level     string `json:"level"`
				Message   struct { Text string `json:"text"` } `json:"message"`
				Locations []struct {
					PhysicalLocation struct {
						ArtifactLocation struct { URI string `json:"uri"` } `json:"artifactLocation"`
					} `json:"physicalLocation"`
				} `json:"locations"`
			} `json:"results"`
		} `json:"runs"`
	}
	if err := json.Unmarshal([]byte(output), &decoded); err != nil {
		t.Fatalf("decode SARIF: %v\n%s", err, output)
	}
	if decoded.Schema != sarifSchema || decoded.Version != "2.1.0" {
		t.Fatalf("SARIF envelope = schema %q version %q", decoded.Schema, decoded.Version)
	}
	if len(decoded.Runs) != 1 || decoded.Runs[0].Tool.Driver.Name != "ReclaimIt" {
		t.Fatalf("unexpected SARIF run/tool: %+v", decoded.Runs)
	}
	if len(decoded.Runs[0].Tool.Driver.Rules) != 1 || decoded.Runs[0].Tool.Driver.Rules[0].ID != "reclaimit/node-modules" {
		t.Fatalf("unexpected SARIF rules: %+v", decoded.Runs[0].Tool.Driver.Rules)
	}
	if len(decoded.Runs[0].Results) != 1 {
		t.Fatalf("SARIF results = %d, want 1: %s", len(decoded.Runs[0].Results), output)
	}
	result := decoded.Runs[0].Results[0]
	if result.RuleID != "reclaimit/node-modules" || result.Level != "note" {
		t.Fatalf("unexpected result rule/level: %+v", result)
	}
	if !strings.Contains(result.Message.Text, "repository hygiene") || strings.Contains(strings.ToLower(result.Message.Text), "vulnerability") {
		t.Fatalf("result message must describe hygiene without a vulnerability claim: %q", result.Message.Text)
	}
	if len(result.Locations) != 1 || result.Locations[0].PhysicalLocation.ArtifactLocation.URI != "node_modules" {
		t.Fatalf("candidate location is not root-relative: %+v", result.Locations)
	}
	if strings.Contains(output, root) {
		t.Fatalf("SARIF leaked absolute scan root: %s", output)
	}
}

func TestRenderSARIFOmitOutsideRootCandidate(t *testing.T) {
	root := filepath.Join(t.TempDir(), "repo")
	outside := filepath.Join(root, "..", "outside-cache")
	output, err := RenderReport(scanner.Report{
		Root: root,
		SelectedCandidates: []scanner.Candidate{{
			CategoryKey: "generic-cache",
			Path:        outside,
		}},
	}, "sarif")
	if err != nil {
		t.Fatalf("RenderReport(sarif): %v", err)
	}
	if strings.Contains(output, "outside-cache") || strings.Contains(output, root) {
		t.Fatalf("SARIF included an outside-root path: %s", output)
	}
	var decoded struct {
		Runs []struct { Results []json.RawMessage `json:"results"` } `json:"runs"`
	}
	if err := json.Unmarshal([]byte(output), &decoded); err != nil {
		t.Fatalf("decode SARIF: %v", err)
	}
	if len(decoded.Runs) != 1 || len(decoded.Runs[0].Results) != 0 {
		t.Fatalf("outside-root finding should be omitted: %s", output)
	}
}

func TestRenderSARIFEscapesRelativeURI(t *testing.T) {
	root := filepath.Join(t.TempDir(), "repo")
	path := filepath.Join(root, "cache data", "file#one")
	output, err := RenderReport(scanner.Report{
		Root: root,
		SelectedCandidates: []scanner.Candidate{{
			CategoryKey: "generic-cache",
			Path:        path,
		}},
	}, "sarif")
	if err != nil {
		t.Fatalf("RenderReport(sarif): %v", err)
	}
	if !strings.Contains(output, `"uri":"cache%20data/file%23one"`) {
		t.Fatalf("URI was not normalized and escaped: %s", output)
	}
}

func TestRenderSARIFAnonymousOmitsLocationsAndPaths(t *testing.T) {
	root := filepath.Join(string(filepath.Separator), "private", "reclaimit-user-7318")
	path := filepath.Join(root, "sensitive-cache")
	output, err := RenderReport(scanner.Report{
		Anonymous: true,
		Root:      root,
		SelectedCandidates: []scanner.Candidate{{
			CategoryKey: "generic-cache",
			Path:        path,
		}},
	}, "sarif")
	if err != nil {
		t.Fatalf("RenderReport(sarif): %v", err)
	}
	if strings.Contains(output, "reclaimit-user-7318") || strings.Contains(output, "sensitive-cache") {
		t.Fatalf("anonymous SARIF leaked a path: %s", output)
	}
	var decoded struct {
		Runs []struct {
			Results []struct {
				Locations []json.RawMessage `json:"locations"`
			} `json:"results"`
		} `json:"runs"`
	}
	if err := json.Unmarshal([]byte(output), &decoded); err != nil {
		t.Fatalf("decode SARIF: %v", err)
	}
	if len(decoded.Runs) != 1 || len(decoded.Runs[0].Results) != 1 || len(decoded.Runs[0].Results[0].Locations) != 0 {
		t.Fatalf("anonymous SARIF should retain finding without a location: %s", output)
	}
}

func TestRenderSARIFOrdersResultsDeterministically(t *testing.T) {
	root := filepath.Join(t.TempDir(), "repo")
	first := scanner.Candidate{CategoryKey: "cache-b", Path: filepath.Join(root, "b-cache")}
	second := scanner.Candidate{CategoryKey: "cache-a", Path: filepath.Join(root, "a-cache")}
	for _, candidates := range [][]scanner.Candidate{{first, second}, {second, first}} {
		output, err := RenderReport(scanner.Report{Root: root, SelectedCandidates: candidates}, "sarif")
		if err != nil {
			t.Fatalf("RenderReport(sarif): %v", err)
		}
		var decoded struct {
			Runs []struct {
				Results []struct {
					Locations []struct {
						PhysicalLocation struct {
							ArtifactLocation struct { URI string `json:"uri"` } `json:"artifactLocation"`
						} `json:"physicalLocation"`
					} `json:"locations"`
				} `json:"results"`
			} `json:"runs"`
		}
		if err := json.Unmarshal([]byte(output), &decoded); err != nil {
			t.Fatalf("decode SARIF: %v", err)
		}
		if len(decoded.Runs) != 1 || len(decoded.Runs[0].Results) != 2 || decoded.Runs[0].Results[0].Locations[0].PhysicalLocation.ArtifactLocation.URI != "a-cache" {
			t.Fatalf("results are missing or unstable: %s", output)
		}
	}
}
