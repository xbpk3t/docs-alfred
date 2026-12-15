package adr

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testDocsYAML = `
- topic: nix-fwk
  kind: type
  record:
    - date: 2026-01-02
      tpc: newer
      des: hello
      url: https://example.com/a
    - date: 2026-01-01
      des: older
- topic: deploy
  kind: mech
  record:
    - date: 2026-02-01
      tpc: deploy test
- topic: proxy
  kind: type
  repo:
    - url: https://github.com/example/mihomo
      nix: https://mynixos.com/nixpkgs/package/mihomo
  record:
    - date: 2026-03-01
      tpc: mihomo decision
`

const testMap = `
version: 1
defaults:
  tag: infra
  type: nixos
scope:
  - flake.nix
  - lib/**/*.nix
rules:
  - paths: [flake.nix]
    topics: [nix-fwk]
  - paths: [lib/**/*.nix]
    topics: [deploy]
exclude:
  - lib/skip.nix
`

func writeFile(t *testing.T, root, rel, content string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
}

func newFixture(t *testing.T) (dotsRoot, docsRoot string) {
	t.Helper()
	dotsRoot = t.TempDir()
	docsRoot = t.TempDir()
	writeFile(t, docsRoot, "data/gh/infra/nixos.yml", testDocsYAML)
	writeFile(t, dotsRoot, "flutter.nix", "x") // decoy outside scope
	writeFile(t, dotsRoot, "flake.nix", "x")
	writeFile(t, dotsRoot, "lib/a.nix", "x")
	writeFile(t, dotsRoot, "lib/special.nix", "x")
	writeFile(t, dotsRoot, "lib/skip.nix", "x")
	return dotsRoot, docsRoot
}

func loadTest(t *testing.T, dotsRoot, docsRoot, mapContent string) (*Map, *Catalog) {
	t.Helper()
	writeFile(t, dotsRoot, ".github/workspace/adr-map.yml", mapContent)
	m, err := LoadMap(MapPath(dotsRoot))
	require.NoError(t, err)
	cat, err := LoadCatalog(DocsGHPath(docsRoot))
	require.NoError(t, err)
	return m, cat
}

func TestResolveTopic(t *testing.T) {
	d := Defaults{Tag: "infra", Type: "nixos"}
	k, err := ResolveTopic("nix-fwk", d)
	require.NoError(t, err)
	assert.Equal(t, TopicKey{Tag: "infra", Type: "nixos", Topic: "nix-fwk"}, k)

	k, err = ResolveTopic("devops/DevOps/terraform", d)
	require.NoError(t, err)
	assert.Equal(t, TopicKey{Tag: "devops", Type: "DevOps", Topic: "terraform"}, k)

	_, err = ResolveTopic("a/b", d)
	assert.Error(t, err)
}

func TestLoadCatalogAndPkg(t *testing.T) {
	_, docsRoot := newFixture(t)
	cat, err := LoadCatalog(DocsGHPath(docsRoot))
	require.NoError(t, err)

	keys, err := cat.ResolvePkg("pkgs.mihomo")
	require.NoError(t, err)
	require.Len(t, keys, 1)
	assert.Equal(t, "infra/nixos/proxy", keys[0].String())

	_, err = cat.ResolvePkg("no-such-pkg")
	assert.Error(t, err)
}

func TestMatchRuleSpecificity(t *testing.T) {
	dotsRoot, docsRoot := newFixture(t)
	mapContent := `
version: 1
defaults: {tag: infra, type: nixos}
scope: [flake.nix, "lib/**/*.nix"]
rules:
  - paths: [flake.nix]
    topics: [nix-fwk]
  - paths: ["lib/**/*.nix"]
    topics: [deploy]
  - paths: [lib/special.nix]
    topics: [nix-fwk]
exclude: [lib/skip.nix]
`
	m, _ := loadTest(t, dotsRoot, docsRoot, mapContent)
	idx, topics, err := m.MatchRule("lib/special.nix")
	require.NoError(t, err)
	assert.NotEqual(t, -1, idx)
	assert.Equal(t, []string{"nix-fwk"}, topics)
}

func TestMatchRuleTie(t *testing.T) {
	dotsRoot, docsRoot := newFixture(t)
	mapContent := `
version: 1
defaults: {tag: infra, type: nixos}
scope: [flake.nix, "lib/**/*.nix"]
rules:
  - paths: ["lib/**/*.nix"]
    topics: [deploy]
  - paths: ["lib/**/*.nix"]
    topics: [nix-fwk]
exclude: [lib/skip.nix]
`
	m, _ := loadTest(t, dotsRoot, docsRoot, mapContent)
	_, _, err := m.MatchRule("lib/a.nix")
	assert.ErrorContains(t, err, "ambiguous")
}

func TestCheckOK(t *testing.T) {
	dotsRoot, docsRoot := newFixture(t)
	m, cat := loadTest(t, dotsRoot, docsRoot, testMap)

	res, err := Check(dotsRoot, m, cat)
	require.NoError(t, err)
	assert.True(t, res.OK, "%+v", res.Errors)
	assert.Equal(t, 4, res.Files) // flake.nix + 3 lib files
	assert.Equal(t, 1, res.Excluded)
}

func TestCheckUncovered(t *testing.T) {
	dotsRoot, docsRoot := newFixture(t)
	writeFile(t, dotsRoot, "other/uncovered.nix", "x")
	mapContent := `
version: 1
defaults: {tag: infra, type: nixos}
scope: [flake.nix, "lib/**/*.nix", "other/**/*.nix"]
rules:
  - paths: [flake.nix]
    topics: [nix-fwk]
  - paths: ["lib/**/*.nix"]
    topics: [deploy]
exclude: [lib/skip.nix]
`
	m, cat := loadTest(t, dotsRoot, docsRoot, mapContent)

	res, err := Check(dotsRoot, m, cat)
	require.NoError(t, err)
	assert.False(t, res.OK)
	assert.Contains(t, errorText(res), "uncovered")
}

func TestCheckUnknownTopic(t *testing.T) {
	dotsRoot, docsRoot := newFixture(t)
	mapContent := `
version: 1
defaults: {tag: infra, type: nixos}
scope: [flake.nix, "lib/**/*.nix"]
rules:
  - paths: [flake.nix]
    topics: [nix-fwk]
  - paths: ["lib/**/*.nix"]
    topics: [deploy]
  - paths: [lib/special.nix]
    topics: [does-not-exist]
exclude: [lib/skip.nix]
`
	m, cat := loadTest(t, dotsRoot, docsRoot, mapContent)
	res, err := Check(dotsRoot, m, cat)
	require.NoError(t, err)
	assert.False(t, res.OK)
	assert.Contains(t, errorText(res), "not found")
}

func TestCheckStaleRuleAndExclude(t *testing.T) {
	dotsRoot, docsRoot := newFixture(t)
	mapContent := `
version: 1
defaults: {tag: infra, type: nixos}
scope: [flake.nix, "lib/**/*.nix"]
rules:
  - paths: [flake.nix]
    topics: [nix-fwk]
  - paths: ["lib/**/*.nix"]
    topics: [deploy]
  - paths: ["lib/nope/*.nix"]
    topics: [deploy]
exclude:
  - lib/skip.nix
  - lib/does-not-exist.nix
`
	m, cat := loadTest(t, dotsRoot, docsRoot, mapContent)
	res, err := Check(dotsRoot, m, cat)
	require.NoError(t, err)
	assert.False(t, res.OK)
	text := errorText(res)
	assert.Contains(t, text, "matches no non-excluded files")
	assert.Contains(t, text, "matches no files")
}

func TestResolvePaths(t *testing.T) {
	dotsRoot, docsRoot := newFixture(t)
	m, cat := loadTest(t, dotsRoot, docsRoot, testMap)

	res, err := ResolvePaths(dotsRoot, []string{filepath.Join(dotsRoot, "lib")}, m, cat)
	require.NoError(t, err)
	require.Len(t, res.Topics, 1)
	assert.Equal(t, "infra/nixos/deploy", res.Topics[0].Tag+"/"+res.Topics[0].Type+"/"+res.Topics[0].Topic)
	assert.GreaterOrEqual(t, len(res.Matches), 2)

	res, err = ResolvePaths(dotsRoot, []string{filepath.Join(dotsRoot, "lib/skip.nix")}, m, cat)
	require.NoError(t, err)
	assert.Empty(t, res.Topics)
	require.Len(t, res.Matches, 1)
	assert.True(t, res.Matches[0].Excluded)
}

func TestResolvePathsL2(t *testing.T) {
	dotsRoot, docsRoot := newFixture(t)
	writeFile(t, dotsRoot, "home/base/foo.nix", "x")
	m, cat := loadTest(t, dotsRoot, docsRoot, testMap)
	_, err := ResolvePaths(dotsRoot, []string{filepath.Join(dotsRoot, "home/base/foo.nix")}, m, cat)
	assert.ErrorContains(t, err, "L2")
}

func TestResolveTopicsBareFallback(t *testing.T) {
	dotsRoot, docsRoot := newFixture(t)
	writeFile(t, docsRoot, "data/gh/devops/DevOps.yml", `
- topic: terminal-mux
  kind: mech
  record:
    - date: 2026-04-01
      des: tmux
`)
	cat, err := LoadCatalog(DocsGHPath(docsRoot))
	require.NoError(t, err)

	keys, err := cat.ResolveTopics([]string{"terminal-mux"}, Defaults{Tag: "infra", Type: "nixos"})
	require.NoError(t, err)
	require.Len(t, keys, 1)
	assert.Equal(t, "devops/DevOps/terminal-mux", keys[0].String())

	_ = dotsRoot
}

func TestBuildList(t *testing.T) {
	dotsRoot, docsRoot := newFixture(t)
	m, cat := loadTest(t, dotsRoot, docsRoot, testMap)
	res, err := BuildList(m, cat)
	require.NoError(t, err)
	require.Len(t, res.Topics, 2)
	assert.Equal(t, "infra/nixos/deploy", res.Topics[0].Tag+"/"+res.Topics[0].Type+"/"+res.Topics[0].Topic)
	assert.Equal(t, 1, res.Topics[0].Records)
	assert.Equal(t, "2026-02-01", res.Topics[0].Latest)
}

func errorText(res *CheckResult) string {
	out := ""
	for _, e := range res.Errors {
		out += e.Message + "\n"
	}
	return out
}
