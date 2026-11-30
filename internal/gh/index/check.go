package ghindex

import (
	"net/url"
	"path/filepath"
	"strings"

	"github.com/xbpk3t/docs-alfred/internal/gh/model/gh"
	"github.com/xbpk3t/docs-alfred/pkg/checkutil"
	"github.com/xbpk3t/docs-alfred/pkg/urlutil"
)

// catalogKnownVCSHosts are hosts whose URLs are recognized as VCS/project
// pages for check purposes. They are not an acceptance gate: every http(s)
// URL in a repo/rel list is indexed; this set only suppresses the soft
// "looks like a project page" warning.
var catalogKnownVCSHosts = map[string]bool{
	"git.sr.ht":            true,
	"repo.or.cz":           true,
	"savannah.gnu.org":     true,
	"git.savannah.gnu.org": true,
	"sourceforge.net":      true,
	"bitbucket.org":        true,
	"gitee.com":            true,
	"gitcode.com":          true,
	"atomgit.com":          true,
	"git.kernel.org":       true,
}

// CheckCatalogRepoURLs returns soft warnings for repo URLs that do not look
// like a VCS repository. The entries remain indexed and searchable: the
// warning is a catalog-quality signal, not a filter.
func CheckCatalogRepoURLs(src string) ([]checkutil.Issue, error) {
	configs, err := LoadConfigReposFromDir(src)
	if err != nil {
		return nil, err
	}

	var issues []checkutil.Issue
	for _, cfg := range configs {
		if cfg == nil {
			continue
		}
		for i := range cfg.Topics {
			for j := range cfg.Topics[i].Repo {
				repo := &cfg.Topics[i].Repo[j]
				issues = append(issues, checkCatalogRepo(repo, cfg.File, src)...)
				issues = append(issues, checkCatalogRelatedRepos(repo, cfg.File, src)...)
			}
		}
	}

	return issues, nil
}

func checkCatalogRelatedRepos(repo *gh.Repo, file, src string) []checkutil.Issue {
	var issues []checkutil.Issue
	for i := range repo.Rel {
		issues = append(issues, checkCatalogRepo(&repo.Rel[i], file, src)...)
	}

	return issues
}

func checkCatalogRepo(repo *gh.Repo, file, src string) []checkutil.Issue {
	if repo == nil || strings.TrimSpace(repo.URL) == "" {
		return nil
	}
	if isKnownVCSURL(repo.URL) {
		return nil
	}

	return []checkutil.Issue{{
		File:     relPath(src, file),
		Severity: checkutil.SeverityWarn,
		Message:  "repo URL not recognized as VCS repository: " + repo.URL,
	}}
}

func isKnownVCSURL(rawURL string) bool {
	if _, ok := urlutil.SourceRepo(rawURL); ok {
		return true
	}

	parsed, err := url.Parse(rawURL)
	if err != nil {
		return false
	}

	return catalogKnownVCSHosts[strings.ToLower(parsed.Hostname())]
}

func relPath(root, file string) string {
	rel, err := filepath.Rel(root, file)
	if err != nil {
		return file
	}

	return rel
}
