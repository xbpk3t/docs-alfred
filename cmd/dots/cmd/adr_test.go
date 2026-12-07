package cmd

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRootHasAdrAndFormat(t *testing.T) {
	root := newRootCmd()
	adrCmd, _, err := root.Find([]string{"adr"})
	require.NoError(t, err)
	require.NotNil(t, adrCmd)
	require.NotNil(t, adrCmd.Flags().Lookup("from-path"))
	require.NotNil(t, adrCmd.Flags().Lookup("pkg"))
	require.NotNil(t, adrCmd.Flags().Lookup("list"))
	require.NotNil(t, adrCmd.Flags().Lookup("check"))
	require.NotNil(t, root.PersistentFlags().Lookup("format"))
}

func TestAdrModesAreExclusive(t *testing.T) {
	root := newRootCmd()
	root.SetArgs([]string{"adr", "--list", "--check"})
	err := root.Execute()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "exactly one")
}

func TestAdrInvalidFormat(t *testing.T) {
	root := newRootCmd()
	root.SetArgs([]string{"adr", "--list", "--format", "yaml"})
	err := root.Execute()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unsupported output format")
}
