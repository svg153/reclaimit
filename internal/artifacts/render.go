package artifacts

import (
	"encoding/json"
	"fmt"
	"io"
	"text/tabwriter"
)

// Render writes the report as plain text ("plain") or JSON ("json").
func Render(w io.Writer, report Report, format string) error {
	switch format {
	case "", "plain", "text":
		return renderPlain(w, report)
	case "json":
		return renderJSON(w, report)
	default:
		return fmt.Errorf("unsupported format %q: use plain or json", format)
	}
}

func renderJSON(w io.Writer, report Report) error {
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return fmt.Errorf("encoding classify report: %w", err)
	}
	_, err = fmt.Fprintf(w, "%s\n", data)
	return err
}

func renderPlain(w io.Writer, report Report) error {
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	if _, err := fmt.Fprintln(tw, "PATH\tSIZE\tVERDICT\tREASON"); err != nil {
		return err
	}
	for _, entry := range report.Entries {
		if _, err := fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", entry.Path, humanizeBytes(entry.Bytes), entry.Verdict, entry.Reason); err != nil {
			return err
		}
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	_, err := fmt.Fprintf(w, "\nRoot: %s\n", report.Root)
	if err != nil {
		return err
	}
	for _, summary := range report.Summaries {
		if summary.Count == 0 {
			continue
		}
		if _, err := fmt.Fprintf(w, "%s: %d dir(s), %s\n", summary.Verdict, summary.Count, humanizeBytes(summary.Bytes)); err != nil {
			return err
		}
	}
	if len(report.Entries) == 0 {
		_, err := fmt.Fprintln(w, "No git worktrees or clones found.")
		return err
	}
	return nil
}

func humanizeBytes(bytes int64) string {
	units := []string{"B", "KiB", "MiB", "GiB", "TiB"}
	if bytes == 0 {
		return "0 B"
	}
	idx := 0
	size := float64(bytes)
	for size >= 1024 && idx < len(units)-1 {
		size /= 1024
		idx++
	}
	if idx == 0 {
		return fmt.Sprintf("%d %s", int(size), units[idx])
	}
	return fmt.Sprintf("%.1f %s", size, units[idx])
}
