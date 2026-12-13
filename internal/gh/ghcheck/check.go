// Package ghcheck validates data/gh YAML against the embedded gh JSON Schema.
package ghcheck

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/goccy/go-yaml/ast"
	yamlparser "github.com/goccy/go-yaml/parser"
	"github.com/xbpk3t/docs-alfred/internal/gh/model/gh"
	"github.com/xbpk3t/docs-alfred/internal/gh/schema"
	"github.com/xbpk3t/docs-alfred/pkg/checkutil"
	"github.com/xbpk3t/docs-alfred/pkg/fileutil"
	"github.com/xbpk3t/docs-alfred/pkg/schemacheck"
	"github.com/xbpk3t/docs-alfred/pkg/yamlutil"
)

// Allowed topic.kind values for data/gh. Shared with index.TopicCatalog; the
// enum itself lives in gh.schema.json and is surfaced via the generated
// gh.TopicKind constants, so these derive from it rather than duplicating
// the literals.
const (
	KindMechanism = string(gh.TopicKindMech)
	KindType      = string(gh.TopicKindType)
	KindRepo      = string(gh.TopicKindRepo)
	KindTools     = string(gh.TopicKindTools)
	KindTemp      = string(gh.TopicKindTemp)

	// MaxTopicsPerSection is the max topics allowed under one section type.
	MaxTopicsPerSection = 30
)

// CheckResult holds gh validation issues.
type CheckResult struct {
	Issues []checkutil.Issue
}

// CheckOptions controls gh check behavior.
type CheckOptions struct {
	// IncludeHidden reports whether hidden (dot-prefixed) YAML files are checked.
	// By default hidden files are ignored.
	IncludeHidden bool
}

// RunCheck validates all YAML files under ghRoot against the embedded gh
// RunCheckWithOptions validates gh YAML against the embedded gh JSON Schema,
// optionally including hidden (dot-prefixed) files.
func RunCheckWithOptions(ghRoot string, opts CheckOptions) (*CheckResult, error) {
	sch, err := schemacheck.CompileBytes(schema.Gh)
	if err != nil {
		return nil, fmt.Errorf("compile gh schema: %w", err)
	}

	files, err := fileutil.ListYAMLFilesRecursive(ghRoot, fileutil.ListOptions{IncludeHidden: opts.IncludeHidden})
	if err != nil {
		return nil, fmt.Errorf("list gh yaml under %s: %w", ghRoot, err)
	}

	var issues []checkutil.Issue
	for _, file := range files {
		issues = append(issues, schemacheck.CheckFile(file, sch, nil)...)
		issues = append(issues, duplicateTopicIssues(ghRoot, file)...)
	}

	return &CheckResult{Issues: issues}, nil
}

// duplicateTopicIssues reports topic names repeated within a single YAML file.
// The same topic name in another file is legal (e.g. security exists in several
// categories), so duplicates are only compared per file.
func duplicateTopicIssues(ghRoot, file string) []checkutil.Issue {
	data, err := os.ReadFile(file)
	if err != nil || strings.TrimSpace(string(data)) == "" {
		return nil
	}

	// A YAML parse failure is already reported by the schema check above.
	parsed, err := yamlparser.ParseBytes(data, 0)
	if err != nil {
		return nil
	}

	lines, order := collectTopicLines(parsed.Docs)
	rel := ghRelativePath(ghRoot, file)

	var issues []checkutil.Issue
	for _, name := range order {
		occurrences := lines[name]
		if len(occurrences) < 2 {
			continue
		}
		issues = append(issues, checkutil.Issue{
			File:     rel,
			Line:     occurrences[0],
			Severity: checkutil.SeverityError,
			Message: fmt.Sprintf("duplicate topic %q appears %d times in this file (lines %s)",
				name, len(occurrences), joinInts(occurrences)),
		})
	}

	return issues
}

// collectTopicLines maps each topic name to its source lines, keeping the
// first-seen order so issue output is stable.
func collectTopicLines(docs []*ast.DocumentNode) (map[string][]int, []string) {
	lines := make(map[string][]int)
	var order []string
	for _, doc := range docs {
		if doc == nil || doc.Body == nil {
			continue
		}
		seq, ok := yamlutil.Sequence(doc.Body)
		if !ok {
			continue
		}
		for _, item := range seq.Values {
			mapping, ok := yamlutil.Mapping(item)
			if !ok {
				continue
			}
			name, ok := yamlutil.String(yamlutil.MappingValue(mapping, "topic"))
			if !ok {
				continue
			}
			name = strings.TrimSpace(name)
			if name == "" {
				continue
			}
			if _, seen := lines[name]; !seen {
				order = append(order, name)
			}
			lines[name] = append(lines[name], yamlutil.NodeLine(item))
		}
	}
	return lines, order
}

func ghRelativePath(root, file string) string {
	if rel, err := filepath.Rel(root, file); err == nil {
		return rel
	}
	return file
}

func joinInts(values []int) string {
	parts := make([]string, len(values))
	for i, v := range values {
		parts[i] = fmt.Sprintf("%d", v)
	}

	return strings.Join(parts, ", ")
}
