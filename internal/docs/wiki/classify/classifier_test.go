package classify

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/xbpk3t/docs-alfred/internal/docs/wiki/fetch"
	"github.com/xbpk3t/docs-alfred/internal/docs/wiki/prompt"
	"github.com/xbpk3t/docs-alfred/internal/docs/wiki/types"
	"github.com/xbpk3t/docs-alfred/internal/gh/index"
	"github.com/xbpk3t/docs-alfred/pkg/ai"
	"github.com/xbpk3t/docs-alfred/pkg/textutil"
)

func TestRenderPrompt(t *testing.T) {
	promptData := &promptData{
		Title:         "A title",
		URL:           "https://example.com/post",
		Content:       "A summary",
		CandidateTree: "- path: ai/tool/demo | title: Demo | source: test",
	}
	for _, name := range []string{"classify-json.txt", "qna-summary.txt"} {
		prompt, err := prompt.Render(name, promptData)
		require.NoError(t, err, "prompt.Render() error")

		for _, want := range []string{"A title", "https://example.com/post", "A summary"} {
			assert.Contains(t, prompt, want, "rendered prompt should contain %q", want)
		}
		assert.NotContains(t, prompt, "{{", "rendered prompt should not contain template marker")
	}
}

func TestRejectedClassifyResultPreservesDiagnostics(t *testing.T) {
	result := rejectedClassifyResult(&aiClassification{
		TopicPath:         "ai/tool/demo",
		WikiType:          types.TypeInbox,
		ContentType:       types.ContentText,
		Summary:           &types.StructuredSummary{Overview: "manual summary", WorthNoting: ""},
		Confidence:        0.42,
		NeedsManualReview: true,
	}, types.ContentText, assert.AnError)

	require.NotNil(t, result)
	assert.Equal(t, "ai/tool/demo", result.TopicPath)
	assert.Equal(t, types.TypeInbox, result.WikiType)
	require.NotNil(t, result.Summary)
	assert.Equal(t, "manual summary", result.Summary.Overview)
	assert.Equal(t, 0.42, result.Confidence)
	assert.True(t, result.NeedsManualReview)
	assert.Contains(t, result.RejectReason, assert.AnError.Error())
}

func TestClassificationCandidatesRetriesRemoteCatalogAfterFailure(t *testing.T) {
	classifier := NewClassifier(nil, t.TempDir(), "")
	calls := 0
	classifier.loadGHTopics = func() ([]ghindex.TopicCandidate, error) {
		calls++
		if calls == 1 {
			return nil, errors.New("temporary remote failure")
		}

		return []ghindex.TopicCandidate{{Path: "remote/tool/demo", Source: "gh:config"}}, nil
	}

	first, err := classifier.classificationCandidates(context.Background(), "https://example.com", "title", "content")
	require.Error(t, err)
	assert.Nil(t, first)

	second, err := classifier.classificationCandidates(context.Background(), "https://example.com", "title", "content")
	require.NoError(t, err)
	assertCandidatePath(t, second, "remote/tool/demo")
	require.Equal(t, 2, calls)
}

func TestClassificationCandidatesReturnsErrorWhenRemoteUnavailable(t *testing.T) {
	classifier := NewClassifier(nil, t.TempDir(), "")
	classifier.loadGHTopics = func() ([]ghindex.TopicCandidate, error) {
		return nil, errors.New("remote down")
	}

	candidates, err := classifier.classificationCandidates(context.Background(), "https://example.com", "title", "content")

	require.Error(t, err)
	assert.Nil(t, candidates)
}

func TestTruncateKeepsUTF8Valid(t *testing.T) {
	result := textutil.TruncateUTF8(strings.Repeat("你好", 20), 5)

	assert.True(t, utf8.ValidString(result))
	assert.Equal(t, "你...", result)
}

func assertCandidatePath(t *testing.T, candidates []ghindex.TopicCandidate, want string) {
	t.Helper()
	for _, candidate := range candidates {
		if candidate.Path == want {
			return
		}
	}
	assert.Failf(t, "missing candidate", "want %s in %#v", want, candidates)
}

// --- validateAIClassificationBasics ---

func TestValidateAIClassificationBasicsNilResult(t *testing.T) {
	c := NewClassifier(nil, t.TempDir(), "")
	err := c.validateAIClassificationBasics(nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "nil")
}

func TestValidateAIClassificationBasicsNeedsManualReview(t *testing.T) {
	c := NewClassifier(nil, t.TempDir(), "")
	err := c.validateAIClassificationBasics(&aiClassification{
		NeedsManualReview: true,
		WikiType:          types.TypeDeepDive,
		Confidence:        0.9,
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "manual review")
}

func TestValidateAIClassificationBasicsLowConfidence(t *testing.T) {
	c := NewClassifier(nil, t.TempDir(), "")
	err := c.validateAIClassificationBasics(&aiClassification{
		WikiType:   types.TypeDeepDive,
		Confidence: 0.01,
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "confidence")
}

func TestValidateAIClassificationBasicsInvalidType(t *testing.T) {
	c := NewClassifier(nil, t.TempDir(), "")
	err := c.validateAIClassificationBasics(&aiClassification{
		WikiType:   "invalid",
		Confidence: 0.9,
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid wiki type")
}

func TestValidateAIClassificationBasicsInvalidContentType(t *testing.T) {
	c := NewClassifier(nil, t.TempDir(), "")
	err := c.validateAIClassificationBasics(&aiClassification{
		WikiType:    types.TypeDeepDive,
		ContentType: "invalid",
		Confidence:  0.9,
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid content type")
}

func TestValidateAIClassificationBasicsValid(t *testing.T) {
	c := NewClassifier(nil, t.TempDir(), "")
	err := c.validateAIClassificationBasics(&aiClassification{
		WikiType:    types.TypeDeepDive,
		ContentType: types.ContentText,
		Confidence:  0.9,
	})
	assert.NoError(t, err)
}

func TestValidateAIClassificationBasicsEmptyContentType(t *testing.T) {
	c := NewClassifier(nil, t.TempDir(), "")
	err := c.validateAIClassificationBasics(&aiClassification{
		WikiType:   types.TypeDeepDive,
		Confidence: 0.9,
	})
	assert.NoError(t, err)
}

// --- rejectedClassifyResult ---

func TestRejectedClassifyResultNilResult(t *testing.T) {
	assert.Nil(t, rejectedClassifyResult(nil, "", nil))
}

func TestRejectedClassifyResultNilError(t *testing.T) {
	result := rejectedClassifyResult(&aiClassification{
		TopicPath:   "ai/tool/demo",
		WikiType:    types.TypeDeepDive,
		ContentType: types.ContentText,
		Confidence:  0.5,
	}, types.ContentText, nil)
	require.NotNil(t, result)
	assert.Equal(t, "classification rejected", result.RejectReason)
}

func TestRejectedClassifyResultEmptyContentType(t *testing.T) {
	result := rejectedClassifyResult(&aiClassification{
		TopicPath:   "ai/tool/demo",
		WikiType:    types.TypeDeepDive,
		ContentType: types.ContentVideo,
		Confidence:  0.5,
	}, "", nil)
	require.NotNil(t, result)
	assert.Equal(t, types.ContentVideo, result.ContentType)
}

// --- JSONFieldName ---

func TestJSONFieldNameDashTag(t *testing.T) {
	type S struct {
		Field string `json:"-"`
	}
	field := reflect.TypeFor[S]().Field(0)
	assert.Empty(t, types.JSONFieldName(field.Tag))
}

func TestJSONFieldNameEmptyTag(t *testing.T) {
	type S struct {
		Field string
	}
	field := reflect.TypeFor[S]().Field(0)
	assert.Empty(t, types.JSONFieldName(field.Tag))
}

func TestJSONFieldNameWithOptions(t *testing.T) {
	type S struct {
		Field string `json:"name,omitempty"`
	}
	field := reflect.TypeFor[S]().Field(0)
	assert.Equal(t, "name", types.JSONFieldName(field.Tag))
}

// --- RenderStructuredSummary with detail and actionableAdvice ---

func TestRenderStructuredSummaryWithDetail(t *testing.T) {
	s := &types.StructuredSummary{
		Overview:  "overview",
		KeyPoints: []string{"point"},
		Detail:    "detailed analysis here",
	}
	rendered := RenderStructuredSummary(s)
	assert.Contains(t, rendered, "detail")
	assert.Contains(t, rendered, "detailed analysis here")
}

func TestRenderStructuredSummaryWithActionableAdvice(t *testing.T) {
	s := &types.StructuredSummary{
		Overview:         "overview",
		KeyPoints:        []string{"point"},
		ActionableAdvice: []string{"advice 1", "advice 2"},
	}
	rendered := RenderStructuredSummary(s)
	assert.Contains(t, rendered, "actionableAdvice")
	assert.Contains(t, rendered, "- advice 1")
	assert.Contains(t, rendered, "- advice 2")
}

// --- ClassifyURL ---

func TestClassifyURLEmptyContent(t *testing.T) {
	c := NewClassifier(nil, t.TempDir(), "")
	result, err := c.ClassifyURL(context.Background(), "https://example.com", "Title", "")
	assert.Nil(t, result)
	assert.NoError(t, err)
}

func TestClassifyURLVideoContentTooShort(t *testing.T) {
	c := NewClassifier(nil, t.TempDir(), "")
	// Video content under 600 runes should be rejected
	result, err := c.ClassifyURL(context.Background(), "https://www.youtube.com/watch?v=abc", "Title", "short")
	assert.Nil(t, result)
	assert.ErrorIs(t, err, ErrVideoTooShort)
}

// A child answer is digested with the answer template, under the topic it
// inherits from its thread, and with no candidate tree to choose from.
func TestClassifyURLInTopicPinsAnswerPrompt(t *testing.T) {
	const pinned = "AI/agent/agent-security"
	var captured string
	calls := 0
	c := NewClassifier(nil, t.TempDir(), "", WithChatFn(
		func(_ context.Context, _ *ai.ClientConfig, messages []ai.Message) (string, error) {
			calls++
			captured = messages[0].Content

			return `{"topicPath":"` + pinned + `","wikiType":"research","contentType":"text",
				"summary":{"overview":"overview","keyPoints":["point"]},
				"metadata":{"contentType":"text","tags":["a","b","c"]},
				"confidence":0.9,"needsManualReview":false}`, nil
		},
	))
	c.loadGHTopics = func() ([]ghindex.TopicCandidate, error) {
		return []ghindex.TopicCandidate{{Path: pinned, Display: "agent-security"}}, nil
	}

	result, err := c.ClassifyURLInTopic(
		context.Background(),
		"https://www.zhihu.com/question/35129528/answer/123456789",
		"问题标题 - 恋猫",
		"这条回答的完整正文，足够长以通过内容检查。",
		TopicPin{TopicPath: pinned, WikiType: types.TypeDeepDive},
	)

	require.NoError(t, err)
	require.NotNil(t, result)
	assert.Equal(t, pinned, result.TopicPath)
	assert.Contains(t, captured, "已知归档位置", "the answer template pins the archive location")
	assert.Contains(t, captured, pinned)
	assert.NotContains(t, captured, "候选 topic path", "a pinned post never sees the candidate tree")
	assert.Equal(t, 1, calls, "child answers skip the verify pass")
}

// A nix-about repo is digested with the quick-judgment prompt, not the generic
// deep-summary prompt. This exercises the real ClassifyURL path, including
// prompt.Select, rather than only testing the router in isolation.
func TestClassifyURLNixRepoUsesQuickPrompt(t *testing.T) {
	var captured string
	calls := 0
	c := NewClassifier(nil, t.TempDir(), "", WithChatFn(
		func(_ context.Context, _ *ai.ClientConfig, messages []ai.Message) (string, error) {
			calls++
			captured = messages[0].Content

			return `{"topicPath":"infra/nixos/nix-tools","wikiType":"review","contentType":"text",
				"summary":{"overview":"quick verdict","keyPoints":["reason"]},
				"metadata":{"contentType":"repo","tags":["nix","nixos","flake"],"verdict":"try"},
				"confidence":0.9,"needsManualReview":false}`, nil
		},
	))
	c.loadGHTopics = func() ([]ghindex.TopicCandidate, error) {
		return []ghindex.TopicCandidate{{Path: "infra/nixos/nix-tools", Display: "nix-tools"}}, nil
	}

	result, err := c.ClassifyURL(
		context.Background(),
		"https://github.com/nix-community/nix-about",
		"nix-about repo",
		"一个 nix 工具仓库的 README 内容，足够长以通过内容检查。",
	)

	require.NoError(t, err)
	require.NotNil(t, result)
	assert.Equal(t, "infra/nixos/nix-tools", result.TopicPath)
	assert.Equal(t, types.TypeRepoEval, result.WikiType)
	assert.Equal(t, "text", result.ContentType)
	assert.Contains(t, captured, "快速判断，不需要太深入", "nix-about must use the quick-judgment prompt")
	assert.Contains(t, captured, "是否值得加", "the quick prompt centers on the adopt verdict")
	assert.NotContains(t, captured, "读者只看你的摘要就能掌握原文 90%", "generic deep-summary rules must not leak in")
	assert.Equal(t, 1, calls, "repo metadata skips the verify pass")
}

// AI chat conversations use the timeline prompt: the response carries a
// markdown timeline instead of the legacy StructuredSummary, and no verify pass.
func TestClassifyURLChatUsesTimelinePrompt(t *testing.T) {
	const chosen = "AI/LLM/claude-code"
	var captured string
	calls := 0
	c := NewClassifier(nil, t.TempDir(), "", WithChatFn(
		func(_ context.Context, _ *ai.ClientConfig, messages []ai.Message) (string, error) {
			calls++
			captured = messages[0].Content

			return `{"topicPath":"` + chosen + `","wikiType":"research","contentType":"text",
				"timeline":"## Turn\n\n### Turn #1\n\n**Me**：怎么做\n\n**AI**：\n- **核心结论**：这样做",
				"metadata":{"contentType":"text","tags":["ChatGPT","nix","对话"],"author":"ChatGPT"},
				"confidence":0.9,"needsManualReview":false}`, nil
		},
	))
	c.loadGHTopics = func() ([]ghindex.TopicCandidate, error) {
		return []ghindex.TopicCandidate{{Path: chosen, Display: "claude-code"}}, nil
	}

	result, err := c.ClassifyURL(
		context.Background(),
		"https://chatgpt.com/c/6b137a13-b95c-83e8-bab2-93d916a0253d",
		"怎么做",
		"## User\n\n怎么做\n\n## Assistant\n\n这样做",
	)

	require.NoError(t, err)
	require.NotNil(t, result)
	assert.Equal(t, chosen, result.TopicPath)
	assert.Nil(t, result.Summary, "chat mode must not use the legacy summary schema")
	assert.Contains(t, result.Timeline, "**Me**")
	assert.Contains(t, captured, "**Me**")
	assert.Contains(t, captured, "## Turn")
	assert.Contains(t, captured, "忽略思考过程")
	assert.Contains(t, captured, `"timeline":`)
	assert.NotContains(t, captured, `"summary": {`, "chat schema must not ask for the legacy summary")
	assert.Equal(t, 1, calls, "chat timeline has no summary to verify, so verify is skipped")
	assert.Contains(t, result.MetadataBlock, "author: ChatGPT")
}

func TestValidateClassifyResultForModeRequiresTimeline(t *testing.T) {
	validMeta := &types.EntryMetadata{ContentType: "text", Tags: []string{"a", "b", "c"}}
	err := validateClassifyResultForMode(&classifyOnlyResult{
		TopicPath: "AI/LLM/claude-code",
		WikiType:  types.TypeDeepDive,
		Metadata:  validMeta,
	}, prompt.ModeChat)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "timeline")

	err = validateClassifyResultForMode(&classifyOnlyResult{
		TopicPath: "AI/LLM/claude-code",
		WikiType:  types.TypeDeepDive,
		Metadata:  validMeta,
		Timeline:  "## Turn",
	}, prompt.ModeChat)
	assert.NoError(t, err)

	err = validateClassifyResultForMode(&classifyOnlyResult{
		TopicPath: "os/network",
		WikiType:  types.TypeDeepDive,
		Metadata:  validMeta,
		Timeline:  "## Turn",
	}, prompt.ModeChat)
	require.Error(t, err, "incomplete chat topic path must be re-asked")
	assert.Contains(t, err.Error(), "full tag/type/topic")

	chatMeta := &types.EntryMetadata{
		ContentType:       "text",
		Tags:              []string{"ChatGPT", "nix", "对话"},
		Duration:          "N/A",
		TranscriptQuality: "N/A",
		Verdict:           "unknown",
		Stars:             12,
	}
	err = validateClassifyResultForMode(&classifyOnlyResult{
		TopicPath: "AI/LLM/claude-code",
		WikiType:  types.TypeDeepDive,
		Metadata:  chatMeta,
		Timeline:  "## Turn",
	}, prompt.ModeChat)
	require.NoError(t, err, "chat mode must drop media/repo-only metadata before validation")
	assert.Empty(t, chatMeta.Duration)
	assert.Empty(t, chatMeta.TranscriptQuality)
	assert.Empty(t, chatMeta.Verdict)
	assert.Zero(t, chatMeta.Stars)
}

// Chat limits are rune-based and chunked: a chat within the rune budget must
// arrive whole even when its UTF-8 byte length exceeds MaxContentSize.
func TestClassifyURLShortChatPassesFullContent(t *testing.T) {
	const chosen = "AI/LLM/claude-code"
	content := strings.Repeat("中", 149) + "尾"
	var captured string
	c := NewClassifier(nil, t.TempDir(), "", WithMaxContentSize(150), WithChatFn(
		func(_ context.Context, _ *ai.ClientConfig, messages []ai.Message) (string, error) {
			captured = messages[0].Content

			return `{"topicPath":"` + chosen + `","wikiType":"research","contentType":"text",
				"timeline":"## Turn\n\n### Turn #1\n\n**Me**：问题",
				"metadata":{"contentType":"text","tags":["ChatGPT","nix","对话"]},
				"confidence":0.9,"needsManualReview":false}`, nil
		},
	))
	c.loadGHTopics = func() ([]ghindex.TopicCandidate, error) {
		return []ghindex.TopicCandidate{{Path: chosen, Display: "claude-code"}}, nil
	}

	result, err := c.ClassifyURL(
		context.Background(),
		"https://chatgpt.com/c/6b137a13-b95c-83e8-bab2-93d916a0253d",
		"长内容",
		content,
	)

	require.NoError(t, err)
	require.NotNil(t, result)
	assert.Contains(t, captured, content, "short chat must not be byte-truncated")
	assert.NotContains(t, captured, "对话片段")
}

// Long chats are split by Turn into chunk calls; each chunk produces Turn
// blocks, and only the compact digests feed the final summary call.
func TestClassifyURLLongChatUsesChunkedMapReduce(t *testing.T) {
	const chosen = "AI/LLM/claude-code"
	turn1 := "### Turn #1\n\n**User**:\n\n问题一\n\n**Assistant**:\n\n" + strings.Repeat("答", 70)
	turn2 := "### Turn #2\n\n**User**:\n\n问题二\n\n**Assistant**:\n\n" + strings.Repeat("答", 70)
	content := turn1 + "\n\n" + turn2

	var prompts []string
	c := NewClassifier(nil, t.TempDir(), "", WithMaxContentSize(200), WithChatFn(
		func(_ context.Context, _ *ai.ClientConfig, messages []ai.Message) (string, error) {
			p := messages[0].Content
			prompts = append(prompts, p)
			if strings.Contains(p, "对话片段") {
				body := `{"turns":[{"number":1,"me":"问题","ai":["**核心结论**：回答"],"conclusion":["待确认"],"status":"已解决"}],"digest":"- 本片段要点"}`
				if strings.Contains(p, "问题二") {
					body = strings.Replace(body, `"number":1`, `"number":2`, 1)
				}

				return body, nil
			}

			return `{"topicPath":"` + chosen + `","wikiType":"research","contentType":"text",
				"timeline":"## 总结\n\n### 贯穿主题\n- 主题",
				"metadata":{"contentType":"text","tags":["ChatGPT","nix","对话"],"author":"ChatGPT"},
				"confidence":0.9,"needsManualReview":false}`, nil
		},
	))
	c.loadGHTopics = func() ([]ghindex.TopicCandidate, error) {
		return []ghindex.TopicCandidate{{Path: chosen, Display: "claude-code"}}, nil
	}

	result, err := c.ClassifyURL(
		context.Background(),
		"https://chatgpt.com/c/6b137a13-b95c-83e8-bab2-93d916a0253d",
		"长对话",
		content,
	)

	require.NoError(t, err)
	require.NotNil(t, result)
	assert.Equal(t, chosen, result.TopicPath)
	assert.Contains(t, result.Timeline, "## Turn")
	assert.Contains(t, result.Timeline, "### Turn #1")
	assert.Contains(t, result.Timeline, "### Turn #2")
	assert.Equal(t, 2, strings.Count(result.Timeline, "### Turn #"), "merged timeline must have one heading per turn")
	assert.Contains(t, result.Timeline, "- **核心结论**：回答")
	assert.Contains(t, result.Timeline, "- **状态**：已解决")
	assert.Contains(t, result.Timeline, "## 总结")
	assert.Contains(t, result.MetadataBlock, "author: ChatGPT")
	require.Len(t, prompts, 3, "2 turn chunks + 1 summary call")
	assert.Contains(t, prompts[0], "问题一")
	assert.NotContains(t, prompts[0], "问题二")
	assert.Contains(t, prompts[1], "问题二")
	assert.NotContains(t, prompts[1], "问题一")
	assert.Contains(t, prompts[2], "### 片段 1")
	assert.Contains(t, prompts[2], "### 片段 2")
	assert.Contains(t, prompts[2], "- 本片段要点")
}

func TestChunkAIChatUnitsSplitsOversizedTurnWithoutDroppingText(t *testing.T) {
	unit := aiChatTurnUnit{number: 1, content: "### Turn #1\n\n" + strings.Repeat("长", 250)}
	chunks := chunkAIChatUnits([]aiChatTurnUnit{unit}, 100)

	require.Greater(t, len(chunks), 1)
	for _, chunk := range chunks {
		assert.LessOrEqual(t, utf8.RuneCountInString(chunk), 100)
		assert.True(t, strings.HasPrefix(chunk, "### Turn #1\n\n"), "fragment keeps its turn heading")
	}
	assert.Equal(t, 250, strings.Count(strings.Join(chunks, ""), "长"))
}

func TestMergeChatTimelineFoldsSameTurnFragments(t *testing.T) {
	results := []aiChatChunkResult{
		{
			Turns: []aiChatChunkTurn{{
				Number:     1,
				Me:         "问题",
				AI:         []string{"**核心结论**：片段一"},
				Conclusion: []string{"结论一"},
				Status:     "已解决",
			}},
			Digest: "- 片段一要点",
		},
		{
			Turns: []aiChatChunkTurn{{
				Number: 1,
				AI:     []string{"**依据与数据**：片段二"},
			}},
			Digest: "- 片段二要点",
		},
	}

	out := mergeChatTimeline(results, "## 总结\n\n- 主题")

	assert.Equal(t, 1, strings.Count(out, "### Turn #1"), "same turn fragments share one heading")
	assert.Contains(t, out, "**Me**：\n\n问题")
	assert.Contains(t, out, "- **核心结论**：片段一")
	assert.Contains(t, out, "- **依据与数据**：片段二")
	assert.Contains(t, out, "- **状态**：已解决")
	assert.Contains(t, out, "## 总结")
}

// An answer permalink added on its own has no thread to inherit from, so the
// answer template must fall back to choosing a topic from the candidate tree.
func TestClassifyURLAnswerWithoutPinChoosesOwnTopic(t *testing.T) {
	const chosen = "AI/LLM/claude-code"
	var captured string
	c := NewClassifier(nil, t.TempDir(), "", WithChatFn(
		func(_ context.Context, _ *ai.ClientConfig, messages []ai.Message) (string, error) {
			// The verify pass calls the same fake; keep only the classify prompt.
			if captured == "" {
				captured = messages[0].Content
			}

			return `{"topicPath":"` + chosen + `","wikiType":"research","contentType":"text",
				"summary":{"overview":"overview","keyPoints":["point"]},
				"metadata":{"contentType":"text","tags":["a","b","c"]},
				"confidence":0.9,"needsManualReview":false}`, nil
		},
	))
	c.loadGHTopics = func() ([]ghindex.TopicCandidate, error) {
		return []ghindex.TopicCandidate{{Path: chosen, Display: "claude-code"}}, nil
	}

	result, err := c.ClassifyURL(
		context.Background(),
		"https://www.zhihu.com/question/35129528/answer/123456789",
		"问题标题 - 恋猫",
		"这条回答的完整正文，足够长以通过内容检查。",
	)

	require.NoError(t, err)
	require.NotNil(t, result)
	assert.Equal(t, chosen, result.TopicPath)
	assert.Contains(t, captured, "候选 topic path", "an unpinned answer picks its own topic")
	assert.Contains(t, captured, chosen)
	assert.NotContains(t, captured, "已知归档位置", "no pin block when there is nothing to inherit")
	assert.NotContains(t, captured, `"topicPath": ""`, "the schema must not ask for an empty topic")
}

// The pin is enforced in code, not trusted to the model echoing it back: an
// answer that paraphrases the path, or invents one, still lands where its
// thread was filed.
func TestClassifyURLInTopicOverridesModelTopic(t *testing.T) {
	const pinned = "AI/agent/agent-security"
	c := NewClassifier(nil, t.TempDir(), "", WithChatFn(
		func(_ context.Context, _ *ai.ClientConfig, _ []ai.Message) (string, error) {
			return `{"topicPath":"一些/被/改写的路径","wikiType":"inbox","contentType":"text",
				"summary":{"overview":"overview","keyPoints":["point"]},
				"metadata":{"contentType":"text","tags":["a","b","c"]},
				"confidence":0.9,"needsManualReview":false}`, nil
		},
	))

	result, err := c.ClassifyURLInTopic(
		context.Background(),
		"https://www.zhihu.com/question/35129528/answer/123456789",
		"问题标题 - 恋猫",
		"这条回答的完整正文，足够长以通过内容检查。",
		TopicPin{TopicPath: pinned, WikiType: types.TypeDeepDive},
	)

	require.NoError(t, err)
	require.NotNil(t, result)
	assert.Equal(t, pinned, result.TopicPath)
	assert.Equal(t, types.TypeDeepDive, result.WikiType)
}

// A pinned post needs no catalog: an outage must not turn every child of a
// thread into a classify failure.
func TestClassifyURLInTopicSkipsCatalogWhenPinned(t *testing.T) {
	const pinned = "AI/agent/agent-security"
	catalogLoads := 0
	c := NewClassifier(nil, t.TempDir(), "", WithChatFn(
		func(_ context.Context, _ *ai.ClientConfig, _ []ai.Message) (string, error) {
			return `{"topicPath":"` + pinned + `","wikiType":"research","contentType":"text",
				"summary":{"overview":"overview","keyPoints":["point"]},
				"metadata":{"contentType":"text","tags":["a","b","c"]},
				"confidence":0.9,"needsManualReview":false}`, nil
		},
	))
	c.loadGHTopics = func() ([]ghindex.TopicCandidate, error) {
		catalogLoads++

		return nil, errors.New("catalog down")
	}

	result, err := c.ClassifyURLInTopic(
		context.Background(),
		"https://www.zhihu.com/question/35129528/answer/123456789",
		"问题标题 - 恋猫",
		"这条回答的完整正文，足够长以通过内容检查。",
		TopicPin{TopicPath: pinned, WikiType: types.TypeDeepDive},
	)

	require.NoError(t, err)
	require.NotNil(t, result, "a pinned post must classify even with no catalog")
	assert.Equal(t, pinned, result.TopicPath)
	assert.Zero(t, catalogLoads)
}

func TestTopicPinIsSet(t *testing.T) {
	assert.False(t, TopicPin{}.IsSet())
	assert.False(t, TopicPin{TopicPath: "a/b/c"}.IsSet(), "a pin needs a wikiType too")
	assert.False(t, TopicPin{WikiType: types.TypeDeepDive}.IsSet())
	assert.True(t, TopicPin{TopicPath: "a/b/c", WikiType: types.TypeDeepDive}.IsSet())
}

func TestClassifyURLNoCandidates(t *testing.T) {
	c := NewClassifier(nil, t.TempDir(), "")
	c.loadGHTopics = func() ([]ghindex.TopicCandidate, error) {
		return nil, errors.New("no remote")
	}
	result, err := c.ClassifyURL(context.Background(), "https://example.com", "Title", "some content that is long enough")
	assert.Nil(t, result)
	assert.ErrorIs(t, err, ErrCatalogUnavailable)
}

// A candidate-valid topicPath is authoritative even when the model also labels
// the item "inbox". The contradiction must not demote a legal path to uncat.
func TestClassifyURLNormalizesInboxTypeForResolvedTopic(t *testing.T) {
	const chosen = "zzz/efficacy/relationship"

	tests := []struct {
		name     string
		metadata string
		want     types.ClassifyType
	}{
		{
			name:     "inbox becomes research",
			metadata: `{"contentType":"text","tags":["a","b","c"]}`,
			want:     types.TypeDeepDive,
		},
		{
			name:     "repo metadata keeps review",
			metadata: `{"contentType":"repo","tags":["a","b","c"]}`,
			want:     types.TypeRepoEval,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := NewClassifier(nil, t.TempDir(), "", WithChatFn(
				func(_ context.Context, _ *ai.ClientConfig, _ []ai.Message) (string, error) {
					return `{"topicPath":"` + chosen + `","wikiType":"inbox","contentType":"text",
						"summary":{"overview":"overview","keyPoints":["point"]},
						"metadata":` + tt.metadata + `,
						"confidence":0.78,"needsManualReview":false}`, nil
				},
			))
			c.loadGHTopics = func() ([]ghindex.TopicCandidate, error) {
				return []ghindex.TopicCandidate{{Path: chosen, Display: "relationship"}}, nil
			}

			result, err := c.ClassifyURL(
				context.Background(),
				"https://www.bilibili.com/video/BV1yKGZ6qE4X",
				"title",
				strings.Repeat("足够长的正文内容。", 100),
			)

			require.NoError(t, err)
			require.NotNil(t, result)
			assert.Equal(t, chosen, result.TopicPath)
			assert.Equal(t, tt.want, result.WikiType)
			assert.False(t, result.NeedsManualReview)
		})
	}
}

// --- validateClassifyResult with valid result ---

func TestValidateClassifyResultValidSummary(t *testing.T) {
	err := validateClassifyResult(&classifyOnlyResult{
		TopicPath: "ai/tool",
		WikiType:  types.TypeDeepDive,
		Summary: &types.StructuredSummary{
			Overview:  "overview",
			KeyPoints: []string{"point"},
		},
	})
	assert.NoError(t, err)
}

func TestValidateClassifyResultInvalidSummary(t *testing.T) {
	err := validateClassifyResult(&classifyOnlyResult{
		TopicPath: "ai/tool",
		WikiType:  types.TypeDeepDive,
		Summary: &types.StructuredSummary{
			Overview:  "",
			KeyPoints: []string{},
		},
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "summary")
}

func TestValidateClassifyResultWithMetadata(t *testing.T) {
	err := validateClassifyResult(&classifyOnlyResult{
		TopicPath: "ai/tool",
		WikiType:  types.TypeDeepDive,
		Metadata: &types.EntryMetadata{
			ContentType: "text",
			Tags:        []string{"go", "cli", "tool"},
		},
	})
	assert.NoError(t, err)
}

func TestValidateClassifyResultInvalidMetadata(t *testing.T) {
	err := validateClassifyResult(&classifyOnlyResult{
		TopicPath: "ai/tool",
		WikiType:  types.TypeDeepDive,
		Metadata: &types.EntryMetadata{
			ContentType: "invalid",
		},
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "metadata")
}

// --- NewClassifier with zero defaults ---

func TestNewClassifierZeroMinConfidence(t *testing.T) {
	// MinConfidence <= 0 gets set to 0.45
	c := NewClassifier(nil, t.TempDir(), "")
	assert.Greater(t, c.MinConfidence, 0.0)
}

// --- ensureWithinWikiRoot ---

func TestEnsureWithinWikiRoot(t *testing.T) {
	root := t.TempDir()
	err := ensureWithinWikiRoot(root, "topic/path")
	assert.NoError(t, err)
}

func TestEnsureWithinWikiRootTraversal(t *testing.T) {
	root := t.TempDir()
	err := ensureWithinWikiRoot(root, "../escape")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "path traversal")
}

// --- renderPrompt edge cases ---

func TestRenderPromptAllFields(t *testing.T) {
	prompt, err := prompt.Render("classify-json.txt", &promptData{
		Title:         "test",
		URL:           "https://example.com",
		Content:       "content",
		CandidateTree: "candidates",
		ContentType:   "text",
	})
	require.NoError(t, err)
	assert.Contains(t, prompt, "test")
	assert.Contains(t, prompt, "https://example.com")
}

// --- ghTopicCatalog edge cases ---

func TestGhTopicCatalogCachedResult(t *testing.T) {
	c := NewClassifier(nil, t.TempDir(), "")
	c.loadGHTopics = func() ([]ghindex.TopicCandidate, error) {
		return []ghindex.TopicCandidate{{Path: "cached/topic"}}, nil
	}

	// First call loads
	result1, err := c.ghTopicCatalog()
	require.NoError(t, err)
	assert.Len(t, result1, 1)

	// Second call uses cache
	result2, err := c.ghTopicCatalog()
	require.NoError(t, err)
	assert.Len(t, result2, 1)
}

func TestGhTopicCatalogErrorThenRecovery(t *testing.T) {
	c := NewClassifier(nil, t.TempDir(), "")
	callCount := 0
	c.loadGHTopics = func() ([]ghindex.TopicCandidate, error) {
		callCount++
		if callCount == 1 {
			return nil, errors.New("network error")
		}

		return []ghindex.TopicCandidate{{Path: "recovered/topic"}}, nil
	}

	// First call fails
	_, err := c.ghTopicCatalog()
	require.Error(t, err)

	// Second call recovers
	result, err := c.ghTopicCatalog()
	require.NoError(t, err)
	assert.Len(t, result, 1)
}

// --- DetectContentType edge cases ---

func TestDetectContentTypeEmptyURL(t *testing.T) {
	assert.Equal(t, types.ContentText, fetch.DetectContentType(""))
}

func TestRenderStructuredSummaryOnlyOverview(t *testing.T) {
	s := &types.StructuredSummary{
		Overview: "just overview",
	}
	rendered := RenderStructuredSummary(s)
	assert.Contains(t, rendered, "overview")
	assert.Contains(t, rendered, "just overview")
}

func TestRenderStructuredSummaryOnlyKeyPoints(t *testing.T) {
	s := &types.StructuredSummary{
		KeyPoints: []string{"point 1"},
	}
	rendered := RenderStructuredSummary(s)
	assert.Contains(t, rendered, "keyPoints")
	assert.Contains(t, rendered, "- point 1")
}

// --- buildClassifyResult ---

func TestBuildClassifyResultManualReviewWithGoodContent(t *testing.T) {
	c := NewClassifier(nil, t.TempDir(), "")
	result := c.buildClassifyResult(&aiClassification{
		NeedsManualReview: true,
		WikiType:          types.TypeDeepDive,
		Confidence:        0.9,
		Summary:           &types.StructuredSummary{Overview: "good content", KeyPoints: []string{"point"}},
	}, types.ContentText, nil, "https://example.com")
	require.NotNil(t, result)
	assert.True(t, result.NeedsManualReview)
	assert.Empty(t, result.TopicPath)
	assert.Equal(t, types.RouteReasonNoTopicMatch, result.RouteReason)
}

func TestBuildClassifyResultRejectReason(t *testing.T) {
	c := NewClassifier(nil, t.TempDir(), "")
	result := c.buildClassifyResult(&aiClassification{
		RejectReason: "content not suitable",
		WikiType:     types.TypeDeepDive,
		ContentType:  types.ContentText,
		Confidence:   0.9,
		Summary:      &types.StructuredSummary{Overview: "overview"},
	}, types.ContentText, nil, "https://example.com")
	require.NotNil(t, result)
	assert.Contains(t, result.RejectReason, "content not suitable")
}

func TestBuildClassifyResultValidationFails(t *testing.T) {
	c := NewClassifier(nil, t.TempDir(), "")
	result := c.buildClassifyResult(&aiClassification{
		WikiType:   "invalid",
		Confidence: 0.9,
		Summary:    &types.StructuredSummary{Overview: "overview", KeyPoints: []string{"point"}},
	}, types.ContentText, nil, "https://example.com")
	require.NotNil(t, result)
	assert.Contains(t, result.RejectReason, "invalid wiki type")
}

func TestBuildClassifyResultTopicValidationFails(t *testing.T) {
	c := NewClassifier(nil, t.TempDir(), "")
	result := c.buildClassifyResult(&aiClassification{
		TopicPath:   "../escape",
		WikiType:    types.TypeDeepDive,
		ContentType: types.ContentText,
		Confidence:  0.9,
		Summary:     &types.StructuredSummary{Overview: "overview", KeyPoints: []string{"point"}},
	}, types.ContentText, []ghindex.TopicCandidate{{Path: "ai/tool/demo"}}, "https://example.com")
	require.NotNil(t, result)
	assert.Empty(t, result.TopicPath)
	assert.True(t, result.NeedsManualReview)
	assert.Equal(t, types.RouteReasonInvalidTopicPath, result.RouteReason)
	assert.Equal(t, "../escape", result.SuggestedTopic)
}

func TestBuildClassifyResultEmptySummary(t *testing.T) {
	c := NewClassifier(nil, t.TempDir(), "")
	result := c.buildClassifyResult(&aiClassification{
		TopicPath:   "ai/tool/demo",
		WikiType:    types.TypeDeepDive,
		ContentType: types.ContentText,
		Confidence:  0.9,
		Summary:     nil,
	}, types.ContentText, []ghindex.TopicCandidate{{Path: "ai/tool/demo"}}, "https://example.com")
	assert.Nil(t, result)
}

func TestBuildClassifyResultWhitespaceOverview(t *testing.T) {
	c := NewClassifier(nil, t.TempDir(), "")
	result := c.buildClassifyResult(&aiClassification{
		TopicPath:   "ai/tool/demo",
		WikiType:    types.TypeDeepDive,
		ContentType: types.ContentText,
		Confidence:  0.9,
		Summary:     &types.StructuredSummary{Overview: "   "},
	}, types.ContentText, []ghindex.TopicCandidate{{Path: "ai/tool/demo"}}, "https://example.com")
	assert.Nil(t, result)
}

func TestBuildClassifyResultValidFullResult(t *testing.T) {
	c := NewClassifier(nil, t.TempDir(), "")
	result := c.buildClassifyResult(&aiClassification{
		TopicPath:   "ai/tool/demo",
		WikiType:    types.TypeDeepDive,
		ContentType: types.ContentText,
		Confidence:  0.9,
		Summary: &types.StructuredSummary{
			Overview:    "overview",
			KeyPoints:   []string{"point"},
			WorthNoting: "note",
		},
		Metadata: &types.EntryMetadata{
			ContentType: "text",
			Tags:        []string{"go", "cli", "tool"},
		},
	}, types.ContentText, []ghindex.TopicCandidate{{Path: "ai/tool/demo"}}, "https://example.com")
	require.NotNil(t, result)
	assert.Equal(t, "ai/tool/demo", result.TopicPath)
	assert.Equal(t, types.ContentText, result.ContentType)
	assert.Equal(t, 0.9, result.Confidence)
	assert.NotEmpty(t, result.MetadataBlock)
}

func TestBuildClassifyResultWithNeedsManualReview(t *testing.T) {
	c := NewClassifier(nil, t.TempDir(), "")
	// NMR + valid path + high conf → promote to topic write
	result := c.buildClassifyResult(&aiClassification{
		TopicPath:         "ai/tool/demo",
		WikiType:          types.TypeDeepDive,
		ContentType:       types.ContentText,
		Confidence:        0.9,
		NeedsManualReview: true,
		Summary: &types.StructuredSummary{
			Overview:  "overview",
			KeyPoints: []string{"point"},
		},
	}, types.ContentText, []ghindex.TopicCandidate{{Path: "ai/tool/demo"}}, "https://example.com")
	require.NotNil(t, result)
	assert.False(t, result.NeedsManualReview)
	assert.Equal(t, "ai/tool/demo", result.TopicPath)
}

func TestBuildClassifyResultNMRNoneGoesUncat(t *testing.T) {
	c := NewClassifier(nil, t.TempDir(), "")
	result := c.buildClassifyResult(&aiClassification{
		TopicPath:         "none",
		WikiType:          types.TypeInbox,
		ContentType:       types.ContentText,
		Confidence:        0.9,
		NeedsManualReview: true,
		Summary: &types.StructuredSummary{
			Overview:  "overview",
			KeyPoints: []string{"point"},
		},
	}, types.ContentText, []ghindex.TopicCandidate{{Path: "ai/tool/demo"}}, "https://example.com")
	require.NotNil(t, result)
	assert.True(t, result.NeedsManualReview)
	assert.Empty(t, result.TopicPath)
	assert.Equal(t, types.RouteReasonNoTopicMatch, result.RouteReason)
}

func TestBuildClassifyResultNMRLowConfKeepsUncat(t *testing.T) {
	c := NewClassifier(nil, t.TempDir(), "")
	result := c.buildClassifyResult(&aiClassification{
		TopicPath:         "ai/tool/demo",
		WikiType:          types.TypeDeepDive,
		ContentType:       types.ContentText,
		Confidence:        0.1,
		NeedsManualReview: true,
		Summary: &types.StructuredSummary{
			Overview:  "overview",
			KeyPoints: []string{"point"},
		},
	}, types.ContentText, []ghindex.TopicCandidate{{Path: "ai/tool/demo"}}, "https://example.com")
	require.NotNil(t, result)
	assert.True(t, result.NeedsManualReview)
	assert.Empty(t, result.TopicPath)
	assert.Equal(t, types.RouteReasonNeedsManualReview, result.RouteReason)
	assert.Equal(t, "ai/tool/demo", result.SuggestedTopic)
}

// --- NewClassifier with negative MinConfidence ---

func TestNewClassifierNegativeMinConfidence(t *testing.T) {
	c := NewClassifier(nil, t.TempDir(), "")
	// MinConfidence is set to 0.30 in constructor, then 0.45 if <= 0
	assert.Greater(t, c.MinConfidence, 0.0)
}

func TestNormalizeTopicLeafKey(t *testing.T) {
	assert.Equal(t, "golang代码常用写法", normalizeTopicLeafKey("***golang代码常用写法***（comma-ok, options模式）"))
	assert.Equal(t, "quic", normalizeTopicLeafKey("QUIC"))
}

func TestFuzzyMatchTopicPathQUICWrongParent(t *testing.T) {
	cands := []ghindex.TopicCandidate{
		{Path: "kernel/HTTP/QUIC", Display: "QUIC"},
		{Path: "kernel/NP/UDP", Display: "UDP"},
	}
	got, ok := fuzzyMatchTopicPath("kernel/NP/QUIC", cands)
	require.True(t, ok)
	assert.Equal(t, "kernel/HTTP/QUIC", got)
}

func TestFuzzyMatchTopicPathGolangDecoratedLeaf(t *testing.T) {
	cands := []ghindex.TopicCandidate{
		{Path: "langs/golang/***golang代码常用写法***（comma-ok, options模式, builder模式, private-struct(avoid call), Callback as param）", Display: "***golang代码常用写法***（comma-ok, options模式, builder模式, private-struct(avoid call), Callback as param）"},
		{Path: "langs/golang/slice", Display: "slice"},
	}
	got, ok := fuzzyMatchTopicPath("langs/golang/golang代码常用写法", cands)
	require.True(t, ok)
	assert.Contains(t, got, "golang代码常用写法")
}

func TestResolveWritableTopicPathUsesFuzzy(t *testing.T) {
	c := NewClassifier(nil, t.TempDir(), "")
	cands := []ghindex.TopicCandidate{{Path: "kernel/HTTP/QUIC", Display: "QUIC"}}
	got, ok := c.resolveWritableTopicPath("kernel/NP/QUIC", cands)
	require.True(t, ok)
	assert.Equal(t, "kernel/HTTP/QUIC", got)
}

// --- verify pass (LUC-302) ---

func TestRenderStructuredSummaryWithVerify(t *testing.T) {
	s := &types.StructuredSummary{
		Overview:  "overview",
		KeyPoints: []string{"point"},
		Verify:    "- **assertions**\n  - [Fact] default is 15s | risk=med | self-consistent",
	}
	rendered := RenderStructuredSummary(s)
	assert.Contains(t, rendered, "#### verify")
	assert.Contains(t, rendered, "assertions")
	assert.NotContains(t, rendered, "criticalThinking")
}

func TestShouldSkipVerifyRepoMetadata(t *testing.T) {
	assert.True(t, shouldSkipVerify(&aiClassification{
		WikiType: types.TypeDeepDive,
		Metadata: &types.EntryMetadata{ContentType: types.DisplayTypeRepo},
	}, false))
}

func TestShouldSkipVerifyReviewWikiType(t *testing.T) {
	assert.True(t, shouldSkipVerify(&aiClassification{
		WikiType: types.TypeRepoEval,
		Metadata: &types.EntryMetadata{ContentType: types.DisplayTypeText},
	}, false))
}

func TestShouldSkipVerifyTextResearch(t *testing.T) {
	assert.False(t, shouldSkipVerify(&aiClassification{
		WikiType: types.TypeDeepDive,
		Metadata: &types.EntryMetadata{ContentType: types.DisplayTypeText},
	}, false))
}

// A pinned child post never runs verify: its thread's synthesis entry already
// does, and that is where cross-answer contradictions surface. The predicate is
// child-ness, not the URL's shape — a standalone answer permalink has no
// synthesis to defer to, so it still verifies.
func TestShouldSkipVerifyPinnedChild(t *testing.T) {
	assert.True(t, shouldSkipVerify(&aiClassification{
		WikiType: types.TypeDeepDive,
		Metadata: &types.EntryMetadata{ContentType: types.DisplayTypeText},
	}, true))
}

func TestParseVerifyOutputPlainMarkdown(t *testing.T) {
	in := "- **assertions**\n  - [Fact] x | risk=low | ok"
	assert.Equal(t, in, parseVerifyOutput(in))
}

func TestParseVerifyOutputJSONWrapper(t *testing.T) {
	in := `{"verify":"- **assertions**\n  - [Claim] y | risk=high | check"}`
	got := parseVerifyOutput(in)
	assert.Contains(t, got, "assertions")
	assert.Contains(t, got, "Claim")
}

func TestParseVerifyOutputFencedMarkdown(t *testing.T) {
	in := "```markdown\n- **gaps**\n  - none\n```"
	got := parseVerifyOutput(in)
	assert.Contains(t, got, "gaps")
	assert.NotContains(t, got, "```")
}

func TestMaybeVerifyFillsSummary(t *testing.T) {
	calls := 0
	c := NewClassifier(nil, t.TempDir(), "", WithChatFn(func(ctx context.Context, cfg *ai.ClientConfig, messages []ai.Message) (string, error) {
		calls++
		return "- **assertions**\n  - [Fact] port is 8443 | risk=med | from body\n- **issues**\n  - none\n- **gaps**\n  - none", nil
	}))
	classified := &aiClassification{
		WikiType: types.TypeDeepDive,
		Metadata: &types.EntryMetadata{ContentType: types.DisplayTypeText},
		Summary: &types.StructuredSummary{
			Overview:  "overview about ports",
			KeyPoints: []string{"uses 8443"},
		},
	}
	c.maybeVerify(context.Background(), classified, types.UnitArticle, false,
		"https://example.com/a", "Title", types.ContentText, "default port is 8443", 2000)
	require.NotNil(t, classified.Summary)
	assert.Contains(t, classified.Summary.Verify, "assertions")
	assert.Equal(t, 1, calls)
}

func TestMaybeVerifySkipsRepo(t *testing.T) {
	calls := 0
	c := NewClassifier(nil, t.TempDir(), "", WithChatFn(func(ctx context.Context, cfg *ai.ClientConfig, messages []ai.Message) (string, error) {
		calls++
		return "should not run", nil
	}))
	classified := &aiClassification{
		WikiType: types.TypeRepoEval,
		Metadata: &types.EntryMetadata{ContentType: types.DisplayTypeRepo},
		Summary: &types.StructuredSummary{
			Overview:  "repo review",
			KeyPoints: []string{"stars"},
		},
	}
	c.maybeVerify(context.Background(), classified, types.UnitArticle, false,
		"https://github.com/o/r", "repo", types.ContentText, "readme", 2000)
	assert.Empty(t, classified.Summary.Verify)
	assert.Equal(t, 0, calls)
}

// A child answer must never burn a verify call: the thread synthesis covers it.
func TestMaybeVerifySkipsPinnedChild(t *testing.T) {
	calls := 0
	c := NewClassifier(nil, t.TempDir(), "", WithChatFn(func(ctx context.Context, cfg *ai.ClientConfig, messages []ai.Message) (string, error) {
		calls++
		return "should not run", nil
	}))
	classified := &aiClassification{
		WikiType: types.TypeDeepDive,
		Metadata: &types.EntryMetadata{ContentType: types.DisplayTypeText},
		Summary: &types.StructuredSummary{
			Overview:  "answer",
			KeyPoints: []string{"point"},
		},
	}
	c.maybeVerify(context.Background(), classified, types.UnitArticle, true,
		"https://www.zhihu.com/question/1/answer/2", "q - a", types.ContentText, "body", 2000)
	assert.Empty(t, classified.Summary.Verify)
	assert.Equal(t, 0, calls)
}

func TestMaybeVerifyFailureDoesNotBreak(t *testing.T) {
	c := NewClassifier(nil, t.TempDir(), "", WithChatFn(func(ctx context.Context, cfg *ai.ClientConfig, messages []ai.Message) (string, error) {
		return "", errors.New("boom")
	}))
	classified := &aiClassification{
		WikiType: types.TypeDeepDive,
		Metadata: &types.EntryMetadata{ContentType: types.DisplayTypeText},
		Summary: &types.StructuredSummary{
			Overview:  "overview",
			KeyPoints: []string{"point"},
		},
	}
	c.maybeVerify(context.Background(), classified, types.UnitArticle, false,
		"https://example.com/b", "Title", types.ContentText, "body", 2000)
	assert.Empty(t, classified.Summary.Verify)
	assert.Equal(t, "overview", classified.Summary.Overview)
}

func TestPromptRenderVerifySimple(t *testing.T) {
	out, err := prompt.Render("verify-simple.txt", &verifyPromptData{
		URL:         "https://example.com",
		Title:       "t",
		ContentType: "text",
		Overview:    "ov",
		KeyPoints:   []string{"k1"},
		Content:     "body",
	})
	require.NoError(t, err)
	assert.Contains(t, out, "https://example.com")
	assert.Contains(t, out, "assertions")
	assert.Contains(t, out, "body")
}

// An answer is its own entry now, so the summary carries no per-answer list —
// every rendered heading is a StructuredSummary json tag (see
// types.SummarySectionHeadings, which the audit allowlist derives from).
func TestRenderStructuredSummaryHeadingsAreStructFields(t *testing.T) {
	rendered := RenderStructuredSummary(&types.StructuredSummary{
		Overview:  "overview",
		KeyPoints: []string{"point"},
	})
	assert.NotContains(t, rendered, "answers")

	allowed := map[string]bool{}
	for _, h := range types.SummarySectionHeadings() {
		allowed[h] = true
	}
	var headings int
	for _, line := range strings.Split(rendered, "\n") {
		heading, ok := strings.CutPrefix(line, "#### ")
		if !ok {
			continue
		}
		headings++
		assert.True(t, allowed[heading], "rendered heading %q is not a StructuredSummary field", heading)
	}
	require.Positive(t, headings, "expected the renderer to emit headings")
}
