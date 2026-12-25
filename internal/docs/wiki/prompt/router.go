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
	pathPart   string
	unit       types.UnitType
	promptFile string
	mode       string
	domains    []string
}

// Prompt modes select non-default output-schema branches in _shared/common.txt.
const (
	// ModeQuickRepo is the nix-about adopt-or-skip repo verdict.
	ModeQuickRepo = "quick-repo"
	// ModeChat is the AI-chat timeline contract (no StructuredSummary).
	ModeChat = "chat"
)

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
		mode:       ModeQuickRepo,
	},
	// AI chat conversation pages are timelines, not article summaries. The
	// opencli route table routes these domains to the chat detail adapters; the
	// prompt follows the same URL paths.
	{
		name:       "ai-chat-conversation",
		domains:    []string{"chatgpt.com", "grok.com"},
		pathPart:   "/c/",
		unit:       types.UnitArticle,
		promptFile: "ai-chat.txt",
		mode:       ModeChat,
	},
	{
		name:       "deepseek-conversation",
		domains:    []string{"chat.deepseek.com"},
		pathPart:   "/a/chat/s/",
		unit:       types.UnitArticle,
		promptFile: "ai-chat.txt",
		mode:       ModeChat,
	},
}

// unitFallbacks is the baseline mapping: every URL that reaches the digest
// has a unit, so this table always resolves. Domain rows above override it.
var unitFallbacks = map[types.UnitType]string{
	types.UnitQnA:     "qna-summary.txt",
	types.UnitAnswer:  "answer-summary.txt",
	types.UnitArticle: "classify-json.txt",
}

// Selection is the full prompt choice: template file plus the mode passed to
// shared schema fragments. Both come from the same table row.
type Selection struct {
	File string
	Mode string
}

// Select returns the prompt template name for a URL and its processing unit.
// Kept for callers/tests that only need the filename.
func Select(rawURL string, unit types.UnitType) string {
	return SelectDetail(rawURL, unit).File
}

// SelectDetail returns the full prompt selection, including the schema mode.
// The first matching domain route wins; otherwise the unit fallback applies.
// An unknown unit falls back to the article template, matching the old
// promptForUnit behavior.
func SelectDetail(rawURL string, unit types.UnitType) Selection {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return Selection{File: fallbackFor(unit)}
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

		return Selection{File: r.promptFile, Mode: r.mode}
	}

	return Selection{File: fallbackFor(unit)}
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
