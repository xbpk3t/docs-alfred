package skx

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const validBody = "## task\n\n### is\n\nx\n\n## output\n\n**交付：** x\n\n### template\n\n```markdown\nx\n```\n"

func mdPromptWith(role, desc string, pipeline []string, internal bool, body string) string {
	var b strings.Builder
	b.WriteString("---\n")
	b.WriteString("role: " + role + "\n")
	if desc != "" {
		b.WriteString("desc: " + desc + "\n")
	}
	if internal {
		b.WriteString("internal: true\n")
	}
	if len(pipeline) > 0 {
		b.WriteString("pipeline:\n")
		for _, p := range pipeline {
			b.WriteString("  - " + p + "\n")
		}
	}
	b.WriteString("---\n\n")
	b.WriteString(body)
	return b.String()
}

func mdPrompt(role, desc string, pipeline []string, body string) string {
	return mdPromptWith(role, desc, pipeline, false, body)
}

func writePrompt(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
	return path
}

func checkDir(t *testing.T, files map[string]string) *CheckResult {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		writePrompt(t, dir, name, content)
	}
	res, err := CheckDir(dir)
	require.NoError(t, err)
	return res
}

func hasMessage(res *CheckResult, substr string) bool {
	for _, i := range res.Issues {
		if strings.Contains(i.Message, substr) {
			return true
		}
	}
	return false
}

func TestCheckDirValidAtom(t *testing.T) {
	res := checkDir(t, map[string]string{"a.md": mdPrompt("atom", "x", nil, validBody)})
	assert.Equal(t, 1, res.Files)
	assert.Empty(t, res.Issues)
}

func TestCheckDirValidComposite(t *testing.T) {
	res := checkDir(t, map[string]string{
		"a.md": mdPrompt("composite", "x", []string{"b"}, validBody),
		"b.md": mdPrompt("atom", "x", nil, validBody),
	})
	assert.Empty(t, res.Issues)
}

func TestCheckDirMissingFrontmatter(t *testing.T) {
	res := checkDir(t, map[string]string{"a.md": "# Title\n"})
	require.Len(t, res.Issues, 1)
	assert.Contains(t, res.Issues[0].Message, "missing frontmatter")
	assert.True(t, res.HasErrors())
}

func TestCheckDirBadRole(t *testing.T) {
	res := checkDir(t, map[string]string{"a.md": mdPrompt("nope", "x", nil, validBody)})
	require.Len(t, res.Issues, 1)
	assert.Contains(t, res.Issues[0].Message, "role must be atom|composite")
}

func TestCheckDirUnknownFrontmatterKey(t *testing.T) {
	content := "---\nrole: atom\nstatus: draft\n---\n\n" + validBody
	res := checkDir(t, map[string]string{"a.md": content})
	require.Len(t, res.Issues, 1)
	assert.Contains(t, res.Issues[0].Message, `unknown frontmatter key "status"`)
}

func TestCheckDirCompositeRequiresPipeline(t *testing.T) {
	res := checkDir(t, map[string]string{"a.md": mdPrompt("composite", "x", nil, validBody)})
	require.Len(t, res.Issues, 1)
	assert.Contains(t, res.Issues[0].Message, "composite requires non-empty pipeline")
}

func TestCheckDirAtomRejectsPipeline(t *testing.T) {
	res := checkDir(t, map[string]string{
		"a.md": mdPrompt("atom", "x", []string{"b"}, validBody),
		"b.md": mdPrompt("atom", "x", nil, validBody),
	})
	require.Len(t, res.Issues, 1)
	assert.Contains(t, res.Issues[0].Message, "atom must not declare pipeline")
}

func TestCheckDirDanglingPipeline(t *testing.T) {
	res := checkDir(t, map[string]string{"a.md": mdPrompt("composite", "x", []string{"ghost"}, validBody)})
	require.Len(t, res.Issues, 1)
	assert.Contains(t, res.Issues[0].Message, `pipeline target "ghost" has no routable prompt`)
}

func TestCheckDirSelfPipeline(t *testing.T) {
	res := checkDir(t, map[string]string{"a.md": mdPrompt("composite", "x", []string{"a"}, validBody)})
	require.Len(t, res.Issues, 1)
	assert.Contains(t, res.Issues[0].Message, "pipeline includes itself")
}

func TestCheckDirDuplicatePipeline(t *testing.T) {
	res := checkDir(t, map[string]string{
		"a.md": mdPrompt("composite", "x", []string{"b", "b"}, validBody),
		"b.md": mdPrompt("atom", "x", nil, validBody),
	})
	require.Len(t, res.Issues, 1)
	assert.Equal(t, Warning, res.Issues[0].Severity)
	assert.Contains(t, res.Issues[0].Message, "duplicate pipeline entry")
}

func TestCheckDirH1(t *testing.T) {
	res := checkDir(t, map[string]string{"a.md": mdPrompt("atom", "x", nil, "# Title\n\n"+validBody)})
	require.Len(t, res.Issues, 1)
	assert.Contains(t, res.Issues[0].Message, "H1 heading")
	assert.Equal(t, Error, res.Issues[0].Severity)
}

func TestCheckDirH1InsideFenceIgnored(t *testing.T) {
	body := "## task\n\n### is\n\nx\n\n## output\n\n**交付：** x\n\n### template\n\n```text\n# comment\n```\n"
	res := checkDir(t, map[string]string{"a.md": mdPrompt("atom", "x", nil, body)})
	assert.Empty(t, res.Issues)
}

func TestCheckDirBudgetWarning(t *testing.T) {
	body := validBody + strings.Repeat("a", BodyCharWarn+10)
	res := checkDir(t, map[string]string{"a.md": mdPrompt("atom", "x", nil, body)})
	require.Len(t, res.Issues, 1)
	assert.Equal(t, Warning, res.Issues[0].Severity)
	assert.Contains(t, res.Issues[0].Message, "chars >")
	assert.False(t, res.HasErrors())
}

func TestCheckDirDuplicateH2(t *testing.T) {
	body := "## task\n\n### is\n\nx\n\n## workflow\n\n## workflow\n\n## output\n\n**交付：** x\n\n### template\n\nx\n"
	res := checkDir(t, map[string]string{"a.md": mdPrompt("atom", "x", nil, body)})
	assert.True(t, hasMessage(res, "duplicate H2"))
	assert.False(t, res.HasErrors())
}

func TestCheckDirEmptyH2(t *testing.T) {
	body := "## task\n\n### is\n\nx\n\n## workflow\n\n## output\n\n**交付：** x\n\n### template\n\nx\n"
	res := checkDir(t, map[string]string{"a.md": mdPrompt("atom", "x", nil, body)})
	require.Len(t, res.Issues, 1)
	assert.Equal(t, Warning, res.Issues[0].Severity)
	assert.Contains(t, res.Issues[0].Message, "empty H2")
}

func TestCheckDirUnclosedFence(t *testing.T) {
	res := checkDir(t, map[string]string{"a.md": mdPrompt("atom", "x", nil, validBody+"\n```text\nx\n")})
	require.Len(t, res.Issues, 1)
	assert.Equal(t, Warning, res.Issues[0].Severity)
	assert.Contains(t, res.Issues[0].Message, "unclosed")
}

func TestCheckDirPipelineCycle(t *testing.T) {
	res := checkDir(t, map[string]string{
		"a.md": mdPrompt("composite", "x", []string{"b"}, validBody),
		"b.md": mdPrompt("composite", "x", []string{"a"}, validBody),
	})
	require.Len(t, res.Issues, 1)
	assert.Contains(t, res.Issues[0].Message, "pipeline cycle")
}

func TestCheckDirHiddenTargetNotRoutable(t *testing.T) {
	res := checkDir(t, map[string]string{
		"a.md":       mdPrompt("composite", "x", []string{"hidden"}, validBody),
		".hidden.md": mdPromptWith("atom", "x", nil, true, validBody),
	})
	require.Len(t, res.Issues, 1)
	assert.Contains(t, res.Issues[0].Message, `pipeline target "hidden" has no routable prompt`)
}

func TestCheckDirHiddenFileChecked(t *testing.T) {
	res := checkDir(t, map[string]string{
		".hidden.md": mdPromptWith("atom", "x", nil, true, "# Title\n\n"+validBody),
	})
	require.Len(t, res.Issues, 1)
	assert.Contains(t, res.Issues[0].Message, "H1 heading")
}

func TestCheckDirH1ReportsFileLine(t *testing.T) {
	content := mdPrompt("atom", "x", nil, "# Title\n\n"+validBody)
	res := checkDir(t, map[string]string{"a.md": content})
	require.Len(t, res.Issues, 1)
	assert.Contains(t, res.Issues[0].Message, "H1 heading at line 6")
}

func TestCheckDirIndentedCodeNotH1(t *testing.T) {
	body := validBody + "\n    # not a heading\n\t# not a heading\n"
	res := checkDir(t, map[string]string{"a.md": mdPrompt("atom", "x", nil, body)})
	assert.Empty(t, res.Issues)
}

func TestCheckDirIndentedFenceDoesNotHideH1(t *testing.T) {
	body := "    ```\n# real heading\n    ```\n\n" + validBody
	res := checkDir(t, map[string]string{"a.md": mdPrompt("atom", "x", nil, body)})
	require.Len(t, res.Issues, 1)
	assert.Contains(t, res.Issues[0].Message, "H1 heading at line 7")
}

func TestCheckDirBOM(t *testing.T) {
	res := checkDir(t, map[string]string{"a.md": "\uFEFF" + mdPrompt("atom", "x", nil, validBody)})
	assert.Empty(t, res.Issues)
}

func TestCheckDirIndentedFrontmatterDelimiter(t *testing.T) {
	content := "---\nrole: composite\ndesc: |\n  step one\n  ---\n  step two\npipeline:\n  - b\n---\n\n" + validBody
	res := checkDir(t, map[string]string{
		"a.md": content,
		"b.md": mdPrompt("atom", "x", nil, validBody),
	})
	assert.Empty(t, res.Issues)
}

func TestCheckDirLoadErrorPathNotDuplicated(t *testing.T) {
	dir := t.TempDir()
	writePrompt(t, dir, "a.md", "# no frontmatter\n")
	res, err := CheckDir(dir)
	require.NoError(t, err)
	require.Len(t, res.Issues, 1)
	assert.Equal(t, filepath.Join(dir, "a.md"), res.Issues[0].Path)
	assert.NotContains(t, res.Issues[0].Message, dir)
	assert.Contains(t, res.Issues[0].Message, "missing frontmatter")
}

func TestCheckDirDuplicateStemDoesNotLeakEdges(t *testing.T) {
	dir := t.TempDir()
	writePrompt(t, dir, "brk.md", mdPrompt("atom", "x", nil, validBody))
	writePrompt(t, dir, "x.md", mdPrompt("composite", "x", []string{"brk"}, validBody))
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "zzz"), 0o755))
	writePrompt(t, dir, filepath.Join("zzz", "brk.md"), mdPrompt("composite", "x", []string{"x"}, validBody))

	res, err := CheckDir(dir)
	require.NoError(t, err)
	require.Len(t, res.Issues, 1)
	assert.Equal(t, Warning, res.Issues[0].Severity)
	assert.Equal(t, filepath.Join(dir, "zzz", "brk.md"), res.Issues[0].Path)
	assert.Contains(t, res.Issues[0].Message, `duplicate routing name "brk"`)
	assert.NotContains(t, res.Issues[0].Message, "pipeline cycle")
}

func TestCheckDirShadowedSelfReference(t *testing.T) {
	dir := t.TempDir()
	writePrompt(t, dir, "brk.md", mdPrompt("atom", "x", nil, validBody))
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "zzz"), 0o755))
	writePrompt(t, dir, filepath.Join("zzz", "brk.md"), mdPrompt("composite", "x", []string{"brk"}, validBody))

	res, err := CheckDir(dir)
	require.NoError(t, err)
	require.Len(t, res.Issues, 1)
	assert.Equal(t, Warning, res.Issues[0].Severity)
	assert.Contains(t, res.Issues[0].Message, `duplicate routing name "brk"`)
	assert.NotContains(t, res.Issues[0].Message, "pipeline includes itself")
}

func TestCheckDirUppercaseHeading(t *testing.T) {
	body := "## task\n\n### Is\n\nx\n\n## output\n\n**交付：** x\n\n### template\n\nx\n"
	res := checkDir(t, map[string]string{"a.md": mdPrompt("atom", "x", nil, body)})
	assert.True(t, res.HasErrors())
	assert.True(t, hasMessage(res, "lowercase English"))
}

func TestCheckDirCJKHeading(t *testing.T) {
	body := "## task\n\n### 是\n\nx\n\n## output\n\n**交付：** x\n\n### template\n\nx\n"
	res := checkDir(t, map[string]string{"a.md": mdPrompt("atom", "x", nil, body)})
	assert.True(t, res.HasErrors())
	assert.True(t, hasMessage(res, "lowercase English"))
}

func TestCheckDirMissingTask(t *testing.T) {
	body := "## output\n\n**交付：** x\n\n### template\n\nx\n"
	res := checkDir(t, map[string]string{"a.md": mdPrompt("atom", "x", nil, body)})
	assert.True(t, res.HasErrors())
	assert.True(t, hasMessage(res, `missing H2 "task"`))
}

func TestCheckDirMissingOutput(t *testing.T) {
	body := "## task\n\n### is\n\nx\n"
	res := checkDir(t, map[string]string{"a.md": mdPrompt("atom", "x", nil, body)})
	assert.True(t, res.HasErrors())
	assert.True(t, hasMessage(res, `missing H2 "output"`))
}

func TestCheckDirMissingIs(t *testing.T) {
	body := "## task\n\n### input\n\n- x\n\n## output\n\n**交付：** x\n\n### template\n\nx\n"
	res := checkDir(t, map[string]string{"a.md": mdPrompt("atom", "x", nil, body)})
	assert.True(t, res.HasErrors())
	assert.True(t, hasMessage(res, "task missing ### is"))
}

func TestCheckDirRulesMissingMust(t *testing.T) {
	body := "## task\n\n### is\n\nx\n\n## rules\n\n### must not\n\n- x\n\n## output\n\n**交付：** x\n\n### template\n\nx\n"
	res := checkDir(t, map[string]string{"a.md": mdPrompt("atom", "x", nil, body)})
	assert.True(t, res.HasErrors())
	assert.True(t, hasMessage(res, "rules missing ### must"))
}

func TestCheckDirUnknownSubkey(t *testing.T) {
	body := "## task\n\n### why\n\nx\n\n## output\n\n**交付：** x\n\n### template\n\nx\n"
	res := checkDir(t, map[string]string{"a.md": mdPrompt("atom", "x", nil, body)})
	assert.True(t, res.HasErrors())
	assert.True(t, hasMessage(res, `H3 "why" not allowed under "task"`))
}

func TestCheckDirWhatSubkey(t *testing.T) {
	body := "## task\n\n### what\n\nphilosophy\n\n### is\n\nx\n\n## output\n\n**交付：** x\n\n### template\n\nx\n"
	res := checkDir(t, map[string]string{"a.md": mdPrompt("atom", "x", nil, body)})
	assert.False(t, res.HasErrors())
}

func TestCheckDirTaskSubkeyOrder(t *testing.T) {
	body := "## task\n\n### input\n\n- x\n\n### is\n\nx\n\n## output\n\n**交付：** x\n\n### template\n\nx\n"
	res := checkDir(t, map[string]string{"a.md": mdPrompt("atom", "x", nil, body)})
	assert.True(t, res.HasErrors())
	assert.True(t, hasMessage(res, "out of order under \"task\""))
}

func TestCheckDirWorkflowNumbered(t *testing.T) {
	body := "## task\n\n### is\n\nx\n\n## workflow\n\n### 1. explore\n\nx\n\n## output\n\n**交付：** x\n\n### template\n\nx\n"
	res := checkDir(t, map[string]string{"a.md": mdPrompt("atom", "x", nil, body)})
	assert.True(t, res.HasErrors())
	assert.True(t, hasMessage(res, "unnumbered"))
}

func TestCheckDirOutputBoth(t *testing.T) {
	body := "## task\n\n### is\n\nx\n\n## output\n\n**交付：** x\n\n### template\n\nx\n\n### struct\n\nx\n"
	res := checkDir(t, map[string]string{"a.md": mdPrompt("atom", "x", nil, body)})
	assert.True(t, res.HasErrors())
	assert.True(t, hasMessage(res, "exactly one of ### template / ### struct"))
}

func TestCheckDirOutputMissingTemplate(t *testing.T) {
	body := "## task\n\n### is\n\nx\n\n## output\n\n**交付：** x\n"
	res := checkDir(t, map[string]string{"a.md": mdPrompt("atom", "x", nil, body)})
	assert.True(t, res.HasErrors())
	assert.True(t, hasMessage(res, "exactly one of ### template / ### struct"))
}

func TestCheckDirHintNotLast(t *testing.T) {
	body := "## task\n\n### is\n\nx\n\n## output\n\n**交付：** x\n\n### hint\n\n- x\n\n### template\n\nx\n"
	res := checkDir(t, map[string]string{"a.md": mdPrompt("atom", "x", nil, body)})
	assert.True(t, res.HasErrors())
	assert.True(t, hasMessage(res, "### hint must be last"))
}

func TestCheckDirVerifyNotLast(t *testing.T) {
	body := "## task\n\n### is\n\nx\n\n## workflow\n\n### verify\n\nx\n\n### explore\n\nx\n\n## output\n\n**交付：** x\n\n### template\n\nx\n"
	res := checkDir(t, map[string]string{"a.md": mdPrompt("atom", "x", nil, body)})
	assert.True(t, res.HasErrors())
	assert.True(t, hasMessage(res, "### verify must be the last"))
}

func TestCheckDirMissingDelivery(t *testing.T) {
	body := "## task\n\n### is\n\nx\n\n## output\n\n### template\n\nx\n"
	res := checkDir(t, map[string]string{"a.md": mdPrompt("atom", "x", nil, body)})
	assert.True(t, res.HasErrors())
	assert.True(t, hasMessage(res, "missing **交付：**"))
}

func TestCheckDirH2OutOfOrder(t *testing.T) {
	body := "## output\n\n**交付：** x\n\n### template\n\nx\n\n## task\n\n### is\n\nx\n"
	res := checkDir(t, map[string]string{"a.md": mdPrompt("atom", "x", nil, body)})
	assert.True(t, res.HasErrors())
	assert.True(t, hasMessage(res, "out of order"))
}

func TestCheckDirInternalMismatchDot(t *testing.T) {
	res := checkDir(t, map[string]string{".hidden.md": mdPrompt("atom", "x", nil, validBody)})
	assert.True(t, res.HasErrors())
	assert.True(t, hasMessage(res, "must match dot filename"))
}

func TestCheckDirInternalMismatchFlag(t *testing.T) {
	res := checkDir(t, map[string]string{"visible.md": mdPromptWith("atom", "x", nil, true, validBody)})
	assert.True(t, res.HasErrors())
	assert.True(t, hasMessage(res, "must match dot filename"))
}

func TestCheckDirInternalOK(t *testing.T) {
	res := checkDir(t, map[string]string{".hidden.md": mdPromptWith("atom", "x", nil, true, validBody)})
	assert.Empty(t, res.Issues)
}
