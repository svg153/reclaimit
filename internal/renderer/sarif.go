package renderer

import (
	"encoding/json"
	"net/url"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/svg153/reclaimit/internal/scanner"
)

const sarifSchemaURI = "https://raw.githubusercontent.com/oasis-tcs/sarif-spec/master/Schemata/sarif-schema-2.1.0.json"

type sarifDocument struct {
	Schema  string     `json:"$schema"`
	Version string     `json:"version"`
	Runs    []sarifRun `json:"runs"`
}

type sarifRun struct {
	Tool    sarifTool     `json:"tool"`
	Results []sarifResult `json:"results"`
}

type sarifTool struct {
	Driver sarifDriver `json:"driver"`
}

type sarifDriver struct {
	Name           string      `json:"name"`
	InformationURI string      `json:"informationUri"`
	Rules          []sarifRule `json:"rules"`
}

type sarifRule struct {
	ID                   string                 `json:"id"`
	Name                 string                 `json:"name"`
	ShortDescription     sarifMessage            `json:"shortDescription"`
	DefaultConfiguration sarifRuleConfiguration `json:"defaultConfiguration"`
}

type sarifRuleConfiguration struct {
	Level string `json:"level"`
}

type sarifResult struct {
	RuleID    string          `json:"ruleId"`
	Level     string          `json:"level"`
	Message   sarifMessage    `json:"message"`
	Locations []sarifLocation `json:"locations,omitempty"`
}

type sarifMessage struct {
	Text string `json:"text"`
}

type sarifLocation struct {
	PhysicalLocation sarifPhysicalLocation `json:"physicalLocation"`
}

type sarifPhysicalLocation struct {
	ArtifactLocation sarifArtifactLocation `json:"artifactLocation"`
}

type sarifArtifactLocation struct {
	URI string `json:"uri"`
}

func renderSARIF(report scanner.Report) (string, error) {
	results := make([]sarifResult, 0, len(report.SelectedCandidates))
	rules := make(map[string]sarifRule)
	for _, candidate := range report.SelectedCandidates {
		if candidate.CategoryKey == "" {
			continue
		}
		ruleID := "reclaimit/" + candidate.CategoryKey
		result := sarifResult{
			RuleID:  ruleID,
			Level:   "note",
			Message: sarifMessage{Text: "Repository hygiene candidate in category " + candidate.CategoryKey + "."},
		}
		if !report.Anonymous {
			uri, ok := sarifRelativeURI(report.Root, candidate.Path)
			if !ok {
				continue
			}
			result.Locations = []sarifLocation{{
				PhysicalLocation: sarifPhysicalLocation{
					ArtifactLocation: sarifArtifactLocation{URI: uri},
				},
			}}
		}
		results = append(results, result)
		rules[ruleID] = sarifRule{
			ID:               ruleID,
			Name:             candidate.CategoryKey,
			ShortDescription: sarifMessage{Text: "Developer disk hygiene candidate."},
			DefaultConfiguration: sarifRuleConfiguration{
				Level: "note",
			},
		}
	}
	sort.Slice(results, func(i, j int) bool {
		if results[i].RuleID != results[j].RuleID {
			return results[i].RuleID < results[j].RuleID
		}
		return sarifResultURI(results[i]) < sarifResultURI(results[j])
	})
	ruleIDs := make([]string, 0, len(rules))
	for id := range rules {
		ruleIDs = append(ruleIDs, id)
	}
	sort.Strings(ruleIDs)
	sortedRules := make([]sarifRule, 0, len(ruleIDs))
	for _, id := range ruleIDs {
		sortedRules = append(sortedRules, rules[id])
	}
	document := sarifDocument{
		Schema:  sarifSchemaURI,
		Version: "2.1.0",
		Runs: []sarifRun{{
			Tool: sarifTool{Driver: sarifDriver{
				Name:           "ReclaimIt",
				InformationURI: "https://github.com/svg153/reclaimit",
				Rules:          sortedRules,
			}},
			Results: results,
		}},
	}
	encoded, err := json.Marshal(document)
	if err != nil {
		return "", err
	}
	return string(encoded), nil
}

func sarifResultURI(result sarifResult) string {
	if len(result.Locations) == 0 {
		return result.Message.Text
	}
	return result.Locations[0].PhysicalLocation.ArtifactLocation.URI
}

func sarifRelativeURI(root, candidate string) (string, bool) {
	if root == "" || candidate == "" {
		return "", false
	}
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return "", false
	}
	candidateAbs, err := filepath.Abs(candidate)
	if err != nil {
		return "", false
	}
	relative, err := filepath.Rel(rootAbs, candidateAbs)
	if err != nil {
		return "", false
	}
	relative = filepath.Clean(relative)
	if relative == "." || relative == ".." || filepath.IsAbs(relative) || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return "", false
	}
	normalized := filepath.ToSlash(relative)
	if normalized == "" || normalized == "." || !utf8.ValidString(normalized) {
		return "", false
	}
	escaped := (&url.URL{Path: normalized}).EscapedPath()
	if escaped == "" || strings.HasPrefix(escaped, "/") {
		return "", false
	}
	if separator := strings.IndexByte(escaped, '/'); separator < 0 {
		escaped = strings.ReplaceAll(escaped, ":", "%3A")
	} else {
		escaped = strings.ReplaceAll(escaped[:separator], ":", "%3A") + escaped[separator:]
	}
	return escaped, true
}
