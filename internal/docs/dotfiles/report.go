package dotfiles

import (
	"os"
	"strings"

	"github.com/xbpk3t/docs-alfred/pkg/checkutil"
	"github.com/xbpk3t/docs-alfred/pkg/output"
)

// FormatText returns the full text report for a DiffResult.
func FormatText(r *DiffResult) string {
	var b strings.Builder
	b.WriteString((&checkutil.Result{Issues: r.Issues}).ReportResult("dotfiles check"))
	b.WriteString(FormatCompact(r))
	return b.String()
}

// FormatJSON returns the JSON-serializable structure for a DiffResult.
func FormatJSON(r *DiffResult) map[string]any {
	return map[string]any{
		"name":     "dotfiles check",
		"ok":       !checkutil.HasErrors(r.Issues),
		"issues":   r.Issues,
		"category": r.Category,
		"summary":  r.Summary,
	}
}

// WriteOutput writes the result in the given format to stdout.
func WriteOutput(format string, r *DiffResult) error {
	if format == output.FormatJSON {
		return output.WriteJSON(FormatJSON(r))
	}
	return writeString(FormatText(r))
}

func writeString(s string) error {
	_, err := os.Stdout.WriteString(s)
	return err
}
