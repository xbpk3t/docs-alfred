package ghindex

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/xbpk3t/docs-alfred/internal/gh/model/gh"
)

func TestReposFilterSlashQueryMatchesRepoPathNotGitHubURLPrefix(t *testing.T) {
	repos := Repos{
		{Repo: gh.Repo{URL: "https://github.com/microsoft/LightGBM", Des: strptr("gradient boosting framework")}},
		{Repo: gh.Repo{URL: "https://github.com/git/git", Des: strptr("Git SCM")}},
	}

	got := FilterRepos(repos, "/git")
	require.Len(t, got, 1)
	assert.Equal(t, "git/git", FullName(got[0]))
}

func TestReposFilterRanksRepoNameMatchesBeforeMetadataMatches(t *testing.T) {
	repos := Repos{
		{Repo: gh.Repo{URL: "https://github.com/microsoft/LightGBM", Des: strptr("uses git for source control")}},
		{Repo: gh.Repo{URL: "https://github.com/git/git", Des: strptr("Git SCM")}},
	}

	got := FilterRepos(repos, "git")
	require.Len(t, got, 2)
	assert.Equal(t, "git/git", FullName(got[0]))
	assert.Equal(t, "microsoft/LightGBM", FullName(got[1]))
}

func TestReposFilterNormalizesGitHubURLQueries(t *testing.T) {
	repos := Repos{
		{Repo: gh.Repo{URL: "https://github.com/git/git", Des: strptr("Git SCM")}},
	}

	got := FilterRepos(repos, "https://github.com/git/git.git/tree/master")
	require.Len(t, got, 1)
	assert.Equal(t, "git/git", FullName(got[0]))
}

func TestReposFilter_EmptyRepos(t *testing.T) {
	var repos Repos
	got := FilterRepos(repos, "test")
	assert.Nil(t, got)
}

func TestReposFilter_EmptyQuery(t *testing.T) {
	repos := Repos{
		{Repo: gh.Repo{URL: "https://github.com/a/b"}},
	}
	got := FilterRepos(repos, "")
	assert.Len(t, got, 1)
}

func TestReposFilter_TagMatch(t *testing.T) {
	repos := Repos{
		{Repo: gh.Repo{URL: "https://github.com/a/b"}, Tag: "kernel"},
		{Repo: gh.Repo{URL: "https://github.com/c/d"}, Tag: "network"},
	}
	got := FilterRepos(repos, "kernel")
	require.Len(t, got, 1)
	assert.Equal(t, "a/b", FullName(got[0]))
}

func TestReposFilter_TypeMatch(t *testing.T) {
	repos := Repos{
		{Repo: gh.Repo{URL: "https://github.com/a/b"}, Type: "tool"},
	}
	got := FilterRepos(repos, "tool")
	require.Len(t, got, 1)
}

func TestReposFilter_DesMatch(t *testing.T) {
	repos := Repos{
		{Repo: gh.Repo{URL: "https://github.com/a/b", Des: strptr("awesome tool")}},
	}
	got := FilterRepos(repos, "awesome")
	require.Len(t, got, 1)
}

func TestReposFilter_SuffixMatch(t *testing.T) {
	repos := Repos{
		{Repo: gh.Repo{URL: "https://github.com/a/b", Des: strptr("test")}},
	}
	got := FilterRepos(repos, "a/b")
	require.Len(t, got, 1)
}

func TestReposFilter_SlashQueryNoMetadata(t *testing.T) {
	repos := Repos{
		{Repo: gh.Repo{URL: "https://github.com/a/b", Des: strptr("git tool")}},
	}
	// Slash query should not match metadata
	got := FilterRepos(repos, "/git")
	assert.Empty(t, got)
}

func TestNormalizeSearchQuery(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"  test  ", "test"},
		{"https://github.com/owner/repo.git", "owner/repo"},
		{"https://github.com/owner/repo.git/tree/main", "owner/repo"},
		{"github.com/owner/repo", "owner/repo"},
		{"https://gitlab.com/kalilinux/packages/truecrack", "kalilinux/packages/truecrack"},
		{"gitlab.com/gitlab-org/cli", "gitlab-org/cli"},
		{"https://codeberg.org/wvhulle/bootvine", "wvhulle/bootvine"},
		{"https://www.gnu.org/software/ddrescue/", "www.gnu.org/ddrescue"},
		{"simple", "simple"},
		{"", ""},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			assert.Equal(t, tt.want, normalizeSearchQuery(tt.input))
		})
	}
}

func TestRepoNameFromFullName(t *testing.T) {
	assert.Equal(t, "repo", repoNameFromFullName("owner/repo"))
	assert.Equal(t, "truecrack", repoNameFromFullName("kalilinux/packages/truecrack"))
	assert.Equal(t, "nvd", repoNameFromFullName("~khumba/nvd"))
	assert.Equal(t, "full", repoNameFromFullName("full"))
}

func TestFilterReposNonGitHubCatalogEntries(t *testing.T) {
	repos := Repos{
		{Repo: gh.Repo{URL: "https://gitlab.com/kalilinux/packages/truecrack"}},
		{Repo: gh.Repo{URL: "https://codeberg.org/wvhulle/bootvine"}},
		{Repo: gh.Repo{URL: "https://www.gnu.org/software/ddrescue/"}},
	}

	for _, tt := range []struct {
		query string
		want  string
	}{
		{"truecrack", "kalilinux/packages/truecrack"},
		{"packages/truecrack", "kalilinux/packages/truecrack"},
		{"bootvine", "wvhulle/bootvine"},
		{"ddrescue", "www.gnu.org/ddrescue"},
	} {
		t.Run(tt.query, func(t *testing.T) {
			got := FilterRepos(repos, tt.query)
			require.Len(t, got, 1)
			assert.Equal(t, tt.want, FullName(got[0]))
		})
	}
}

func TestMatchRepo_NilRepo(t *testing.T) {
	_, ok := matchRepo(nil, "test")
	assert.False(t, ok)
}

func TestReposFilter_FullNameExactMatch(t *testing.T) {
	repos := Repos{
		{Repo: gh.Repo{URL: "https://github.com/a/b"}},
		{Repo: gh.Repo{URL: "https://github.com/c/d"}},
	}
	got := FilterRepos(repos, "a/b")
	require.Len(t, got, 1)
	assert.Equal(t, "a/b", FullName(got[0]))
}

func TestReposFilter_ContainsMatch(t *testing.T) {
	repos := Repos{
		{Repo: gh.Repo{URL: "https://github.com/owner/my-repo"}},
	}
	got := FilterRepos(repos, "my-re")
	require.Len(t, got, 1)
}

func TestNormalizeSearchQuery_TrimGitSuffix(t *testing.T) {
	assert.Equal(t, "owner/repo", normalizeSearchQuery("owner/repo.git"))
}

func TestReposFilter_SortByScoreAndIndex(t *testing.T) {
	// Multiple repos matching with different scores to exercise all sort branches
	// "awesome" matches: a/z-repo (des=score 60), b/a-repo (des=score 60), c/m-repo (tag=score 4)
	// After sort: tag matches (score 4) come first (ascending), then des matches (score 60)
	repos := Repos{
		{Repo: gh.Repo{URL: "https://github.com/a/z-repo", Des: strptr("awesome")}},
		{Repo: gh.Repo{URL: "https://github.com/b/a-repo", Des: strptr("awesome")}},
		{Repo: gh.Repo{URL: "https://github.com/c/m-repo"}, Tag: "awesome"},
	}
	got := FilterRepos(repos, "awesome")
	require.Len(t, got, 3)
	// Tag match (score 4) should come first since sort is ascending by score
	assert.Equal(t, "c/m-repo", FullName(got[0]))
}

func TestReposFilter_RepoNameExactMatch(t *testing.T) {
	// Test repo name exact match (score 1 vs des match score 5)
	repos := Repos{
		{Repo: gh.Repo{URL: "https://github.com/a/xyz", Des: strptr("has tool in it")}},
		{Repo: gh.Repo{URL: "https://github.com/b/tool"}},
	}
	got := FilterRepos(repos, "tool")
	require.Len(t, got, 2)
	// name exact match (score 1) should come before des contains (score 5)
	assert.Equal(t, "b/tool", FullName(got[0]))
}

func TestReposFilter_EqualScoresDifferentIndices(t *testing.T) {
	// Two repos with same score should maintain original order (stable sort)
	repos := Repos{
		{Repo: gh.Repo{URL: "https://github.com/a/first", Des: strptr("test")}},
		{Repo: gh.Repo{URL: "https://github.com/b/second", Des: strptr("test")}},
	}
	got := FilterRepos(repos, "test")
	require.Len(t, got, 2)
	assert.Equal(t, "a/first", FullName(got[0]))
	assert.Equal(t, "b/second", FullName(got[1]))
}
