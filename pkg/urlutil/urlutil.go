package urlutil

import (
	"fmt"
	"net/url"
	"slices"
	"strings"
	"unicode"

	"github.com/PuerkitoBio/purell"
	"golang.org/x/net/publicsuffix"
)

// GitHubRepo identifies a GitHub repository by owner and repository name.
type GitHubRepo struct {
	Owner string
	Name  string
}

// Platform identifies the software family behind a source-code host. It is
// used to pick the URL grammar, not to change display or fetching behavior.
type Platform string

// Supported source-code platforms.
const (
	PlatformGitHub  Platform = "github"
	PlatformGitLab  Platform = "gitlab"
	PlatformForgejo Platform = "forgejo"
	PlatformGitea   Platform = "gitea"
	PlatformUnknown Platform = "unknown"
)

// builtinSourceRepoHosts is the strict allowlist used by SourceRepo (and by
// rss2nl's candidate classification). Catalog consumers that intentionally
// accept curated project links use their own permissive parser instead.
var builtinSourceRepoHosts = map[string]Platform{
	"github.com":   PlatformGitHub,
	"gitlab.com":   PlatformGitLab,
	"codeberg.org": PlatformForgejo,
	"gitea.com":    PlatformGitea,
}

// Repo identifies a hosted source-code repository by host, namespace, and
// name. Namespace is the full owner/group path: "owner" on GitHub/Gitea,
// "group/subgroup" on GitLab.
type Repo struct {
	Host      string
	Namespace string
	Name      string
	Platform  Platform
}

// Normalize canonicalizes a URL for comparison and persistence keys.
func Normalize(rawURL string) string {
	normalized, err := purell.NormalizeURLString(rawURL,
		purell.FlagLowercaseScheme|
			purell.FlagLowercaseHost|
			purell.FlagRemoveDefaultPort|
			purell.FlagRemoveDotSegments|
			purell.FlagRemoveFragment|
			purell.FlagRemoveDuplicateSlashes|
			purell.FlagSortQuery)
	if err != nil {
		return strings.TrimRight(rawURL, "/")
	}

	return strings.TrimRight(normalized, "/")
}

// ValidateURL checks a URL for common agent-hallucinated or adversarial patterns.
// It rejects: non-http(s) schemes, embedded userinfo (@), and control characters.
// Returns nil if the URL is safe to use.
func ValidateURL(rawURL string) error {
	if rawURL == "" {
		return fmt.Errorf("empty URL")
	}

	parsed, err := url.Parse(rawURL)
	if err != nil {
		return fmt.Errorf("invalid URL: %w", err)
	}

	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return fmt.Errorf("unsupported scheme %q (only http/https allowed)", parsed.Scheme)
	}

	if parsed.User != nil {
		return fmt.Errorf("URL must not contain userinfo (embedded @)")
	}

	for _, r := range rawURL {
		if unicode.IsControl(r) && r != '\t' {
			return fmt.Errorf("URL contains control character U+%04X", r)
		}
	}

	return nil
}

// Equal compares URLs using Normalize.
func Equal(a, b string) bool {
	return strings.EqualFold(Normalize(a), Normalize(b))
}

// Domain returns the URL hostname without port.
func Domain(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}

	return strings.ToLower(u.Hostname())
}

// RegistrableDomain returns the eTLD+1 for a hostname.
func RegistrableDomain(domain string) string {
	regDomain, err := publicsuffix.EffectiveTLDPlusOne(strings.ToLower(domain))
	if err != nil {
		return ""
	}

	return regDomain
}

// DomainBlocked checks exact, registrable-domain, and suffix-style block rules.
func DomainBlocked(domain string, blockedSet map[string]bool) bool {
	domain = strings.ToLower(strings.TrimSpace(domain))
	if domain == "" {
		return false
	}
	if blockedSet[domain] {
		return true
	}
	if regDomain := RegistrableDomain(domain); regDomain != "" {
		return blockedSet[regDomain]
	}

	parts := strings.Split(domain, ".")
	for i := range slices.Backward(parts) {
		if blockedSet[strings.Join(parts[i:], ".")] {
			return true
		}
	}

	return false
}

// GitHubOwnerRepo parses a github.com repository URL.
func GitHubOwnerRepo(rawURL string) (GitHubRepo, bool) {
	repo, ok := SourceRepo(rawURL)
	if !ok || repo.Platform != PlatformGitHub {
		return GitHubRepo{}, false
	}

	return GitHubRepo{Owner: repo.Namespace, Name: repo.Name}, true
}

// SourceRepo parses a supported source-code repository URL. Only the explicit
// known-host allowlist is accepted; unknown hosts (including self-hosted VCS)
// are left to catalog-specific parsers.
func SourceRepo(rawURL string) (Repo, bool) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return Repo{}, false
	}

	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return Repo{}, false
	}

	host := strings.ToLower(u.Hostname())
	platform, ok := builtinSourceRepoHosts[host]
	if !ok {
		return Repo{}, false
	}

	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if platform == PlatformGitLab {
		return parseGitLabRepo(host, parts)
	}

	// GitHub, Gitea and Forgejo all use /<owner>/<repo>; extra path segments
	// (tree/blob/issues) do not change the repository identity.
	if len(parts) < 2 || parts[0] == "" || parts[1] == "" {
		return Repo{}, false
	}

	return Repo{
		Host:      host,
		Namespace: parts[0],
		Name:      strings.TrimSuffix(parts[1], ".git"),
		Platform:  platform,
	}, true
}

// parseGitLabRepo parses GitLab's /<namespace>/<repo> grammar. GitLab allows
// nested groups, and page URLs insert a "/-/" separator before subpaths.
func parseGitLabRepo(host string, parts []string) (Repo, bool) {
	if i := slices.Index(parts, "-"); i >= 0 {
		parts = parts[:i]
	}
	if len(parts) < 2 {
		return Repo{}, false
	}

	name := strings.TrimSuffix(parts[len(parts)-1], ".git")
	namespace := strings.Join(parts[:len(parts)-1], "/")
	if name == "" || namespace == "" {
		return Repo{}, false
	}

	return Repo{Host: host, Namespace: namespace, Name: name, Platform: PlatformGitLab}, true
}

// IsSourceRepo returns true for supported source-code repository URLs.
func IsSourceRepo(rawURL string) bool {
	_, ok := SourceRepo(rawURL)

	return ok
}
