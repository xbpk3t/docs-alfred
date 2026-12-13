package cmd

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func mkdirs(t *testing.T, root string, rels ...string) {
	t.Helper()
	for _, rel := range rels {
		require.NoError(t, os.MkdirAll(filepath.Join(root, rel), 0o755))
	}
}

// --- flag defaults ---

func TestDotfilesCheckCommandDefaults(t *testing.T) {
	dfCheck, _, err := newRootCmd().Find([]string{cmdDotfiles, cmdCheck})
	require.NoError(t, err)

	path, _ := dfCheck.Flags().GetString("path")
	assert.Equal(t, cmdDotfiles, path)

	dataDir, _ := dfCheck.Flags().GetString("data-dir")
	assert.Equal(t, "data/gh", dataDir)
}

// --- runDotfilesCheck ---

func TestRunDotfilesCheck_Passes(t *testing.T) {
	dfPath := t.TempDir()
	mkdirs(t, dfPath, "home/base/AI", "home/base/os", "home/core/mw")
	ghPath := t.TempDir()
	mkdirs(t, ghPath, "AI", "os", "mw", "algo")

	require.NoError(t, runDotfilesCheck(dfPath, ghPath, "text"))
}

func TestRunDotfilesCheck_JSONFormat(t *testing.T) {
	dfPath := t.TempDir()
	mkdirs(t, dfPath, "home/base/AI")
	ghPath := t.TempDir()
	mkdirs(t, ghPath, "AI")

	require.NoError(t, runDotfilesCheck(dfPath, ghPath, "json"))
}

func TestRunDotfilesCheck_DfOnlyFails(t *testing.T) {
	dfPath := t.TempDir()
	mkdirs(t, dfPath, "home/base/devops")
	ghPath := t.TempDir()
	mkdirs(t, ghPath, "works")

	err := runDotfilesCheck(dfPath, ghPath, "text")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "dotfiles check failed")
}

func TestRunDotfilesCheck_NonExistentDataDir(t *testing.T) {
	dfPath := t.TempDir()
	mkdirs(t, dfPath, "home/base/AI")

	err := runDotfilesCheck(dfPath, "/tmp/nonexistent-"+t.Name(), "text")
	require.Error(t, err)
}

func TestRunDotfilesCheck_EmptyDataDir(t *testing.T) {
	dfPath := t.TempDir()
	mkdirs(t, dfPath, "home/base/AI")

	err := runDotfilesCheck(dfPath, t.TempDir(), "text")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no tag dirs")
}

func TestRunDotfilesCheck_NoCategoryDirs(t *testing.T) {
	ghPath := t.TempDir()
	mkdirs(t, ghPath, "AI")

	err := runDotfilesCheck(t.TempDir(), ghPath, "text")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no category dirs")
}

func TestRunDotfilesCheck_InvalidFormat(t *testing.T) {
	dfPath := t.TempDir()
	mkdirs(t, dfPath, "home/base/AI")
	ghPath := t.TempDir()
	mkdirs(t, ghPath, "AI")

	err := runDotfilesCheck(dfPath, ghPath, "yaml")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unsupported output format")
}
