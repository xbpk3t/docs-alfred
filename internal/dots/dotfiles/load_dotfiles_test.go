package dotfiles

import (
	"os"
	"path/filepath"
	"sort"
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

func TestLoadDotfilesCategories_Basic(t *testing.T) {
	dir := t.TempDir()
	mkdirs(t, dir, "home/base/AI", "home/base/infra", "home/core/os", "home/core/mw")

	cats, err := LoadDotfilesCategories(dir)
	require.NoError(t, err)
	sort.Strings(cats)
	assert.Equal(t, []string{"AI", "infra", "mw", "os"}, cats)
}

func TestLoadDotfilesCategories_DedupAcrossBaseAndCore(t *testing.T) {
	dir := t.TempDir()
	mkdirs(t, dir, "home/base/os", "home/core/os")

	cats, err := LoadDotfilesCategories(dir)
	require.NoError(t, err)
	assert.Equal(t, []string{"os"}, cats)
}

func TestLoadDotfilesCategories_IgnoresFilesAndHiddenDirs(t *testing.T) {
	dir := t.TempDir()
	mkdirs(t, dir, "home/base/keep", "home/base/.hidden")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "home/base/default.nix"), []byte("{}"), 0o600))

	cats, err := LoadDotfilesCategories(dir)
	require.NoError(t, err)
	assert.Equal(t, []string{"keep"}, cats)
}

func TestLoadDotfilesCategories_NestedDirsAreNotCategories(t *testing.T) {
	dir := t.TempDir()
	mkdirs(t, dir, "home/base/works/devops")

	cats, err := LoadDotfilesCategories(dir)
	require.NoError(t, err)
	assert.Equal(t, []string{"works"}, cats)
}

func TestLoadDotfilesCategories_MissingDirsIsEmpty(t *testing.T) {
	cats, err := LoadDotfilesCategories(t.TempDir())
	require.NoError(t, err)
	assert.Empty(t, cats)
}

func TestLoadDotfilesCategories_ReadError(t *testing.T) {
	dir := t.TempDir()
	// home/base is a file, not a directory -> ReadDir fails.
	require.NoError(t, os.WriteFile(filepath.Join(dir, "home"), []byte(""), 0o600))

	_, err := LoadDotfilesCategories(dir)
	require.Error(t, err)
}
