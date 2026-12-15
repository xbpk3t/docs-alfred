package dotfiles

import (
	"fmt"
	"slices"
	"sort"

	"github.com/xbpk3t/docs-alfred/pkg/checkutil"
)

// CatDiff is the category-level diff between data/gh tag dirs and the
// deployment category dirs under dots' home/base and home/core.
type CatDiff struct {
	Shared []string          `json:"shared"`
	DfOnly []string          `json:"dfOnly"`
	GhOnly []string          `json:"ghOnly"`
	Issues []checkutil.Issue `json:"-"`
}

// DiffResult is the dotfiles check result.
type DiffResult struct {
	Summary  map[string]any    `json:"summary"`
	Category CatDiff           `json:"category"`
	Issues   []checkutil.Issue `json:"issues"`
}

// DiffCategories compares directory names only.
//
// Direction: data/gh is the knowledge superset, dots is a subset.
//   - df-only (a dots category dir without a data/gh tag) is the drift this
//     check exists for: rename the directory or add the tag;
//   - gh-only (a data/gh tag without a dots dir) is normal — algo/app/... are
//     knowledge-only shelves and no deployment dir is expected.
//
// Package names, nixpkgs attribute names and installation facts are
// deliberately out of scope: the two axes (deployment layer vs knowledge
// domain) do not share that granularity.
func DiffCategories(ghCats, dfCats []string) CatDiff {
	ghSet := make(map[string]bool, len(ghCats))
	for _, c := range ghCats {
		ghSet[c] = true
	}
	dfSet := make(map[string]bool, len(dfCats))
	for _, c := range dfCats {
		dfSet[c] = true
	}

	var diff CatDiff
	allCats := make(map[string]bool, len(ghCats)+len(dfCats))
	for c := range ghSet {
		allCats[c] = true
	}
	for c := range dfSet {
		allCats[c] = true
	}

	for cat := range allCats {
		inGh := ghSet[cat]
		inDf := dfSet[cat]

		switch {
		case inGh && inDf:
			diff.Shared = append(diff.Shared, cat)
		case inDf && !inGh:
			diff.DfOnly = append(diff.DfOnly, cat)
			diff.Issues = append(diff.Issues, checkutil.Issue{
				File:     "category:" + cat,
				Severity: checkutil.SeverityError,
				Message:  fmt.Sprintf("dotfiles category %q has no matching data/gh tag — rename the directory or add the tag", cat),
			})
		case inGh && !inDf:
			diff.GhOnly = append(diff.GhOnly, cat)
		}
	}

	slices.Sort(diff.Shared)
	slices.Sort(diff.DfOnly)
	slices.Sort(diff.GhOnly)
	sort.Slice(diff.Issues, func(i, j int) bool {
		return diff.Issues[i].Message < diff.Issues[j].Message
	})

	return diff
}

// NewResult builds the check result from a category diff.
func NewResult(cat *CatDiff) *DiffResult {
	return &DiffResult{
		Issues:   cat.Issues,
		Category: *cat,
		Summary: map[string]any{
			"shared": len(cat.Shared),
			"dfOnly": len(cat.DfOnly),
			"ghOnly": len(cat.GhOnly),
		},
	}
}

// FormatCompact returns the one-line summary.
// gh-only is informational: data/gh is the full set, dots is a subset.
func FormatCompact(r *DiffResult) string {
	return fmt.Sprintf(
		"categories shared=%d df-only=%d gh-only=%d\n",
		len(r.Category.Shared), len(r.Category.DfOnly), len(r.Category.GhOnly),
	)
}
