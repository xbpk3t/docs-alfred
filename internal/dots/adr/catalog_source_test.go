package adr

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	ghindex "github.com/xbpk3t/docs-alfred/internal/gh/index"
)

// testRemoteYAML is the remote gh.yml shape: a flat list of tag/type sections.
const testRemoteYAML = `
- type: nixos
  tag: infra
  topics:
  - topic: nix-fwk
    kind: type
    record:
    - date: "2026-01-02"
      tpc: newer
      des: hello
      url: https://example.com/a
    repo:
    - url: https://github.com/example/mihomo
      nix: https://mynixos.com/nixpkgs/package/mihomo
`

func TestLoadCatalogFromReposMatchesDir(t *testing.T) {
	_, docsRoot := newFixture(t)
	fromDir, err := LoadCatalog(DocsGHPath(docsRoot))
	require.NoError(t, err)

	repos, err := ghindex.LoadConfigReposFromDir(DocsGHPath(docsRoot))
	require.NoError(t, err)
	fromRepos := LoadCatalogFromRepos(repos)

	require.Len(t, fromRepos.Topics, len(fromDir.Topics))
	for key, want := range fromDir.Topics {
		got, ok := fromRepos.Topics[key]
		require.True(t, ok, "missing topic %s", key)
		assert.Equal(t, want.Records, got.Records)
		assert.Equal(t, want.NixNames, got.NixNames)
	}
	assert.Equal(t, fromDir.Nix, fromRepos.Nix)
}

func TestLoadRemoteCatalog(t *testing.T) {
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		atomic.AddInt32(&hits, 1)
		w.Header().Set("Content-Type", "text/yaml")
		_, _ = w.Write([]byte(testRemoteYAML))
	}))
	defer srv.Close()

	cache := filepath.Join(t.TempDir(), "gh.yml")

	cat, err := LoadRemoteCatalog(srv.URL+"/gh.yml", cache)
	require.NoError(t, err)
	assert.Equal(t, int32(1), atomic.LoadInt32(&hits))

	_, statErr := os.Stat(cache)
	require.NoError(t, statErr, "remote catalog should populate the cache")

	topic, ok := cat.Lookup(TopicKey{Tag: "infra", Type: "nixos", Topic: "nix-fwk"})
	require.True(t, ok)
	require.Len(t, topic.Records, 1)
	assert.Equal(t, "2026-01-02", topic.Records[0].Date)
	assert.Equal(t, "newer", topic.Records[0].Tpc)
	assert.Equal(t, []string{"mihomo"}, topic.NixNames)

	// A second load inside the TTL must serve the cache, not the network.
	_, err = LoadRemoteCatalog(srv.URL+"/gh.yml", cache)
	require.NoError(t, err)
	assert.Equal(t, int32(1), atomic.LoadInt32(&hits))
}

func TestLoadRemoteCatalogRejectsEmptyConfig(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/yaml")
		_, _ = w.Write([]byte("[]\n"))
	}))
	defer srv.Close()

	_, err := LoadRemoteCatalog(srv.URL+"/gh.yml", filepath.Join(t.TempDir(), "gh.yml"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "gh.yml")
}

// testStaleRemoteYAML is an older artifact used to populate the cache.
const testStaleRemoteYAML = `
- type: nixos
  tag: infra
  topics:
  - topic: old-topic
    kind: type
    record:
    - date: "2025-01-01"
      des: stale
    repo:
    - url: https://github.com/example/old
`

func staleCache(t *testing.T, content string) string {
	t.Helper()
	cache := filepath.Join(t.TempDir(), "gh.yml")
	require.NoError(t, os.WriteFile(cache, []byte(content), 0o600))
	old := time.Now().Add(-48 * time.Hour)
	require.NoError(t, os.Chtimes(cache, old, old))

	return cache
}

func TestLoadRemoteCatalogRefreshesStaleCache(t *testing.T) {
	cache := staleCache(t, testStaleRemoteYAML)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(testRemoteYAML))
	}))
	defer srv.Close()

	cat, err := LoadRemoteCatalog(srv.URL+"/gh.yml", cache)
	require.NoError(t, err)

	_, ok := cat.Lookup(TopicKey{Tag: "infra", Type: "nixos", Topic: "nix-fwk"})
	assert.True(t, ok, "stale cache should be replaced by the remote artifact")
	_, ok = cat.Lookup(TopicKey{Tag: "infra", Type: "nixos", Topic: "old-topic"})
	assert.False(t, ok, "stale topic must not survive the refresh")
}

func TestLoadRemoteCatalogFallsBackToStaleCache(t *testing.T) {
	cache := staleCache(t, testRemoteYAML)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("[]\n")) // invalid artifact: refresh must fail
	}))
	defer srv.Close()

	cat, err := LoadRemoteCatalog(srv.URL+"/gh.yml", cache)
	require.NoError(t, err)

	topic, ok := cat.Lookup(TopicKey{Tag: "infra", Type: "nixos", Topic: "nix-fwk"})
	require.True(t, ok, "a failed refresh must keep serving the stale cache")
	assert.Len(t, topic.Records, 1)
}

func TestCatalogTagsDedupesAndSorts(t *testing.T) {
	repos := ghindex.ConfigRepos{
		{Tag: "os", Type: "nixos", Topics: ghindex.Topics{{Topic: "nix-fwk", Kind: "type"}}},
		{Tag: "os", Type: "shell", Topics: ghindex.Topics{{Topic: "zsh", Kind: "type"}}},
		{Tag: "infra", Type: "k8s", Topics: ghindex.Topics{{Topic: "k8s", Kind: "type"}}},
	}

	assert.Equal(t, []string{"infra", "os"}, LoadCatalogFromRepos(repos).Tags())
}

func TestCatalogTagsEmpty(t *testing.T) {
	assert.Empty(t, LoadCatalogFromRepos(nil).Tags())
}
