package cmd

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// testGHYAML mirrors the published gh.yml shape: a flat list of tag/type sections.
const testGHYAML = `
- type: nixos
  tag: infra
  topics:
  - topic: nix-fwk
    kind: type
    record:
    - date: "2026-01-02"
      tpc: remote
      des: from the remote catalog
    repo:
    - url: https://github.com/example/mihomo
      nix: https://mynixos.com/nixpkgs/package/mihomo
  - topic: deploy
    kind: mech
    record:
    - date: "2026-02-01"
      des: deploy record
`

func writeTestFile(t *testing.T, root, rel, content string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
}

// newDotsFixture builds a minimal dots checkout: layout marker for
// ResolveDotsRoot plus an L1 adr map covering the files it creates.
func newDotsFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for _, rel := range []string{"flake.nix", "topology.nix", "lib/a.nix", "lib/mihomo/client-config.nix"} {
		writeTestFile(t, root, rel, "x")
	}
	// `dots check` also validates home/{base,core} category dirs against gh.yml tags.
	require.NoError(t, os.MkdirAll(filepath.Join(root, "home/base/infra"), 0o755))
	writeTestFile(t, root, ".github/workspace/adr-map.yml", `
version: 1
defaults: {tag: infra, type: nixos}
scope: [flake.nix, "lib/**/*.nix"]
rules:
  - paths: [flake.nix]
    topics: [nix-fwk]
  - paths: ["lib/**/*.nix"]
    topics: [deploy]
`)
	return root
}

// withRemoteCatalog points the CLI at a test server instead of the published gh.yml.
func withRemoteCatalog(t *testing.T, handler http.HandlerFunc) {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)

	oldURL, oldCache := adrCatalogURL, adrCatalogCache
	adrCatalogURL = srv.URL + "/gh.yml"
	adrCatalogCache = filepath.Join(t.TempDir(), "gh.yml")
	t.Cleanup(func() { adrCatalogURL, adrCatalogCache = oldURL, oldCache })
}

func serveCatalog(t *testing.T, body string) {
	t.Helper()
	withRemoteCatalog(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/yaml")
		_, _ = w.Write([]byte(body))
	})
}

// runAdr executes the CLI and captures stdout (results go straight to os.Stdout).
func executeAdr(t *testing.T, args ...string) (string, error) {
	t.Helper()
	old := os.Stdout
	r, w, err := os.Pipe()
	require.NoError(t, err)
	os.Stdout = w

	root := newRootCmd()
	root.SetArgs(args)
	runErr := root.Execute()

	require.NoError(t, w.Close())
	os.Stdout = old
	out, readErr := io.ReadAll(r)
	require.NoError(t, readErr)

	return string(out), runErr
}

func TestAdrListUsesRemoteCatalog(t *testing.T) {
	serveCatalog(t, testGHYAML)
	dotsRoot := newDotsFixture(t)

	out, err := executeAdr(t, "adr", "--list", "--dots-root", dotsRoot)
	require.NoError(t, err)
	assert.Contains(t, out, "infra/nixos/nix-fwk")
	assert.Contains(t, out, "infra/nixos/deploy")
}

func TestAdrCheckUsesRemoteCatalog(t *testing.T) {
	serveCatalog(t, testGHYAML)
	dotsRoot := newDotsFixture(t)

	out, err := executeAdr(t, "check", "--dots-root", dotsRoot)
	require.NoError(t, err)
	assert.Contains(t, out, "OK:")
}

func TestAdrCheckReportsMissingRemoteTopic(t *testing.T) {
	serveCatalog(t, testGHYAML)
	dotsRoot := newDotsFixture(t)
	writeTestFile(t, dotsRoot, ".github/workspace/adr-map.yml", `
version: 1
defaults: {tag: infra, type: nixos}
scope: [flake.nix, "lib/**/*.nix"]
rules:
  - paths: [flake.nix]
    topics: [does-not-exist]
  - paths: ["lib/**/*.nix"]
    topics: [deploy]
`)

	out, err := executeAdr(t, "check", "--dots-root", dotsRoot)
	require.Error(t, err)
	assert.Contains(t, out, "not found in gh.yml")
}

func TestAdrPkgWithoutDotsRepo(t *testing.T) {
	serveCatalog(t, testGHYAML)
	t.Chdir(t.TempDir())

	out, err := executeAdr(t, "adr", "--pkg", "pkgs.mihomo")
	require.NoError(t, err)
	assert.Contains(t, out, "infra/nixos/nix-fwk")
}

func TestAdrRemoteCatalogUnavailable(t *testing.T) {
	serveCatalog(t, "[]\n")

	_, err := executeAdr(t, "adr", "--pkg", "pkgs.mihomo")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "gh.yml")
}

func TestAdrDocsRootFlagRemoved(t *testing.T) {
	adrCmd, _, err := newRootCmd().Find([]string{"adr"})
	require.NoError(t, err)
	assert.Nil(t, adrCmd.Flags().Lookup("docs-root"))
	assert.Nil(t, adrCmd.Flags().Lookup("gh-dir"))
}
