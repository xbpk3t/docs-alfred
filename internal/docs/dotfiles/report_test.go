package dotfiles

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/xbpk3t/docs-alfred/pkg/checkutil"
)

// --- FormatText ---

func TestFormatText_NoIssues(t *testing.T) {
	r := NewResult(&CatDiff{Shared: []string{"a"}})
	s := FormatText(r)
	assert.Contains(t, s, "✅ dotfiles check passed")
	assert.Contains(t, s, "categories shared=1")
}

func TestFormatText_WithErrors(t *testing.T) {
	r := NewResult(&CatDiff{
		DfOnly: []string{"devops"},
		Issues: []checkutil.Issue{
			{File: "category:devops", Severity: checkutil.SeverityError, Message: "dotfiles category \"devops\" has no matching data/gh tag"},
		},
	})
	s := FormatText(r)
	assert.Contains(t, s, "❌ dotfiles check failed")
	assert.Contains(t, s, "no matching data/gh tag")
	assert.Contains(t, s, "categories shared=0 df-only=1 gh-only=0")
}

func TestFormatText_WithWarnings(t *testing.T) {
	r := NewResult(&CatDiff{
		Issues: []checkutil.Issue{
			{File: "category:a", Severity: checkutil.SeverityWarn, Message: "warning"},
		},
	})
	s := FormatText(r)
	assert.Contains(t, s, "✅ dotfiles check passed (with warnings)")
}

// --- FormatJSON ---

func TestFormatJSON_OK(t *testing.T) {
	r := NewResult(&CatDiff{Shared: []string{"a"}})
	j := FormatJSON(r)
	assert.Equal(t, "dotfiles check", j["name"])
	assert.Equal(t, true, j["ok"])
	assert.NotNil(t, j["summary"])
	assert.NotNil(t, j["category"])
}

func TestFormatJSON_HasErrors(t *testing.T) {
	r := NewResult(&CatDiff{
		Issues: []checkutil.Issue{
			{Severity: checkutil.SeverityError, Message: "bad"},
		},
	})
	j := FormatJSON(r)
	assert.Equal(t, false, j["ok"])
}

// --- FormatCompact ---

func TestFormatCompact_AllZero(t *testing.T) {
	s := FormatCompact(NewResult(&CatDiff{}))
	assert.Contains(t, s, "categories shared=0 df-only=0 gh-only=0")
}
