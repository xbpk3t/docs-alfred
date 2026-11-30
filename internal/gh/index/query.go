package ghindex

import (
	"slices"
	"strings"

	"github.com/samber/lo"
)

type repoMatch struct {
	repo  *Repo
	score int
	index int
}

// FilterRepos filters repositories by query string.
func FilterRepos(r Repos, query string) Repos {
	if len(r) == 0 {
		return nil
	}
	query = normalizeSearchQuery(query)
	if query == "" {
		return r
	}

	matches := make([]repoMatch, 0, len(r))
	for i, repo := range r {
		if score, ok := matchRepo(repo, query); ok {
			matches = append(matches, repoMatch{repo: repo, score: score, index: i})
		}
	}
	slices.SortStableFunc(matches, func(a, b repoMatch) int {
		if a.score < b.score {
			return -1
		}
		if a.score > b.score {
			return 1
		}
		if a.index < b.index {
			return -1
		}
		if a.index > b.index {
			return 1
		}

		return 0
	})

	return lo.Map(matches, func(match repoMatch, _ int) *Repo {
		return match.repo
	})
}

func normalizeSearchQuery(query string) string {
	query = strings.ToLower(strings.TrimSpace(query))
	if query == "" {
		return ""
	}
	if strings.HasPrefix(query, "http://") || strings.HasPrefix(query, "https://") {
		if ref, ok := ParseCatalogRef(query); ok {
			return strings.ToLower(ref.Title)
		}
	}
	// Accept scheme-less host/path queries (github.com/owner/repo) without
	// treating a bare owner/repo path as a host.
	if host, _, found := strings.Cut(query, "/"); found && strings.Contains(host, ".") {
		if ref, ok := ParseCatalogRef("https://" + query); ok {
			return strings.ToLower(ref.Title)
		}
	}

	return strings.TrimSuffix(query, ".git")
}

func matchRepo(repo *Repo, query string) (int, bool) {
	if repo == nil {
		return 0, false
	}
	fullName := strings.ToLower(FullName(repo))
	name := repoNameFromFullName(fullName)

	switch {
	case fullName == query:
		return 0, true
	case name == query:
		return 1, true
	case strings.HasSuffix(fullName, query):
		return 2, true
	case strings.Contains(fullName, query):
		return 3, true
	}

	// Slash queries are path-oriented, matching old Alfred item-title filtering.
	// Do not match metadata for queries like /git, otherwise github.com-style URL
	// prefixes and prose descriptions drown out the intended repo-path matches.
	if strings.Contains(query, "/") {
		return 0, false
	}

	switch {
	case strings.Contains(strings.ToLower(repo.Tag), query):
		return 4, true
	case strings.Contains(strings.ToLower(repo.Type), query):
		return 4, true
	case strings.Contains(strings.ToLower(GetDes(repo)), query):
		return 5, true
	}

	return 0, false
}

func repoNameFromFullName(fullName string) string {
	if i := strings.LastIndex(fullName, "/"); i >= 0 {
		return fullName[i+1:]
	}

	return fullName
}
