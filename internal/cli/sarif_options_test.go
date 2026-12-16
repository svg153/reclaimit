package cli

import "testing"

func TestParseConfigSARIFFormat(t *testing.T) {
	cfg, err := ParseConfig([]string{"analyze", "--format", "sarif"})
	if err != nil {
		t.Fatalf("ParseConfig analyze SARIF: %v", err)
	}
	if cfg.Command != "analyze" || cfg.Format != "sarif" {
		t.Fatalf("ParseConfig() = command %q format %q, want analyze/sarif", cfg.Command, cfg.Format)
	}
}

func TestParseConfigRejectsSARIFOutsideAnalyze(t *testing.T) {
	for _, command := range []string{"clean", "classify", "tui"} {
		t.Run(command, func(t *testing.T) {
			if _, err := ParseConfig([]string{command, "--format", "sarif"}); err == nil {
				t.Fatalf("ParseConfig %s SARIF succeeded; want an error", command)
			}
		})
	}
}
