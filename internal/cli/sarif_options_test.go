package cli

import "testing"

func TestParseConfigSARIFFormat(t *testing.T) {
	for _, tc := range []struct {
		command string
		wantErr bool
	}{{"analyze", false}, {"clean", true}, {"classify", true}, {"tui", true}} {
		t.Run(tc.command, func(t *testing.T) {
			_, err := ParseConfig([]string{tc.command, "--format", "sarif"})
			if (err != nil) != tc.wantErr {
				t.Fatalf("ParseConfig SARIF error = %v, wantErr %v", err, tc.wantErr)
			}
		})
	}
}
