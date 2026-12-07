package adr

import (
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"

	"github.com/bmatcuk/doublestar/v4"
)

// CheckError is one L1 map violation.
type CheckError struct {
	File    string `json:"file,omitempty"`
	Rule    string `json:"rule,omitempty"`
	Message string `json:"message"`
}

// CheckResult is the outcome of `dots adr --check`.
type CheckResult struct {
	Errors   []CheckError `json:"errors"`
	Files    int          `json:"files"`
	Excluded int          `json:"excluded"`
	OK       bool         `json:"ok"`
}

// Check validates the map against the dots repo and data/gh catalog.
func Check(dotsRoot string, m *Map, cat *Catalog) (*CheckResult, error) {
	if err := m.Validate(); err != nil {
		return nil, err
	}

	res := &CheckResult{Errors: []CheckError{}}
	addErr := func(e CheckError) { res.Errors = append(res.Errors, e) }

	checkRuleTopics(m, cat, addErr)

	cov := newCoverage(m)
	err := walkFiles(dotsRoot, func(rel string) error { return cov.visit(rel, m, res, addErr) })
	if err != nil {
		return nil, err
	}
	cov.report(m, addErr)

	res.OK = len(res.Errors) == 0

	return res, nil
}

// checkRuleTopics verifies that every rule target exists in data/gh.
func checkRuleTopics(m *Map, cat *Catalog, addErr func(CheckError)) {
	for i, rule := range m.Rules {
		for _, raw := range rule.Topics {
			k, err := ResolveTopic(raw, m.Defaults)
			if err != nil {
				addErr(CheckError{Rule: strings.Join(rule.Paths, ","), Message: err.Error()})
				continue
			}
			if _, ok := cat.Lookup(k); !ok {
				addErr(CheckError{
					Rule:    strings.Join(rule.Paths, ","),
					Message: fmt.Sprintf("rules[%d]: topic %s not found in data/gh", i, k),
				})
			}
		}
	}
}

// coverage counts how often each scope/exclude/rule entry matched a file, so
// stale entries can be reported after the walk.
type coverage struct {
	scope   []int
	exclude []int
	rules   []int
}

func newCoverage(m *Map) *coverage {
	return &coverage{
		scope:   make([]int, len(m.Scope)),
		exclude: make([]int, len(m.Exclude)),
		rules:   make([]int, len(m.Rules)),
	}
}

func (c *coverage) visit(rel string, m *Map, res *CheckResult, addErr func(CheckError)) error {
	inScope, err := countMatches(m.Scope, rel, "scope", c.scope)
	if err != nil {
		return err
	}
	if !inScope {
		return nil
	}
	res.Files++

	excluded, err := countMatches(m.Exclude, rel, "exclude", c.exclude)
	if err != nil {
		return err
	}
	if excluded {
		res.Excluded++
		return nil
	}

	idx, _, err := m.MatchRule(rel)
	if err != nil {
		addErr(CheckError{File: rel, Message: err.Error()})
		return nil //nolint:nilerr // a bad match is a check finding, not a walk failure
	}
	if idx < 0 {
		addErr(CheckError{File: rel, Message: "uncovered: no rule or exclude matches this file"})
		return nil
	}
	c.rules[idx]++

	return nil
}

func (c *coverage) report(m *Map, addErr func(CheckError)) {
	for i, g := range m.Scope {
		if c.scope[i] == 0 {
			addErr(CheckError{Message: fmt.Sprintf("scope[%d] %q matches no files", i, g)})
		}
	}
	for i, g := range m.Exclude {
		if c.exclude[i] == 0 {
			addErr(CheckError{Message: fmt.Sprintf("exclude[%d] %q matches no files", i, g)})
		}
	}
	for i, r := range m.Rules {
		if c.rules[i] == 0 {
			addErr(CheckError{Rule: strings.Join(r.Paths, ","), Message: fmt.Sprintf("rules[%d] matches no non-excluded files", i)})
		}
	}
}

// countMatches reports whether rel matches any glob, incrementing each
// matching glob's counter.
func countMatches(globs []string, rel, kind string, counts []int) (bool, error) {
	matched := false
	for i, g := range globs {
		ok, err := doublestar.Match(g, rel)
		if err != nil {
			return false, fmt.Errorf("match %s %q: %w", kind, g, err)
		}
		if ok {
			matched = true
			counts[i]++
		}
	}

	return matched, nil
}

// walkFiles walks dotsRoot, skipping generated/venv dirs, and yields
// slash-separated relative paths.
func walkFiles(root string, fn func(rel string) error) error {
	return filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return relErr
		}
		if rel == "." {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if shouldSkipDir(d.Name(), rel) {
				return filepath.SkipDir
			}

			return nil
		}

		return fn(rel)
	})
}

func shouldSkipDir(name, rel string) bool {
	switch name {
	case ".git", ".worktrees", ".direnv", "node_modules", "apm_modules":
		return true
	}
	if strings.HasPrefix(name, "result") {
		return true
	}
	// Never descend into nested worktrees even if they are renamed.
	return strings.HasPrefix(rel, ".worktrees/")
}
