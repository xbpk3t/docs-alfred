package prompt

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/xbpk3t/docs-alfred/internal/docs/wiki/types"
)

func TestSelectDomainRoutes(t *testing.T) {
	tests := []struct {
		name string
		url  string
		unit types.UnitType
		want string
	}{
		{
			name: "nix-about github repo uses quick-judgment prompt",
			url:  "https://github.com/nix-community/nix-about",
			unit: types.UnitArticle,
			want: "nix-repo.txt",
		},
		{
			name: "nix-about with trailing path and query still matches",
			url:  "https://github.com/nix-community/nix-about/blob/main/README.md?plain=1",
			unit: types.UnitArticle,
			want: "nix-repo.txt",
		},
		{
			name: "nix-about on gitlab matches",
			url:  "https://gitlab.com/foo/nix-about",
			unit: types.UnitArticle,
			want: "nix-repo.txt",
		},
		{
			name: "other github repo falls back to article",
			url:  "https://github.com/foo/bar",
			unit: types.UnitArticle,
			want: "classify-json.txt",
		},
		{
			name: "lookalike host does not match",
			url:  "https://github.com.evil.test/nix-about",
			unit: types.UnitArticle,
			want: "classify-json.txt",
		},
		{
			name: "domain route does not hijack qna unit",
			url:  "https://github.com/nix-community/nix-about/discussions/1",
			unit: types.UnitQnA,
			want: "qna-summary.txt",
		},
		{
			name: "domain route does not hijack answer unit",
			url:  "https://github.com/nix-community/nix-about/answer/1",
			unit: types.UnitAnswer,
			want: "answer-summary.txt",
		},
		{
			name: "userinfo on github host still matches domain route",
			url:  "https://user:pw@github.com/nix-community/nix-about",
			unit: types.UnitArticle,
			want: "nix-repo.txt",
		},
		{
			name: "uppercase scheme and host match case-insensitively",
			url:  "HTTPS://GITHUB.COM/nix-community/nix-about",
			unit: types.UnitArticle,
			want: "nix-repo.txt",
		},
		{
			name: "target in query string on another host does not match",
			url:  "https://evil.test/?u=https://github.com/nix-community/nix-about",
			unit: types.UnitArticle,
			want: "classify-json.txt",
		},
		{
			name: "malformed url falls back to unit",
			url:  "://bad-url/nix-about",
			unit: types.UnitArticle,
			want: "classify-json.txt",
		},
		{
			name: "chatgpt conversation uses timeline prompt",
			url:  "https://chatgpt.com/c/6b137a13-b95c-83e8-bab2-93d916a0253d",
			unit: types.UnitArticle,
			want: "ai-chat.txt",
		},
		{
			name: "grok conversation uses timeline prompt",
			url:  "https://grok.com/c/382ecc27-daee-4b2d-982c-cfb4fbfa86c9?rid=7f1c63fc",
			unit: types.UnitArticle,
			want: "ai-chat.txt",
		},
		{
			name: "deepseek conversation uses timeline prompt",
			url:  "https://chat.deepseek.com/a/chat/s/1e5247ca-dcf0-4db3-9105-89e5c400ce0f",
			unit: types.UnitArticle,
			want: "ai-chat.txt",
		},
		{
			name: "chatgpt home does not use timeline prompt",
			url:  "https://chatgpt.com/",
			unit: types.UnitArticle,
			want: "classify-json.txt",
		},
		{
			name: "chatgpt lookalike host does not use timeline prompt",
			url:  "https://chatgpt.com.evil.test/c/abc",
			unit: types.UnitArticle,
			want: "classify-json.txt",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, Select(tt.url, tt.unit))
		})
	}
}

func TestSelectUnitFallbacks(t *testing.T) {
	assert.Equal(t, "qna-summary.txt", Select("https://www.zhihu.com/question/123", types.UnitQnA))
	assert.Equal(t, "answer-summary.txt", Select("https://www.zhihu.com/question/123/answer/456", types.UnitAnswer))
	assert.Equal(t, "classify-json.txt", Select("https://example.com/post", types.UnitArticle))
	assert.Equal(t, "classify-json.txt", Select("https://example.com/post", types.UnitType("unknown")))
}

func TestSelectDetailModeFromRouteTable(t *testing.T) {
	nix := SelectDetail("https://github.com/nix-community/nix-about", types.UnitArticle)
	assert.Equal(t, "nix-repo.txt", nix.File)
	assert.Equal(t, "quick-repo", nix.Mode)

	fallback := SelectDetail("https://example.com/post", types.UnitArticle)
	assert.Equal(t, "classify-json.txt", fallback.File)
	assert.Empty(t, fallback.Mode, "fallback routes must use the standard schema")

	chat := SelectDetail("https://chatgpt.com/c/6b137a13-b95c-83e8-bab2-93d916a0253d", types.UnitArticle)
	assert.Equal(t, "ai-chat.txt", chat.File)
	assert.Equal(t, ModeChat, chat.Mode)
}

func TestEveryRouteTemplateExists(t *testing.T) {
	names := make(map[string]bool)
	for _, r := range routes {
		names[r.promptFile] = true
	}
	for _, name := range unitFallbacks {
		names[name] = true
	}
	data := struct {
		CandidateTree string
		Title         string
		URL           string
		ContentType   string
		Content       string
		TopicPath     string
		WikiType      string
		PromptMode    string
	}{
		CandidateTree: "- path: AI/LLM/demo | title: Demo | source: test",
		Title:         "title",
		URL:           "https://example.com",
		ContentType:   "text",
		Content:       "body",
	}

	// Render already fails on an undefined {{template}} reference. These
	// markers additionally guard against a shared {{define}} body being
	// emptied or rewritten without changing the reference.
	requiredMarkers := map[string][]string{
		"classify-json.txt":  {"## Output Schema", "## 类型约束", "候选 topic path", "- **输出语言**"},
		"qna-summary.txt":    {"## Output Schema", "## 类型约束", "候选 topic path", "- **输出语言**"},
		"answer-summary.txt": {"## Output Schema", "## 类型约束", "候选 topic path", "- **输出语言**"},
		"nix-repo.txt":       {"## Output Schema", "## 类型约束", "候选 topic path", "- **输出语言**"},
		"ai-chat.txt":        {"## Output Schema", "候选 topic path", "- **输出语言**", "**Me**", "**AI**", "关键结论 / 决策"},
	}

	for name := range names {
		out, err := Render(name, data)
		require.NoError(t, err, "template %s must be renderable", name)
		assert.NotContains(t, out, "{{", "template %s has unresolved action", name)
		for _, marker := range requiredMarkers[name] {
			assert.Contains(t, out, marker, "template %s must include shared section %q", name, marker)
		}
	}
}

func TestSharedSchemaModeBranches(t *testing.T) {
	data := struct {
		CandidateTree string
		Title         string
		URL           string
		ContentType   string
		Content       string
		TopicPath     string
		WikiType      string
		PromptMode    string
	}{
		CandidateTree: "- path: AI/LLM/demo | title: Demo | source: test",
		Title:         "title",
		URL:           "https://example.com",
		ContentType:   "text",
		Content:       "body",
	}

	data.PromptMode = ""
	standard, err := Render("classify-json.txt", data)
	require.NoError(t, err)
	assert.Contains(t, standard, `"contentType": "text|video|audio"`)
	assert.Contains(t, standard, `"contentType": "text|media|repo"`)
	assert.Contains(t, standard, "3-5 句概括")

	data.PromptMode = "quick-repo"
	quick, err := Render("nix-repo.txt", data)
	require.NoError(t, err)
	assert.Contains(t, quick, `"contentType": "text",`)
	assert.Contains(t, quick, `"contentType": "repo",`)
	assert.Contains(t, quick, "2-3 句快速判断")
	assert.NotContains(t, quick, `"contentType": "text|video|audio"`)

	data.PromptMode = ModeChat
	chat, err := Render("ai-chat.txt", data)
	require.NoError(t, err)
	assert.Contains(t, chat, `"timeline":`)
	assert.Contains(t, chat, `"author": "ChatGPT|Grok|DeepSeek"`)
	assert.Contains(t, chat, "## Turn")
	assert.NotContains(t, chat, `"summary": {`)
}

func TestChatChunkAndSummaryTemplatesRender(t *testing.T) {
	data := struct {
		CandidateTree string
		Title         string
		URL           string
		ContentType   string
		Content       string
		TopicPath     string
		WikiType      string
		PromptMode    string
	}{
		CandidateTree: "- path: AI/LLM/demo | title: Demo | source: test",
		Title:         "title",
		URL:           "https://chatgpt.com/c/abc",
		ContentType:   "text",
		Content:       "body",
	}
	chunk, err := Render("ai-chat-chunk.txt", data)
	require.NoError(t, err)
	assert.Contains(t, chunk, "对话片段")
	assert.Contains(t, chunk, `"turns"`)
	assert.Contains(t, chunk, `"digest"`)
	assert.NotContains(t, chunk, "{{")

	data.PromptMode = ModeChat
	summary, err := Render("ai-chat-summary.txt", data)
	require.NoError(t, err)
	assert.Contains(t, summary, "各片段要点")
	assert.Contains(t, summary, `"timeline":`)
	assert.NotContains(t, summary, `"summary": {`)
	assert.NotContains(t, summary, "{{")
}
