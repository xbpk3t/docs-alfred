package skx

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestListPrompts(t *testing.T) {
	dir := t.TempDir()
	writePrompt(t, dir, ".internal.md", mdPromptWith("atom", "internal", nil, true, validBody))
	writePrompt(t, dir, "visible.md", mdPrompt("atom", "visible", nil, validBody))

	rows, err := ListPrompts(dir)
	require.NoError(t, err)
	require.Len(t, rows, 2)
	assert.Equal(t, ".internal", rows[0].Name)
	assert.True(t, rows[0].Internal)
	assert.Equal(t, "internal", rows[0].Desc)
	assert.Equal(t, "visible", rows[1].Name)
	assert.False(t, rows[1].Internal)
	assert.Equal(t, "visible", rows[1].Desc)
}

func TestListPromptsParseError(t *testing.T) {
	dir := t.TempDir()
	writePrompt(t, dir, "bad.md", "# no frontmatter\n")
	_, err := ListPrompts(dir)
	require.Error(t, err)
}
