package dotfiles

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/xbpk3t/docs-alfred/pkg/checkutil"
)

// --- DiffCategories ---

func TestDiffCategories_Shared(t *testing.T) {
	diff := DiffCategories([]string{"a", "b"}, []string{"a", "b"})
	assert.Equal(t, []string{"a", "b"}, diff.Shared)
	assert.Empty(t, diff.DfOnly)
	assert.Empty(t, diff.GhOnly)
	assert.Empty(t, diff.Issues)
}

func TestDiffCategories_DfOnly(t *testing.T) {
	diff := DiffCategories([]string{}, []string{"df1", "df2"})
	assert.Empty(t, diff.Shared)
	assert.Equal(t, []string{"df1", "df2"}, diff.DfOnly)
	assert.Empty(t, diff.GhOnly)
	assert.Len(t, diff.Issues, 2)
	for _, iss := range diff.Issues {
		assert.Equal(t, checkutil.SeverityError, iss.Severity)
		assert.Contains(t, iss.Message, "no matching data/gh tag")
	}
}

// data/gh 是全集，dotfiles 是子集：tag 只存在于 data/gh 是常态，不报错。
func TestDiffCategories_GhOnlyIsNotAnIssue(t *testing.T) {
	diff := DiffCategories([]string{"gh1"}, []string{})
	assert.Empty(t, diff.Shared)
	assert.Empty(t, diff.DfOnly)
	assert.Equal(t, []string{"gh1"}, diff.GhOnly)
	assert.Empty(t, diff.Issues)
}

func TestDiffCategories_Mixed(t *testing.T) {
	diff := DiffCategories([]string{"shared", "gh-only"}, []string{"shared", "df-only"})
	assert.Equal(t, []string{"shared"}, diff.Shared)
	assert.Equal(t, []string{"df-only"}, diff.DfOnly)
	assert.Equal(t, []string{"gh-only"}, diff.GhOnly)
	assert.Len(t, diff.Issues, 1)
	assert.Contains(t, diff.Issues[0].Message, "df-only")
}

func TestDiffCategories_Empty(t *testing.T) {
	diff := DiffCategories(nil, nil)
	assert.Empty(t, diff.Shared)
	assert.Empty(t, diff.DfOnly)
	assert.Empty(t, diff.GhOnly)
	assert.Empty(t, diff.Issues)
}

func TestDiffCategories_Sorted(t *testing.T) {
	diff := DiffCategories([]string{"z", "a"}, []string{"z", "m"})
	assert.Equal(t, []string{"z"}, diff.Shared)
	assert.Equal(t, []string{"m"}, diff.DfOnly)
	assert.Equal(t, []string{"a"}, diff.GhOnly)
}

func TestDiffCategories_DuplicateInputDeduped(t *testing.T) {
	diff := DiffCategories([]string{"a", "a"}, []string{"a", "a"})
	assert.Equal(t, []string{"a"}, diff.Shared)
	assert.Empty(t, diff.Issues)
}

// --- NewResult ---

func TestNewResult_Summary(t *testing.T) {
	result := NewResult(&CatDiff{
		Shared: []string{"a"},
		DfOnly: []string{"b"},
		GhOnly: []string{"c", "d"},
	})
	assert.Equal(t, 1, result.Summary["shared"])
	assert.Equal(t, 1, result.Summary["dfOnly"])
	assert.Equal(t, 2, result.Summary["ghOnly"])
	assert.Empty(t, result.Issues)
}

func TestNewResult_CarriesIssues(t *testing.T) {
	issue := checkutil.Issue{Severity: checkutil.SeverityError, Message: "bad"}
	result := NewResult(&CatDiff{Issues: []checkutil.Issue{issue}})
	assert.Equal(t, []checkutil.Issue{issue}, result.Issues)
}
