package workspaceops

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/adrg/frontmatter"
	wikitypes "github.com/xbpk3t/docs-alfred/internal/docs/wiki/types"
	"github.com/xbpk3t/docs-alfred/pkg/checkutil"
)

// wikiFrontmatter represents the OKF v0.1 frontmatter fields expected in wiki .md files.
// Source, Session, Model, Issue, and Score are optional fields written by the CLI
// pipelines (ccx session export etc.) or edited manually; they are parsed for
// forward-compat but are never required.
type wikiFrontmatter struct {
	Title   string `yaml:"title"`
	Date    string `yaml:"date"`
	Source  string `yaml:"source"`
	Type    string `yaml:"type"`
	Session string `yaml:"session"`
	Model   string `yaml:"model"`
	Issue   string `yaml:"issue"`
	Score   int    `yaml:"score"`
}

// RunWikiCheckOKF validates OKF v0.1 frontmatter compliance on all wiki .md files.
// Entries live flat at <tag>/<type>/file.md, so depth-2 files are validated as
// OKF entries (log.md included, via its artifact binding). Depth-3+ dirs are
// free-form sub-groupings (mihomo/, qa-grok/, …) and are not checked.
func RunWikiCheckOKF(wikiRoot string) ([]checkutil.Issue, error) {
	var issues []checkutil.Issue
	err := filepath.WalkDir(wikiRoot, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			issues = append(issues, checkutil.Issue{
				File:     slashRel(wikiRoot, path),
				Severity: checkutil.SeverityError,
				Message:  fmt.Sprintf("walk error: %v", walkErr),
			})

			return nil
		}
		if d.IsDir() || filepath.Ext(path) != ".md" {
			return nil
		}
		rel := slashRel(wikiRoot, path)
		// Transcript productions (…/transcript/*.md) are pipeline artifacts,
		// not OKF wiki content: skip them entirely, check or stats.
		if checkutil.HasSegmentDir(rel, wikitypes.ArtifactDir) {
			return nil
		}
		depth := strings.Count(rel, "/")
		base := d.Name()

		// Fixed-name artifacts (summary.md / log.md) are only legal at the one
		// depth they aggregate at: log.md is the type-level (depth-2) log,
		// summary.md stays per-topic (depth-3). Anywhere else is a structural
		// violation, not validated as content; at the right depth it is checked
		// like any other entry.
		if art, ok := topicArtifacts[base]; ok {
			if depth != art.depth {
				issues = append(issues, checkutil.Issue{
					File:     rel,
					Severity: checkutil.SeverityError,
					Message:  fmt.Sprintf("%s only allowed at %s: %s", base, art.loc, rel),
				})
				return nil
			}
			issues = append(issues, checkFile(path, rel)...)

			return nil
		}

		switch depth {
		case 2:
			// Type-level entry — check OKF v0.1 frontmatter compliance.
			issues = append(issues, checkFile(path, rel)...)
		default:
			// Depth 0/1 (pipeline artifacts, category-level rogue) and 3+
			// free-form sub-groupings — skip.
		}

		return nil
	})

	return issues, err
}

// checkFile validates OKF frontmatter in a single wiki .md file.
func checkFile(path, rel string) []checkutil.Issue {
	return checkOKFFile(path, rel, expectedTypeFor)
}

// checkOKFFile validates OKF v0.1 frontmatter in a single .md file, enforcing
// the name/location → type binding that expectedType derives ("" → no binding).
// Shared by the wiki checker (summary→digest, log→log) and the blog checker
// (every post → blog), so the OKF field rules live in one place.
func checkOKFFile(path, rel string, expectedType func(string) string) []checkutil.Issue {
	data, err := os.ReadFile(path)
	if err != nil {
		return []checkutil.Issue{{
			File:     rel,
			Severity: checkutil.SeverityError,
			Message:  fmt.Sprintf("read error: %v", err),
		}}
	}

	var fm wikiFrontmatter
	body, err := frontmatter.Parse(bytes.NewReader(data), &fm)
	if err != nil {
		return []checkutil.Issue{{
			File:     rel,
			Severity: checkutil.SeverityError,
			Message:  fmt.Sprintf("parse frontmatter: %v", err),
		}}
	}
	if len(body) == len(data) {
		return []checkutil.Issue{{
			File:     rel,
			Severity: checkutil.SeverityError,
			Message:  "missing frontmatter",
		}}
	}

	var issues []checkutil.Issue
	issues = append(issues, checkRequiredFields(&fm, rel)...)
	issues = append(issues, checkDateFormat(fm.Date, rel)...)
	issues = append(issues, checkTypeValidity(fm.Type, rel)...)
	if expected := expectedType(rel); expected != "" && strings.TrimSpace(fm.Type) != "" && fm.Type != expected {
		issues = append(issues, checkutil.Issue{
			File:     rel,
			Severity: checkutil.SeverityError,
			Message:  fmt.Sprintf("type does not match file: %s must have type=%s (got %s)", rel, expected, fm.Type),
		})
	}

	return issues
}

// checkRequiredFields checks that title, date, and type are all non-empty.
// Source is optional (forward-compat), like session/model: entries such as
// hand-written notes, digests, or inbox seeds may not have a meaningful source.
func checkRequiredFields(fm *wikiFrontmatter, rel string) []checkutil.Issue {
	var issues []checkutil.Issue
	if strings.TrimSpace(fm.Title) == "" {
		issues = append(issues, checkutil.Issue{
			File:     rel,
			Severity: checkutil.SeverityError,
			Message:  "missing required field: title",
		})
	}
	if strings.TrimSpace(fm.Date) == "" {
		issues = append(issues, checkutil.Issue{
			File:     rel,
			Severity: checkutil.SeverityError,
			Message:  "missing required field: date",
		})
	}
	if strings.TrimSpace(fm.Type) == "" {
		issues = append(issues, checkutil.Issue{
			File:     rel,
			Severity: checkutil.SeverityError,
			Message:  "missing required field: type",
		})
	}

	return issues
}

// checkDateFormat validates that the date field matches YYYY-MM-DD format.
func checkDateFormat(date, rel string) []checkutil.Issue {
	if date == "" {
		return nil
	}
	if !checkutil.DateFullPattern.MatchString(date) {
		return []checkutil.Issue{{
			File:     rel,
			Severity: checkutil.SeverityError,
			Message:  fmt.Sprintf("invalid date format: %s (expected YYYY-MM-DD)", date),
		}}
	}

	return nil
}

// checkTypeValidity validates that the type field is a valid wiki entry type.
// The allowlist lives in wikitypes.EntryTypes; this checker must not keep a
// second copy.
func checkTypeValidity(typeVal, rel string) []checkutil.Issue {
	if typeVal == "" {
		return nil
	}
	if !wikitypes.IsEntryType(typeVal) {
		return []checkutil.Issue{{
			File:     rel,
			Severity: checkutil.SeverityError,
			Message:  "invalid OKF type: " + typeVal,
		}}
	}

	return nil
}

// topicArtifact is a fixed-name aggregate file: the single depth it may live
// at, plus the human-readable form of that location for error messages.
// The frontmatter type binding (name→OKF type) lives in
// wikitypes.ArtifactTypeFor, shared with the write layer; only the structural
// placement depth is a checker concern, so an artifact's depth can't drift
// from its placement rule. The map keys on the same shared names.
type topicArtifact struct {
	loc   string
	depth int
}

var topicArtifacts = map[string]topicArtifact{
	wikitypes.SummaryFile: {depth: 3, loc: "<tag>/<type>/<topic>/"},
	wikitypes.LogFile:     {depth: 2, loc: "<tag>/<type>/"},
}

// expectedTypeFor returns the frontmatter type the file's name/location
// requires, or "" when there is no binding:
//
//	summary→digest, log→log
func expectedTypeFor(rel string) string {
	base := filepath.Base(rel)
	if _, ok := topicArtifacts[base]; ok {
		return string(wikitypes.ArtifactTypeFor(base))
	}
	return ""
}

// slashRel returns a relative path with forward slashes.
func slashRel(root, path string) string {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return filepath.ToSlash(path)
	}

	return filepath.ToSlash(rel)
}
