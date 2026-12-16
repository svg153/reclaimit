package cli

import "testing"

func TestParseDockerProviderCommand(t *testing.T) {
	cfg, err := ParseConfig([]string{"providers", "docker", "--format", "json"})
	if err != nil || cfg.Command != "providers-docker" || cfg.Format != "json" {
		t.Fatalf("provider config = %+v, %v", cfg, err)
	}
	cfg, err = ParseConfig([]string{"providers", "docker", "--help"})
	if err != nil || cfg.Command != "help" || cfg.HelpTopic != "providers-docker" {
		t.Fatalf("provider help = %+v, %v", cfg, err)
	}
}

func TestParseProvidersRejectsUnknownProviderAndFormat(t *testing.T) {
	for _, args := range [][]string{{"providers"}, {"providers", "unknown"}, {"providers", "docker", "--format", "markdown"}} {
		if _, err := ParseConfig(args); err == nil {
			t.Errorf("ParseConfig(%v) unexpectedly succeeded", args)
		}
	}
}
