package adr

import (
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/xbpk3t/docs-alfred/pkg/fileutil"
)

// WriteResultText writes a markdown-ish result bundle.
func WriteResultText(w io.Writer, res *Result) error {
	var b strings.Builder
	b.WriteString("# dots adr\n")
	if res.DocsRoot != "" {
		fmt.Fprintf(&b, "docs-root: %s\n", res.DocsRoot)
	}
	if len(res.Matches) > 0 {
		b.WriteString("\nmatched:\n")
		for _, m := range res.Matches {
			if m.Excluded {
				fmt.Fprintf(&b, "- %s (excluded: no ADR expected)\n", m.Path)
				continue
			}
			fmt.Fprintf(&b, "- %s -> %s\n", m.Path, strings.Join(m.Topics, ", "))
		}
	}
	if len(res.Topics) == 0 {
		b.WriteString("\n(no topics)\n")
		_, err := io.WriteString(w, b.String())
		return err
	}
	for _, t := range res.Topics {
		fmt.Fprintf(&b, "\n## %s/%s/%s (%d records)\n", t.Tag, t.Type, t.Topic, len(t.Records))
		if len(t.Records) == 0 {
			b.WriteString("(no records)\n")
			continue
		}
		for _, r := range t.Records {
			fmt.Fprintf(&b, "\n### %s", r.Date)
			if r.Tpc != "" {
				fmt.Fprintf(&b, " — %s", r.Tpc)
			}
			b.WriteString("\n")
			if r.Des != "" {
				b.WriteString(strings.TrimRight(r.Des, "\n"))
				b.WriteString("\n")
			}
			if r.URL != "" {
				fmt.Fprintf(&b, "url: %s\n", r.URL)
			}
			if r.Score != nil {
				fmt.Fprintf(&b, "score: %d\n", *r.Score)
			}
		}
	}

	_, err := io.WriteString(w, b.String())
	return err
}

// WriteResultJSON writes the result as indented JSON.
func WriteResultJSON(w io.Writer, res *Result) error {
	return writeJSON(w, res)
}

// WriteListText writes the map topic index.
func WriteListText(w io.Writer, res *ListResult) error {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	if _, err := fmt.Fprintln(tw, "TOPIC\tRECORDS\tLATEST"); err != nil {
		return err
	}
	for _, t := range res.Topics {
		if _, err := fmt.Fprintf(tw, "%s/%s/%s\t%d\t%s\n", t.Tag, t.Type, t.Topic, t.Records, t.Latest); err != nil {
			return err
		}
	}

	return tw.Flush()
}

// WriteListJSON writes the list as indented JSON.
func WriteListJSON(w io.Writer, res *ListResult) error {
	return writeJSON(w, res)
}

// WriteCheckText writes the check summary and errors.
func WriteCheckText(w io.Writer, res *CheckResult) error {
	var b strings.Builder
	if res.OK {
		fmt.Fprintf(&b, "OK: %d files, %d excluded\n", res.Files, res.Excluded)
	} else {
		fmt.Fprintf(&b, "FAIL: %d error(s)\n", len(res.Errors))
		for _, e := range res.Errors {
			switch {
			case e.File != "":
				fmt.Fprintf(&b, "ERROR %s: %s\n", e.File, e.Message)
			case e.Rule != "":
				fmt.Fprintf(&b, "ERROR rule[%s]: %s\n", e.Rule, e.Message)
			default:
				fmt.Fprintf(&b, "ERROR: %s\n", e.Message)
			}
		}
	}
	_, err := io.WriteString(w, b.String())
	return err
}

// WriteCheckJSON writes the check result as indented JSON.
func WriteCheckJSON(w io.Writer, res *CheckResult) error {
	return writeJSON(w, res)
}

func writeJSON(w io.Writer, v any) error {
	data, err := fileutil.MarshalJSON(v)
	if err != nil {
		return fmt.Errorf("marshal json: %w", err)
	}
	_, err = w.Write(append(data, '\n'))

	return err
}
