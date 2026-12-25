package opencli

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCommandForURL_twitterThread(t *testing.T) {
	tests := []struct {
		name     string
		url      string
		wantAdap string
		wantSub  string // first arg after adapter
	}{
		{
			name:     "x.com status URL",
			url:      "https://x.com/user/status/123456789",
			wantAdap: "twitter",
			wantSub:  "thread",
		},
		{
			name:     "twitter.com status URL",
			url:      "https://twitter.com/user/status/123456789",
			wantAdap: "twitter",
			wantSub:  "thread",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			adapter, args := CommandForURL(tt.url)
			assert.Equal(t, tt.wantAdap, adapter)
			require.GreaterOrEqual(t, len(args), 1)
			assert.Equal(t, tt.wantSub, args[0])
		})
	}
}

func TestCommandForURL_weixinDownload(t *testing.T) {
	tests := []struct {
		name string
		url  string
	}{
		{
			name: "weixin article URL",
			url:  "https://mp.weixin.qq.com/s/abc123",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			adapter, args := CommandForURL(tt.url)
			assert.Equal(t, "weixin", adapter)
			require.GreaterOrEqual(t, len(args), 1)
			assert.Equal(t, "download", args[0])
			require.GreaterOrEqual(t, len(args), 2)
			assert.Equal(t, urlFlag, args[1])
			require.GreaterOrEqual(t, len(args), 3)
			assert.Equal(t, tt.url, args[2])
		})
	}
}

func TestCommandForURL_tcoNoLongerRouted(t *testing.T) {
	url := "https://t.co/abc123"
	adapter, args := CommandForURL(url)
	assert.Equal(t, "web", adapter, "t.co should fall through to web")
	require.GreaterOrEqual(t, len(args), 1)
	assert.Equal(t, subcmdRead, args[0])
}

func TestCommandForURL_bilibili(t *testing.T) {
	adapter, args := CommandForURL("https://www.bilibili.com/video/BV1xx411c7mD")
	assert.Equal(t, "bilibili", adapter)
	require.GreaterOrEqual(t, len(args), 1)
	assert.Equal(t, subcmdVideo, args[0])

	// Query params should be stripped
	adapter2, args2 := CommandForURL("https://www.bilibili.com/video/BV1xx411c7mD/?spm_id_from=333.1387")
	assert.Equal(t, "bilibili", adapter2)
	for _, a := range args2 {
		assert.NotContains(t, a, "spm_id_from", "args should have query params stripped")
	}
}

func TestCommandForURL_youtube(t *testing.T) {
	adapter, args := CommandForURL("https://www.youtube.com/watch?v=abc123")
	assert.Equal(t, "youtube", adapter)
	require.GreaterOrEqual(t, len(args), 1)
	assert.Equal(t, subcmdVideo, args[0])
}

func TestCommandForURL_reddit(t *testing.T) {
	adapter, _ := CommandForURL("https://www.reddit.com/r/programming/comments/abc/")
	assert.Equal(t, "reddit", adapter)
}

func TestCommandForURL_hackernews(t *testing.T) {
	adapter, _ := CommandForURL("https://news.ycombinator.com/item?id=123")
	assert.Equal(t, "hackernews", adapter)
}

func TestCommandForURL_zhihuQuestion(t *testing.T) {
	adapter, args := CommandForURL("https://www.zhihu.com/question/35129528")
	assert.Equal(t, "zhihu", adapter)
	// yaml, not md: the driver parses the answer rows structurally.
	assert.Equal(t, []string{"question", "35129528", "--format", "yaml", "--limit", "3"}, args)
}

func TestCommandForURL_zhihuAnswer(t *testing.T) {
	adapter, args := CommandForURL("https://www.zhihu.com/question/35129528/answer/123456789")
	assert.Equal(t, "zhihu", adapter)
	// Answer permalinks match both zhihu routes; only answer-detail returns the
	// full answer body (question truncates every answer to a 200-char preview).
	assert.Equal(t, []string{"answer-detail", "https://www.zhihu.com/question/35129528/answer/123456789", "--format", "yaml"}, args)
}

func TestCommandForURL_hackerNewsItem(t *testing.T) {
	adapter, args := CommandForURL("https://news.ycombinator.com/item?id=34218003")
	assert.Equal(t, AdapterHN, adapter)
	assert.Equal(t, []string{"read", "34218003", "--format", "md"}, args)
}

func TestCommandForURL_hackerNewsNonItemFallsBackToWeb(t *testing.T) {
	adapter, _ := CommandForURL("https://news.ycombinator.com/newest")
	assert.Equal(t, AdapterWeb, adapter, "a non-item HN page has no read id and should use web read")
}

func TestSubcommandForURL(t *testing.T) {
	assert.Equal(t, SubcmdZhihuQuestion, SubcommandForURL("https://www.zhihu.com/question/35129528"))
	assert.Equal(t, SubcmdZhihuAnswerDetail, SubcommandForURL("https://www.zhihu.com/question/35129528/answer/1"))
	assert.Equal(t, subcmdVideo, SubcommandForURL("https://www.youtube.com/watch?v=abc"))
	assert.Equal(t, "", SubcommandForURL("https://example.com/whatever"))
}

// The unit detector and the fetch driver both branch on which zhihu page a URL
// is; both must agree with the route table's dispatch.
func TestZhihuSubcommandsMatchRouteTable(t *testing.T) {
	for _, rawURL := range []string{
		"https://www.zhihu.com/question/35129528",
		"https://www.zhihu.com/question/35129528/answer/123456789",
	} {
		adapter, args := CommandForURL(rawURL)
		require.Equal(t, AdapterZhihu, adapter)
		assert.Equal(t, args[0], SubcommandForURL(rawURL), "SubcommandForURL must equal argsForRoute's first element")
	}
}

func TestCommandForURL_zhuanlan(t *testing.T) {
	adapter, args := CommandForURL("https://zhuanlan.zhihu.com/p/123456789")
	assert.Equal(t, AdapterZhihu, adapter, "zhuanlan uses the zhihu session, not generic web")
	require.GreaterOrEqual(t, len(args), 1)
	assert.Equal(t, SubcmdZhihuDownload, args[0])
	assert.Contains(t, args, urlFlag)
	assert.Contains(t, args, formatJSON)
}

func TestCommandForURL_genericWeb(t *testing.T) {
	adapter, args := CommandForURL("https://example.com/article")
	assert.Equal(t, "web", adapter)
	require.GreaterOrEqual(t, len(args), 2)
	assert.Equal(t, urlFlag, args[1])
}

func TestIsTcoURL(t *testing.T) {
	tests := []struct {
		url  string
		want bool
	}{
		{"https://t.co/abc123", true},
		{"https://t.co/zpIcP8e6rs", true},
		{"http://t.co/xyz", true},
		{"https://x.com/user/status/123", false},
		{"https://example.com", false},
		{"not-a-url", false},
		{"", false},
	}
	for _, tt := range tests {
		t.Run(tt.url, func(t *testing.T) {
			assert.Equal(t, tt.want, IsTcoURL(tt.url))
		})
	}
}

func TestCleanXMediaSuffix(t *testing.T) {
	tests := []struct {
		url  string
		want string
	}{
		{
			"https://x.com/user/status/123456789/photo/1",
			"https://x.com/user/status/123456789/",
		},
		{
			"https://x.com/user/status/123456789/video/1",
			"https://x.com/user/status/123456789/",
		},
		{
			"https://twitter.com/user/status/123456789/photo/1",
			"https://twitter.com/user/status/123456789/",
		},
		{
			"https://x.com/user/status/123456789",
			"https://x.com/user/status/123456789",
		},
		{
			"https://x.com/user/status/123456789/",
			"https://x.com/user/status/123456789/",
		},
		{
			"https://example.com/photo/1",
			"https://example.com/photo/1",
		},
		{
			"https://bilibili.com/video/BV1xx/photo/1",
			"https://bilibili.com/video/BV1xx/photo/1",
		},
		{
			"not-a-url",
			"not-a-url",
		},
		{
			"",
			"",
		},
	}
	for _, tt := range tests {
		t.Run(tt.url, func(t *testing.T) {
			assert.Equal(t, tt.want, CleanXMediaSuffix(tt.url))
		})
	}
}

func TestHasAdapter(t *testing.T) {
	tests := []struct {
		url  string
		want bool
	}{
		{"https://x.com/user/status/123", true},
		{"https://twitter.com/user", true},
		{"https://www.youtube.com/watch?v=abc", true},
		{"https://www.bilibili.com/video/BV1xx", true},
		{"https://mp.weixin.qq.com/s/abc", true},
		{"https://www.zhihu.com/question/123", true},
		{"https://www.reddit.com/r/test", true},
		{"https://news.ycombinator.com/item?id=1", true},
		{"https://zhuanlan.zhihu.com/p/123", true},
		{"https://chat.deepseek.com/a/chat/s/1e5247ca-dcf0-4db3-9105-89e5c400ce0f", true},
		{"https://grok.com/c/382ecc27-daee-4b2d-982c-cfb4fbfa86c9?rid=7f1c63fc", true},
		{"https://chatgpt.com/c/6b137a13-b95c-83e8-bab2-93d916a0253d", true},
		{"https://t.co/abc123", false},
		{"https://example.com", false},
	}
	for _, tt := range tests {
		t.Run(tt.url, func(t *testing.T) {
			assert.Equal(t, tt.want, HasAdapter(tt.url))
		})
	}
}

func TestNeedsSiteAdapter(t *testing.T) {
	assert.True(t, NeedsSiteAdapter("https://www.bilibili.com/video/BV1xx"))
	assert.True(t, NeedsSiteAdapter("https://mp.weixin.qq.com/s/abc"))
	assert.True(t, NeedsSiteAdapter("https://chat.deepseek.com/a/chat/s/1e5247ca-dcf0-4db3-9105-89e5c400ce0f"))
	assert.True(t, NeedsSiteAdapter("https://grok.com/c/382ecc27-daee-4b2d-982c-cfb4fbfa86c9"))
	assert.True(t, NeedsSiteAdapter("https://chatgpt.com/c/6b137a13-b95c-83e8-bab2-93d916a0253d"))
	// Web-read routes still run through opencli, but a plain HTTP fetch can
	// serve the same page, so they do not need to reserve the browser.
	assert.False(t, NeedsSiteAdapter("https://www.bilibili.com/opus/123"))
	assert.False(t, NeedsSiteAdapter("https://example.com/article"))
}

func TestURLMatchesDomain_InvalidURL(t *testing.T) {
	// Invalid URLs should not match any domain
	assert.False(t, urlMatchesDomain("%zz", []string{"example.com"}))
}

func TestURLMatchesDomain_Subdomain(t *testing.T) {
	assert.True(t, urlMatchesDomain("https://www.example.com/path", []string{"example.com"}))
	assert.True(t, urlMatchesDomain("https://example.com/path", []string{"example.com"}))
	assert.False(t, urlMatchesDomain("https://notexample.com/path", []string{"example.com"}))
}

func TestExtractZhihuQuestionID_NoQuestionPrefix(t *testing.T) {
	assert.Empty(t, extractZhihuQuestionID("/answer/123"))
}

func TestExtractZhihuQuestionID_NonNumericID(t *testing.T) {
	assert.Empty(t, extractZhihuQuestionID("/question/abc"))
}

func TestExtractZhihuQuestionID_EmptyPath(t *testing.T) {
	assert.Empty(t, extractZhihuQuestionID("/"))
}

func TestExtractZhihuQuestionID_RootOnly(t *testing.T) {
	assert.Empty(t, extractZhihuQuestionID(""))
}

func TestIsTcoURL_InvalidURL(t *testing.T) {
	assert.False(t, IsTcoURL("%zz"))
}

func TestCleanXMediaSuffix_InvalidURL(t *testing.T) {
	assert.Equal(t, "%zz", CleanXMediaSuffix("%zz"))
}

func TestIsNumeric(t *testing.T) {
	assert.True(t, isNumeric("123"))
	assert.True(t, isNumeric("0"))
	assert.False(t, isNumeric("abc"))
	assert.False(t, isNumeric(""))
	assert.False(t, isNumeric("12a"))
}

// A zhihu URL with no question id is not a question page: the zhihu subcommands
// take a numeric id, so routing it to `zhihu question <url>` could only fail.
// It falls through to the generic web read instead.
func TestCommandForURL_zhihuNoQuestionID(t *testing.T) {
	adapter, args := CommandForURL("https://www.zhihu.com/hot")
	assert.Equal(t, AdapterWeb, adapter)
	assert.Contains(t, args, "https://www.zhihu.com/hot")
	assert.NotContains(t, args, "--limit")
	assert.Empty(t, SubcommandForURL("https://www.zhihu.com/hot"))
}

// limit 0 must omit the flag entirely (the branch guards `r.limit > 0`).
func TestArgsForRoute_zhihuLimitZero(t *testing.T) {
	args := argsForRoute(&route{adapter: AdapterZhihu, subcmd: SubcmdZhihuQuestion, limit: 0},
		"https://www.zhihu.com/question/123/answer/456")
	assert.Equal(t, []string{"question", "123", "--format", "md"}, args)
}

func TestCommandForURL_bilibiliOpusUsesWebRead(t *testing.T) {
	adapter, args := CommandForURL("https://www.bilibili.com/opus/1263511874497937408")
	assert.Equal(t, AdapterWeb, adapter, "opus posts have no BV id; use web read")
	assert.Equal(t, []string{"read", "--url", "https://www.bilibili.com/opus/1263511874497937408", "--stdout"}, args)
}

func TestCommandForURL_bilibiliReadUsesWebRead(t *testing.T) {
	adapter, _ := CommandForURL("https://www.bilibili.com/read/cv53618808/")
	assert.Equal(t, AdapterWeb, adapter)
}

func TestCommandForURL_bilibiliVideoStillUsesVideoAdapter(t *testing.T) {
	adapter, args := CommandForURL("https://www.bilibili.com/video/BV1xx411c7mD")
	assert.Equal(t, AdapterBilibili, adapter)
	assert.Equal(t, subcmdVideo, args[0])
}

func TestCommandForURL_chatAdapters(t *testing.T) {
	tests := []struct {
		name     string
		url      string
		wantAdap string
		wantArgs []string
	}{
		{
			name:     "deepseek conversation URL",
			url:      "https://chat.deepseek.com/a/chat/s/1e5247ca-dcf0-4db3-9105-89e5c400ce0f",
			wantAdap: AdapterDeepseek,
			wantArgs: []string{
				"detail",
				"https://chat.deepseek.com/a/chat/s/1e5247ca-dcf0-4db3-9105-89e5c400ce0f",
				"--format", "json",
				"--site-session", "ephemeral",
			},
		},
		{
			name:     "grok conversation URL drops rid query",
			url:      "https://grok.com/c/382ecc27-daee-4b2d-982c-cfb4fbfa86c9?rid=7f1c63fc-e13c-4967-9a3d-bac890f8eef4",
			wantAdap: AdapterGrok,
			wantArgs: []string{
				"detail",
				"https://grok.com/c/382ecc27-daee-4b2d-982c-cfb4fbfa86c9",
				"--format", "json",
				"--markdown", "true",
			},
		},
		{
			name:     "chatgpt conversation URL",
			url:      "https://chatgpt.com/c/6b137a13-b95c-83e8-bab2-93d916a0253d",
			wantAdap: AdapterChatGPT,
			wantArgs: []string{
				"detail",
				"https://chatgpt.com/c/6b137a13-b95c-83e8-bab2-93d916a0253d",
				"--format", "json",
				"--site-session", "ephemeral",
				"--markdown", "true",
				"--wait", "true",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			adapter, args := CommandForURL(tt.url)
			assert.Equal(t, tt.wantAdap, adapter)
			assert.Equal(t, tt.wantArgs, args)
			assert.Equal(t, "detail", SubcommandForURL(tt.url))
		})
	}
}

func TestCommandForURL_chatDomainsWithoutConversationPathFallBackToWeb(t *testing.T) {
	for _, rawURL := range []string{
		"https://chat.deepseek.com/",
		"https://grok.com/",
		"https://chatgpt.com/",
	} {
		t.Run(rawURL, func(t *testing.T) {
			adapter, args := CommandForURL(rawURL)
			assert.Equal(t, AdapterWeb, adapter)
			assert.Equal(t, subcmdRead, args[0])
			assert.Empty(t, SubcommandForURL(rawURL))
			assert.False(t, NeedsSiteAdapter(rawURL))
		})
	}
}
