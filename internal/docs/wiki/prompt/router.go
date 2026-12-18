package prompt

import (
	"net/url"
	"strings"

	"github.com/xbpk3t/docs-alfred/internal/docs/wiki/types"
)

// route maps a URL and unit to a prompt template. Fields are additive: a
// route matches when every non-empty constraint matches. domain/path match
// against the parsed URL, so query strings and path substrings cannot spoof a
// host. This table is the single source of truth for prompt selection —
// add a row + a .txt in prompts/ to support a new domain, no selector changes.
type route struct {
	name       string
	domains    []string
	pathPart   string
	unit       types.UnitType
	promptFile string
}

// routes is ordered by specificity: domain-specific rows first, then the
// unit-based fallbacks. Keep the most constrained row at the top.
var routes = []route{
	// nix-about is a repo analysis where the reader wants a quick "should I
	// adopt this nix tool" verdict, not a deep technical summary.
	{
		name:       "nix-about-repo",
		domains:    []string{"github.com", "gitlab.com"},
		pathPart:   "/nix-about",
		unit:       types.UnitArticle,
		promptFile: "nix-repo.txt",
	},
}

// unitFallbacks is the baseline mapping: every URL that reaches the digest
// has a unit, so this table always resolves. Domain rows above override it.
var unitFallbacks = map[types.UnitType]string{
	types.UnitQnA:     "qna-summary.txt",
	types.UnitAnswer:  "answer-summary.txt",
	types.UnitArticle: "classify-json.txt",
}

// Select returns the prompt template for a URL and its processing unit.
// The first matching domain route wins; otherwise the unit fallback applies.
// An unknown unit falls back to the article template, matching the old
// promptForUnit behavior.
func Select(rawURL string, unit types.UnitType) string {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return fallbackFor(unit)
	}
	host := strings.ToLower(parsed.Hostname())
	path := parsed.Path

	for _, r := range routes {
		if r.unit != "" && r.unit != unit {
			continue
		}
		if len(r.domains) > 0 && !domainMatches(host, r.domains) {
			continue
		}
		if r.pathPart != "" && !strings.Contains(path, r.pathPart) {
			continue
		}

		return r.promptFile
	}

	return fallbackFor(unit)
}

func domainMatches(host string, domains []string) bool {
	for _, d := range domains {
		if host == d || strings.HasSuffix(host, "."+d) {
			return true
		}
	}

	return false
}

func fallbackFor(unit types.UnitType) string {
	if name, ok := unitFallbacks[unit]; ok {
		return name
	}

	return unitFallbacks[types.UnitArticle]
}
