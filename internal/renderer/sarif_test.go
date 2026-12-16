package renderer

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/svg153/reclaimit/internal/scanner"
)

const sarifSchema = "https://raw.githubusercontent.com/oasis-tcs/sarif-spec/master/Schemata/sarif-schema-2.1.0.json"

type sarifTestDocument struct {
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
		Results []sarifTestResult `json:"results"`
	} `json:"runs"`
}

type sarifTestResult struct {
	RuleID  string `json:"ruleId"`
	Level   string `json:"level"`
	Message struct {
		Text string `json:"text"`
	} `json:"message"`
	Locations []struct {
		PhysicalLocation struct {
			ArtifactLocation struct {
				URI string `json:"uri"`
			} `json:"artifactLocation"`
		} `json:"physicalLocation"`
	} `json:"locations"`
}

func renderSARIFForTest(t *testing.T, report scanner.Report) (string, sarifTestDocument) {
	t.Helper()
	output, err := RenderReport(report, "sarif")
	if err != nil {
		t.Fatalf("RenderReport(sarif): %v", err)
	}
	var doc sarifTestDocument
	if err := json.Unmarshal([]byte(output), &doc); err != nil {
		t.Fatalf("decode SARIF: %v\n%s", err, output)
	}
	return output, doc
}

func TestRenderSARIFIncludesInRootCandidate(t *testing.T) {
	root := filepath.Join(t.TempDir(), "repo")
	candidate := scanner.Candidate{CategoryKey: "node-modules", Path: filepath.Join(root, "node_modules"), Bytes: 128}
	output, doc := renderSARIFForTest(t, scanner.Report{Root: root, SelectedCandidates: []scanner.Candidate{candidate}})
	if doc.Schema != sarifSchema || doc.Version != "2.1.0" || len(doc.Runs) != 1 || doc.Runs[0].Tool.Driver.Name != "ReclaimIt" {
		t.Fatalf("invalid SARIF 2.1.0 envelope/tool: %s", output)
	}
	run := doc.Runs[0]
	if len(run.Tool.Driver.Rules) != 1 || run.Tool.Driver.Rules[0].ID != "reclaimit/node-modules" || len(run.Results) != 1 {
		t.Fatalf("unexpected rules/results: %s", output)
	}
	result := run.Results[0]
	if result.RuleID != "reclaimit/node-modules" || result.Level != "note" ||
		!strings.Contains(strings.ToLower(result.Message.Text), "repository hygiene") ||
		strings.Contains(strings.ToLower(result.Message.Text), "vulnerability") {
		t.Fatalf("result does not describe a neutral hygiene finding: %+v", result)
	}
	if len(result.Locations) != 1 || result.Locations[0].PhysicalLocation.ArtifactLocation.URI != "node_modules" || strings.Contains(output, root) {
		t.Fatalf("location must be relative and root must not leak: %s", output)
	}
}

func TestRenderSARIFOmitOutsideRootCandidate(t *testing.T) {
	root := filepath.Join(t.TempDir(), "repo")
	outside := filepath.Join(root, "..", "outside-cache")
	output, doc := renderSARIFForTest(t, scanner.Report{Root: root, SelectedCandidates: []scanner.Candidate{{CategoryKey: "generic-cache", Path: outside}}})
	if strings.Contains(output, "outside-cache") || strings.Contains(output, root) || len(doc.Runs) != 1 || len(doc.Runs[0].Results) != 0 {
		t.Fatalf("outside-root finding was not omitted safely: %s", output)
	}
}

func TestRenderSARIFOmitUnrepresentableCandidates(t *testing.T) {
	root := filepath.Join(t.TempDir(), "repo")
	invalidUTF8Path := filepath.Join(root, string([]byte{0xff}))
	output, doc := renderSARIFForTest(t, scanner.Report{Root: root, SelectedCandidates: []scanner.Candidate{
		{CategoryKey: "missing-path"},
		{Path: filepath.Join(root, "uncategorized")},
		{CategoryKey: "root-path", Path: root},
		{CategoryKey: "invalid-utf8", Path: invalidUTF8Path},
	}})
	if strings.Contains(output, "uncategorized") || len(doc.Runs) != 1 || len(doc.Runs[0].Results) != 0 {
		t.Fatalf("unrepresentable candidates should be omitted: %s", output)
	}
}

func TestRenderSARIFEscapesRelativeURI(t *testing.T) {
	root := filepath.Join(t.TempDir(), "repo")
	path := filepath.Join(root, "cache data", "file#one")
	output, _ := renderSARIFForTest(t, scanner.Report{Root: root, SelectedCandidates: []scanner.Candidate{{CategoryKey: "generic-cache", Path: path}}})
	if !strings.Contains(output, `"uri":"cache%20data/file%23one"`) {
		t.Fatalf("URI was not normalized/escaped: %s", output)
	}
}

func TestRenderSARIFAnonymousOmitsLocationsAndPaths(t *testing.T) {
	root := filepath.Join(string(filepath.Separator), "private", "reclaimit-user-7318")
	path := filepath.Join(root, "sensitive-cache")
	pathB := filepath.Join(root, "another-cache")
	output, doc := renderSARIFForTest(t, scanner.Report{
		Anonymous: true,
		Root:      root,
		SelectedCandidates: []scanner.Candidate{
			{CategoryKey: "generic-cache", Path: path},
			{CategoryKey: "generic-cache", Path: pathB},
		},
	})
	if strings.Contains(output, "reclaimit-user-7318") || strings.Contains(output, "sensitive-cache") ||
		len(doc.Runs) != 1 || len(doc.Runs[0].Results) != 2 ||
		len(doc.Runs[0].Results[0].Locations) != 0 || len(doc.Runs[0].Results[1].Locations) != 0 {
		t.Fatalf("anonymous finding must omit locations and paths: %s", output)
	}
}

func TestRenderSARIFOrdersResultsDeterministically(t *testing.T) {
	root := filepath.Join(t.TempDir(), "repo")
	first := scanner.Candidate{CategoryKey: "cache-b", Path: filepath.Join(root, "b-cache")}
	second := scanner.Candidate{CategoryKey: "cache-a", Path: filepath.Join(root, "a-cache")}
	for _, candidates := range [][]scanner.Candidate{{first, second}, {second, first}} {
		_, doc := renderSARIFForTest(t, scanner.Report{Root: root, SelectedCandidates: candidates})
		if len(doc.Runs) != 1 || len(doc.Runs[0].Results) != 2 ||
			doc.Runs[0].Results[0].Locations[0].PhysicalLocation.ArtifactLocation.URI != "a-cache" {
			t.Fatalf("results are missing or unstable: %+v", doc.Runs)
		}
	}
}
