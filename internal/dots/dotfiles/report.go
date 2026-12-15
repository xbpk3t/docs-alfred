package dotfiles

import (
	"strings"

	"github.com/xbpk3t/docs-alfred/pkg/checkutil"
)

// ReportName is the section label used by `dots check`.
const ReportName = "categories"

// FormatText returns the text report for a DiffResult.
func FormatText(r *DiffResult) string {
	var b strings.Builder
	b.WriteString((&checkutil.Result{Issues: r.Issues}).ReportResult(ReportName))
	b.WriteString(FormatCompact(r))
	return b.String()
}

// FormatJSON returns the JSON-serializable structure for a DiffResult.
func FormatJSON(r *DiffResult) map[string]any {
	return map[string]any{
		"name":     ReportName,
		"ok":       !checkutil.HasErrors(r.Issues),
		"issues":   r.Issues,
		"category": r.Category,
		"summary":  r.Summary,
	}
}
