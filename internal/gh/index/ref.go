package ghindex

import (
	"net/url"
	"strings"

	"github.com/xbpk3t/docs-alfred/pkg/urlutil"
)

// CatalogRef is a display/search reference for one entry in the curated
// data/gh repo list. It is deliberately more permissive than
// urlutil.SourceRepo: the catalog also contains project pages, docs pages and
// self-hosted VCS links that the strict source-repo allowlist does not know.
//
// Title is never empty. Known hosts get a repo-style title
// (namespace/name); other hosts fall back to host/lastPathSegment so a
// self-hosted repository remains searchable without any host configuration.
type CatalogRef struct {
	Host      string
	Namespace string
	Name      string
	Title     string
	Key       string
	Platform  urlutil.Platform
}

// ParseCatalogRef parses a data/gh repo/rel URL into a display reference.
func ParseCatalogRef(rawURL string) (CatalogRef, bool) {
	u, err := url.Parse(rawURL)
	if err != nil || u.Hostname() == "" {
		return CatalogRef{}, false
	}

	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return CatalogRef{}, false
	}

	host := strings.ToLower(u.Hostname())

	// The known-host parser is authoritative for GitHub/GitLab/Codeberg/Gitea.
	if repo, ok := urlutil.SourceRepo(rawURL); ok {
		return CatalogRef{
			Host:      repo.Host,
			Namespace: repo.Namespace,
			Name:      repo.Name,
			Title:     repo.Namespace + "/" + repo.Name,
			Key:       repoDedupKey(repo),
			Platform:  repo.Platform,
		}, true
	}

	parts := splitRepoPath(u.Path)
	if len(parts) == 0 {
		return CatalogRef{
			Host:      host,
			Namespace: "",
			Name:      host,
			Title:     host,
			Key:       urlutil.NormalizeForDedup(rawURL),
			Platform:  urlutil.PlatformUnknown,
		}, true
	}

	last := strings.TrimSuffix(parts[len(parts)-1], ".git")
	ref := CatalogRef{
		Host:     host,
		Name:     last,
		Platform: urlutil.PlatformUnknown,
	}

	ns, name, title := repoTitleParts(host, parts)
	ref.Namespace, ref.Title = ns, title
	if name != "" {
		ref.Name = name
	}
	if ref.Name == "" {
		ref.Name = host
	}
	if ref.Title == "" {
		ref.Title = host + "/" + ref.Name
	}
	ref.Key = urlutil.NormalizeForDedup(rawURL)

	return ref, true
}

// repoTitleParts returns namespace, name, and title for hosts with a known
// path layout. Empty title means "fall back to host/name".
func repoTitleParts(host string, parts []string) (namespace, name, title string) {
	switch host {
	case "git.sr.ht":
		// SourceHut uses /~user/repo; subpaths start after the repo segment.
		if len(parts) >= 2 {
			namespace = parts[0]
			name = strings.TrimSuffix(parts[1], ".git")

			return namespace, name, namespace + "/" + name
		}
	case "savannah.gnu.org", "git.savannah.gnu.org":
		// /projects/<name> or /cgit/<name>.git
		if len(parts) >= 2 && (parts[0] == "projects" || parts[0] == "cgit") {
			name = strings.TrimSuffix(parts[1], ".git")
		}

		return "", name, host + "/" + name
	case "sourceforge.net":
		// /projects/<name> or /p/<name>/code
		if len(parts) >= 2 && (parts[0] == "projects" || parts[0] == "p") {
			name = strings.TrimSuffix(parts[1], ".git")
		}

		return "", name, host + "/" + name
	case "bitbucket.org", "gitee.com", "gitcode.com", "atomgit.com":
		// /<owner>/<repo>
		if len(parts) >= 2 {
			namespace = parts[0]
			name = strings.TrimSuffix(parts[1], ".git")

			return namespace, name, namespace + "/" + name
		}
	}

	return "", "", ""
}

func repoDedupKey(repo urlutil.Repo) string {
	if repo.Platform == urlutil.PlatformGitHub {
		return strings.ToLower(repo.Namespace + "/" + repo.Name)
	}

	return strings.ToLower(repo.Host + "/" + repo.Namespace + "/" + repo.Name)
}

func splitRepoPath(path string) []string {
	trimmed := strings.Trim(path, "/")
	if trimmed == "" {
		return nil
	}

	return strings.Split(trimmed, "/")
}
