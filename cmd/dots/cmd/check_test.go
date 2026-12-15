package cmd

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCheckCommandFlags(t *testing.T) {
	checkCmd, _, err := newRootCmd().Find([]string{"check"})
	require.NoError(t, err)

	f := checkCmd.Flags()
	require.NotNil(t, f.Lookup("dots-root"))
	require.NotNil(t, f.Lookup("map"))
	require.NotNil(t, checkCmd.InheritedFlags().Lookup("format"))
}

func TestAdrCheckFlagRemoved(t *testing.T) {
	adrCmd, _, err := newRootCmd().Find([]string{"adr"})
	require.NoError(t, err)
	assert.Nil(t, adrCmd.Flags().Lookup("check"))
}

// `dots check` fails when a home category dir has no matching gh.yml tag.
func TestCheckReportsCategoryDrift(t *testing.T) {
	serveCatalog(t, testGHYAML)
	dotsRoot := newDotsFixture(t)
	require.NoError(t, os.MkdirAll(filepath.Join(dotsRoot, "home/base/not-a-tag"), 0o755))

	out, err := executeAdr(t, "check", "--dots-root", dotsRoot)
	require.Error(t, err)
	assert.Contains(t, out, "no matching data/gh tag")
	assert.Contains(t, out, "== categories ==")
}

// Both sections run even when one fails, so the report is complete.
func TestCheckRunsBothSections(t *testing.T) {
	serveCatalog(t, testGHYAML)
	dotsRoot := newDotsFixture(t)

	out, err := executeAdr(t, "check", "--dots-root", dotsRoot)
	require.NoError(t, err)
	assert.Contains(t, out, "== adr ==")
	assert.Contains(t, out, "== categories ==")
	assert.Contains(t, out, "shared=1")
}

func TestCheckJSONFormat(t *testing.T) {
	serveCatalog(t, testGHYAML)
	dotsRoot := newDotsFixture(t)

	out, err := executeAdr(t, "check", "--dots-root", dotsRoot, "--format", "json")
	require.NoError(t, err)
	assert.Contains(t, out, `"adr"`)
	assert.Contains(t, out, `"categories"`)
	assert.Contains(t, out, `"ok": true`)
}
