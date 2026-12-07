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
	OK       bool         `json:"ok"`
	Files    int          `json:"files"`
	Excluded int          `json:"excluded"`
	Errors   []CheckError `json:"errors"`
}

// Check validates the map against the dots repo and data/gh catalog.
func Check(dotsRoot string, m *Map, cat *Catalog) (*CheckResult, error) {
	if err := m.Validate(); err != nil {
		return nil, err
	}

	res := &CheckResult{Errors: []CheckError{}}
	addErr := func(e CheckError) { res.Errors = append(res.Errors, e) }

	// 1. Every rule target must exist in data/gh.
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

	scopeMatches := make([]int, len(m.Scope))
	excludeMatches := make([]int, len(m.Exclude))
	ruleMatches := make([]int, len(m.Rules))

	err := walkFiles(dotsRoot, func(rel string) error {
		inScope := false
		for i, g := range m.Scope {
			ok, err := doublestar.Match(g, rel)
			if err != nil {
				return fmt.Errorf("match scope %q: %w", g, err)
			}
			if ok {
				inScope = true
				scopeMatches[i]++
			}
		}
		if !inScope {
			return nil
		}
		res.Files++

		excluded := false
		for i, g := range m.Exclude {
			ok, err := doublestar.Match(g, rel)
			if err != nil {
				return fmt.Errorf("match exclude %q: %w", g, err)
			}
			if ok {
				excluded = true
				excludeMatches[i]++
			}
		}
		if excluded {
			res.Excluded++
			return nil
		}

		idx, _, err := m.MatchRule(rel)
		if err != nil {
			addErr(CheckError{File: rel, Message: err.Error()})
			return nil
		}
		if idx < 0 {
			addErr(CheckError{File: rel, Message: "uncovered: no rule or exclude matches this file"})
			return nil
		}
		ruleMatches[idx]++

		return nil
	})
	if err != nil {
		return nil, err
	}

	for i, g := range m.Scope {
		if scopeMatches[i] == 0 {
			addErr(CheckError{Message: fmt.Sprintf("scope[%d] %q matches no files", i, g)})
		}
	}
	for i, g := range m.Exclude {
		if excludeMatches[i] == 0 {
			addErr(CheckError{Message: fmt.Sprintf("exclude[%d] %q matches no files", i, g)})
		}
	}
	for i, r := range m.Rules {
		if ruleMatches[i] == 0 {
			addErr(CheckError{Rule: strings.Join(r.Paths, ","), Message: fmt.Sprintf("rules[%d] matches no non-excluded files", i)})
		}
	}

	res.OK = len(res.Errors) == 0

	return res, nil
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
