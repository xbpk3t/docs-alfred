package wikiingest

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	wikiclassify "github.com/xbpk3t/docs-alfred/internal/docs/wiki/classify"
	wikitypes "github.com/xbpk3t/docs-alfred/internal/docs/wiki/types"
	wikiwrite "github.com/xbpk3t/docs-alfred/internal/docs/wiki/write"
	"github.com/xbpk3t/docs-alfred/pkg/checkutil"
	"github.com/xbpk3t/docs-alfred/pkg/configutil"
	"github.com/xbpk3t/docs-alfred/pkg/urlutil"
)

// --- shouldWriteClassifyFailure ---

func TestShouldWriteClassifyFailureNil(t *testing.T) {
	assert.True(t, shouldWriteClassifyFailure(nil))
}

func TestShouldWriteClassifyFailureRejectReason(t *testing.T) {
	result := &wikitypes.ClassifyResult{RejectReason: "low confidence"}
	assert.True(t, shouldWriteClassifyFailure(result))
}

func TestShouldWriteClassifyFailureNeedsManualReview(t *testing.T) {
	result := &wikitypes.ClassifyResult{NeedsManualReview: true}
	assert.True(t, shouldWriteClassifyFailure(result))
}

func TestShouldWriteClassifyFailureInboxType(t *testing.T) {
	result := &wikitypes.ClassifyResult{WikiType: wikitypes.TypeInbox}
	assert.True(t, shouldWriteClassifyFailure(result))
}

func TestShouldWriteClassifyFailureNoneTopicPath(t *testing.T) {
	result := &wikitypes.ClassifyResult{TopicPath: unclassifiedTopicPath}
	assert.True(t, shouldWriteClassifyFailure(result))
}

func TestShouldWriteClassifyFailureInboxTopicPath(t *testing.T) {
	result := &wikitypes.ClassifyResult{TopicPath: inboxTopicPath}
	assert.True(t, shouldWriteClassifyFailure(result))
}

func TestShouldWriteClassifyFailureValidResult(t *testing.T) {
	result := &wikitypes.ClassifyResult{
		TopicPath: "topic/path",
		WikiType:  wikitypes.TypeDeepDive,
	}
	assert.False(t, shouldWriteClassifyFailure(result))
}

func TestShouldWriteClassifyFailureManualReviewWithGoodSummary(t *testing.T) {
	result := &wikitypes.ClassifyResult{
		NeedsManualReview: true,
		Summary:           &wikitypes.StructuredSummary{Overview: "good content"},
	}
	assert.False(t, shouldWriteClassifyFailure(result))
}

func TestShouldWriteClassifyFailureTimelineOnly(t *testing.T) {
	result := &wikitypes.ClassifyResult{
		NeedsManualReview: true,
		Timeline:          "## Turn\n\n**Me**：问题",
	}
	assert.False(t, shouldWriteClassifyFailure(result))
}

// --- classifyFailureInfo ---

func TestClassifyFailureInfoNil(t *testing.T) {
	info := classifyFailureInfo(nil)
	assert.Contains(t, info, "classification failed (returned nil)")
}

func TestClassifyFailureInfoWithRejectReason(t *testing.T) {
	result := &wikitypes.ClassifyResult{
		RejectReason: "low confidence",
		TopicPath:    "topic/path",
		WikiType:     wikitypes.TypeDeepDive,
		Confidence:   0.3,
	}
	info := classifyFailureInfo(result)
	assert.Contains(t, info, "low confidence")
	assert.Contains(t, info, "Topic: topic/path")
	assert.Contains(t, info, "WikiType: research")
	assert.Contains(t, info, "Confidence: 0.30")
}

func TestClassifyFailureInfoNoRejectReason(t *testing.T) {
	result := &wikitypes.ClassifyResult{
		NeedsManualReview: true,
		Summary:           &wikitypes.StructuredSummary{Overview: "overview", KeyPoints: []string{"p"}},
	}
	info := classifyFailureInfo(result)
	assert.Contains(t, info, "AI marked the item as inbox/manual review")
	assert.Contains(t, info, "NeedsManualReview: true")
}

// --- failureKindForFetchResult ---

func TestFailureKindForFetchResultNil(t *testing.T) {
	assert.Equal(t, wikitypes.FailureFetch, failureKindForFetchResult(nil))
}

func TestFailureKindForFetchResultWithKind(t *testing.T) {
	result := &wikitypes.ContentFetchResult{FailureKind: wikitypes.FailureExtract}
	assert.Equal(t, wikitypes.FailureExtract, failureKindForFetchResult(result))
}

func TestFailureKindForFetchResultLegacyExtract(t *testing.T) {
	result := &wikitypes.ContentFetchResult{Error: "extract: low quality"}
	assert.Equal(t, wikitypes.FailureExtract, failureKindForFetchResult(result))
}

func TestFailureKindForFetchResultLegacyResolve(t *testing.T) {
	result := &wikitypes.ContentFetchResult{Error: "resolve: HTTP 403"}
	assert.Equal(t, wikitypes.FailureResolve, failureKindForFetchResult(result))
}

func TestFailureKindForFetchResultLegacyFetch(t *testing.T) {
	result := &wikitypes.ContentFetchResult{Error: "connection refused"}
	assert.Equal(t, wikitypes.FailureFetch, failureKindForFetchResult(result))
}

// --- legacyFailureKindFromMessage ---

func TestLegacyFailureKindFromMessage(t *testing.T) {
	assert.Equal(t, wikitypes.FailureExtract, legacyFailureKindFromMessage("extract: something"))
	assert.Equal(t, wikitypes.FailureResolve, legacyFailureKindFromMessage("resolve: HTTP error"))
	assert.Equal(t, wikitypes.FailureFetch, legacyFailureKindFromMessage("connection timeout"))
}

// --- handledURLsByLine ---

func TestHandledURLsByLine(t *testing.T) {
	results := []URLResult{
		{URL: "https://a.com", LineIndex: 0, Handled: true},
		{URL: "https://b.com", LineIndex: 0, Handled: true},
		{URL: "https://c.com", LineIndex: 1, Handled: false},
		{URL: "https://d.com", LineIndex: 2, Handled: true},
	}
	processed := handledURLsByLine(results)
	assert.Len(t, processed[0], 2)
	assert.NotContains(t, processed, 1)
	assert.Len(t, processed[2], 1)
}

func TestHandledURLsByLineEmpty(t *testing.T) {
	processed := handledURLsByLine(nil)
	assert.Empty(t, processed)
}

// --- Result ---

func TestResultOK(t *testing.T) {
	r := &Result{URLResults: []URLResult{{Status: StatusSummaryWritten}}}
	assert.True(t, r.OK())
}

func TestResultNotOK(t *testing.T) {
	r := &Result{URLResults: []URLResult{{Status: StatusUnhandledError}}}
	assert.False(t, r.OK())
}

func TestResultSummary(t *testing.T) {
	r := &Result{
		Flushed: 2,
		URLResults: []URLResult{
			{Status: StatusSummaryWritten, OutputPath: "/path/1"},
			{Status: StatusFailureWritten, OutputPath: "/path/2"},
			{Status: StatusUnhandledError},
		},
	}
	s := r.Summary()
	assert.Equal(t, 3, s["processed"])
	assert.Equal(t, 1, s["succeeded"])
	assert.Equal(t, 1, s["handledFailures"])
	assert.Equal(t, 1, s["unhandledFailures"])
	assert.Equal(t, 2, s["written"])
	assert.Equal(t, 2, s["flushed"])
}

func TestResultSummaryDryRun(t *testing.T) {
	r := &Result{
		DryRun: true,
		URLResults: []URLResult{
			{Status: StatusDryRunSummary},
			{Status: StatusDryRunFailure},
		},
	}
	s := r.Summary()
	assert.Equal(t, 1, s["succeeded"])
	assert.Equal(t, 1, s["handledFailures"])
	assert.True(t, s["dryRun"].(bool))
}

func TestResultActionsDryRun(t *testing.T) {
	r := &Result{DryRun: true, WouldFlush: 3}
	actions := r.Actions()
	assert.Len(t, actions, 2)
	assert.Contains(t, actions[0], "dry-run")
	assert.Contains(t, actions[1], "3 line(s)")
}

func TestResultActionsFlushed(t *testing.T) {
	r := &Result{Flushed: 5}
	actions := r.Actions()
	assert.Len(t, actions, 1)
	assert.Contains(t, actions[0], "5 inbox line(s)")
}

func TestResultActionsEmpty(t *testing.T) {
	r := &Result{}
	assert.Empty(t, r.Actions())
}

// --- AuditResult ---

func TestAuditResultOK(t *testing.T) {
	r := &AuditResult{Issues: nil}
	assert.True(t, r.OK())
}

func TestAuditResultNotOK(t *testing.T) {
	r := &AuditResult{Issues: []checkutil.Issue{{Severity: checkutil.SeverityError}}}
	assert.False(t, r.OK())
}

func TestAuditResultSummary(t *testing.T) {
	r := &AuditResult{Issues: []checkutil.Issue{
		{Severity: checkutil.SeverityError},
		{Severity: checkutil.SeverityWarn},
		{Severity: checkutil.SeverityError},
	}}
	s := r.Summary()
	assert.Equal(t, 3, s["issues"])
	assert.Equal(t, 2, s["errors"])
	assert.Equal(t, 1, s["warnings"])
}

// --- formatConfigLoadError ---

func TestFormatConfigLoadErrorNonLoadError(t *testing.T) {
	err := assert.AnError
	assert.Equal(t, err, formatConfigLoadError(err))
}

// --- resolveInboxConfig ---

func TestResolveInboxConfigDefaults(t *testing.T) {
	cfg := &Config{}
	ic := resolveInboxConfig(cfg)
	assert.Equal(t, 5, ic.concurrency)
	assert.Equal(t, 3*time.Minute, ic.perURLTimeout)
}

func TestResolveInboxConfigExplicit(t *testing.T) {
	cfg := &Config{Wiki: WikiConfig{Concurrency: 10, PerURLTimeout: 120}}
	ic := resolveInboxConfig(cfg)
	assert.Equal(t, 10, ic.concurrency)
	assert.Equal(t, 120*time.Second, ic.perURLTimeout)
}

// --- requireDir / requireFile ---

func TestRequireDirNotFound(t *testing.T) {
	err := requireDir("/tmp/nonexistent-dir-12345", "test dir")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "not found")
}

func TestRequireDirNotADir(t *testing.T) {
	f := filepath.Join(t.TempDir(), "file")
	require.NoError(t, os.WriteFile(f, []byte(""), 0o600))
	err := requireDir(f, "test dir")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "not a directory")
}

func TestRequireFileNotFound(t *testing.T) {
	err := requireFile("/tmp/nonexistent-file-12345", "test file")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "not found")
}

func TestRequireFileIsDir(t *testing.T) {
	err := requireFile(t.TempDir(), "test file")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "is a directory")
}

// --- resolveWikiRoot ---

func TestResolveWikiRootDefault(t *testing.T) {
	assert.Equal(t, defaultWikiRoot, ResolveWikiRoot(&Config{}))
}

func TestResolveWikiRootExplicit(t *testing.T) {
	assert.Equal(t, "/custom", ResolveWikiRoot(&Config{Wiki: WikiConfig{WikiRoot: "/custom"}}))
}

// --- newAIConfig ---

func TestNewAIConfig(t *testing.T) {
	t.Setenv("LLM_EFFORT", "")
	cfg := &Config{
		AI: AIConfig{
			APIKey:      "key",
			BaseURL:     "https://api.example.com/v1",
			Model:       "model",
			Temperature: 0.5,
		},
	}
	ac := newAIConfig(cfg)
	assert.Equal(t, "key", ac.APIKey)
	assert.Equal(t, "https://api.example.com/v1", ac.BaseURL)
	assert.Equal(t, "model", ac.Model)
	assert.Equal(t, 0.5, ac.Temperature)
	assert.True(t, ac.Streaming, "inherits DefaultConfig streaming even without YAML field")
	assert.Empty(t, ac.Effort, "empty AIConfig.Effort left unset; pkg/ai defaults to max at call time")
}

func TestNewAIConfigEffortWired(t *testing.T) {
	ac := newAIConfig(&Config{AI: AIConfig{APIKey: "k", Effort: "high"}})
	assert.Equal(t, "high", ac.Effort, "AIConfig.Effort must flow into the client config")
}

// --- Error types ---

func TestClassifyRetryError(t *testing.T) {
	e := &classifyRetryError{message: "AI timeout"}
	assert.Equal(t, "AI timeout", e.Error())
}

// --- writePendingURL edge cases ---

func TestWritePendingURLNil(t *testing.T) {
	deps := &dependencies{
		writer: &fakeWriter{},
	}
	result := writePendingURL(deps, nil, false)
	assert.Equal(t, StatusUnhandledError, result.Status)
}

func TestWritePendingURLUnhandled(t *testing.T) {
	deps := &dependencies{writer: &fakeWriter{}}
	pending := &pendingURLWrite{URL: "https://example.com", Kind: pendingUnhandled, Error: "some error"}
	result := writePendingURL(deps, pending, false)
	assert.Equal(t, StatusUnhandledError, result.Status)
	assert.Equal(t, "some error", result.Error)
}

func TestWritePendingURLDefault(t *testing.T) {
	deps := &dependencies{writer: &fakeWriter{}}
	pending := &pendingURLWrite{URL: "https://example.com", Kind: "invalid"}
	result := writePendingURL(deps, pending, false)
	assert.Equal(t, StatusUnhandledError, result.Status)
}

func TestWritePendingURLAIError(t *testing.T) {
	deps := &dependencies{writer: &fakeWriter{}}
	pending := &pendingURLWrite{URL: "https://example.com", Kind: pendingAIError, Error: "AI failed"}
	result := writePendingURL(deps, pending, false)
	assert.Equal(t, StatusFailureWritten, result.Status)
	assert.Equal(t, wikitypes.FailureAI, result.FailureType)
}

func TestWritePendingURLExtractFailure(t *testing.T) {
	deps := &dependencies{writer: &fakeWriter{}}
	item := &wikitypes.ClassifyItem{URL: "https://example.com", Title: "Test"}
	pending := &pendingURLWrite{URL: "https://example.com", Kind: pendingExtractFailure, Item: item, ExtraInfo: "too short"}
	result := writePendingURL(deps, pending, false)
	assert.Equal(t, StatusFailureWritten, result.Status)
	assert.Equal(t, wikitypes.FailureExtract, result.FailureType)
}

func TestWritePendingURLFetchFailure(t *testing.T) {
	deps := &dependencies{writer: &fakeWriter{}}
	pending := &pendingURLWrite{URL: "https://example.com", Kind: pendingFetchFailure, FailureType: wikitypes.FailureFetch, ExtraInfo: "timeout"}
	result := writePendingURL(deps, pending, false)
	assert.Equal(t, StatusFailureWritten, result.Status)
	assert.Equal(t, wikitypes.FailureFetch, result.FailureType)
}

func TestWritePendingURLSummaryDryRun(t *testing.T) {
	deps := &dependencies{writer: &fakeWriter{}}
	item := &wikitypes.ClassifyItem{
		URL:       "https://example.com",
		Title:     "Test",
		TopicPath: "topic/path",
		Type:      wikitypes.TypeDeepDive,
		Summary:   &wikitypes.StructuredSummary{Overview: "summary"},
	}
	pending := &pendingURLWrite{URL: "https://example.com", Kind: pendingSummary, Item: item}
	result := writePendingURL(deps, pending, true)
	assert.Equal(t, StatusDryRunSummary, result.Status)
	assert.True(t, result.Handled)
}

func TestWritePendingURLFailureDryRun(t *testing.T) {
	deps := &dependencies{writer: &fakeWriter{}}
	item := &wikitypes.ClassifyItem{URL: "https://example.com", Title: "Test"}
	pending := &pendingURLWrite{URL: "https://example.com", Kind: pendingClassifyFailure, Item: item, ExtraInfo: "info"}
	result := writePendingURL(deps, pending, true)
	assert.Equal(t, StatusDryRunFailure, result.Status)
	assert.True(t, result.Handled)
}

// --- Pipeline helpers ---

func TestPendingExtractFailureWrite(t *testing.T) {
	item := &wikitypes.ClassifyItem{URL: "https://example.com", Title: "Test"}
	p := pendingExtractFailureWrite(item, wikitypes.FailureReasonTooShort, "too short")
	assert.Equal(t, pendingExtractFailure, p.Kind)
	assert.Equal(t, wikitypes.FailureExtract, p.FailureType)
	assert.Equal(t, "too short", p.ExtraInfo)
}

func TestNewPendingUnhandled(t *testing.T) {
	p := newPendingUnhandled("https://example.com", "unknown error")
	assert.Equal(t, pendingUnhandled, p.Kind)
	assert.Equal(t, "unknown error", p.Error)
}

// --- serviceWriter and serviceInboxStore ---

func TestServiceWriterWriteSummary(t *testing.T) {
	store := newFakeMediaStore()
	w := serviceWriter{}
	path, err := w.WriteSummary(&wikitypes.ClassifyItem{
		URL:       "https://example.com",
		Title:     "Test",
		TopicPath: "topic/path",
		Type:      wikitypes.TypeDeepDive,
		Summary:   &wikitypes.StructuredSummary{Overview: "summary"},
	}, &wikiwrite.WriteOptions{R2Store: digestStoreAdapter{store: store}})
	require.NoError(t, err)
	assert.NotEmpty(t, path)
	assert.NotEmpty(t, store.uploads)
}

func TestServiceWriterWriteFailureEntry(t *testing.T) {
	store := newFakeMediaStore()
	w := serviceWriter{}
	path, err := w.WriteFailureEntry(
		&wikitypes.ClassifyItem{URL: "https://example.com"},
		wikitypes.FailureFetch, wikitypes.FailureReasonHTTPError, "timeout",
		&wikiwrite.WriteOptions{R2Store: digestStoreAdapter{store: store}},
	)
	require.NoError(t, err)
	assert.NotEmpty(t, path)
	assert.Contains(t, store.uploads, "logs/digest-fetch-error.jsonl")
}

func TestServiceInboxStoreParseInbox(t *testing.T) {
	path := filepath.Join(t.TempDir(), "inbox.md")
	require.NoError(t, os.WriteFile(path, []byte("- https://example.com/a\n"), 0o600))
	s := serviceInboxStore{}
	entries, err := s.ParseInbox(path)
	require.NoError(t, err)
	assert.Len(t, entries, 1)
}

func TestServiceWriterWriteManualReviewEntry(t *testing.T) {
	store := newFakeMediaStore()
	w := serviceWriter{}
	path, err := w.WriteManualReviewEntry(
		&wikitypes.ClassifyItem{
			URL:       "https://example.com",
			Title:     "Test",
			TopicPath: "topic/path",
			Type:      wikitypes.TypeInbox,
			Summary:   &wikitypes.StructuredSummary{Overview: "needs review"},
		},
		&wikiwrite.WriteOptions{R2Store: digestStoreAdapter{store: store}},
	)
	require.NoError(t, err)
	assert.NotEmpty(t, path)
	assert.Contains(t, store.uploads, "uncat.md")
}

func TestServiceInboxStoreFlushInbox(t *testing.T) {
	path := filepath.Join(t.TempDir(), "inbox.md")
	require.NoError(t, os.WriteFile(path, []byte("- https://example.com/a\n- https://example.com/b\n"), 0o600))
	s := serviceInboxStore{}
	err := s.FlushInbox(path, map[int][]string{0: {"https://example.com/a"}})
	require.NoError(t, err)
	data, readErr := os.ReadFile(path)
	require.NoError(t, readErr)
	assert.NotContains(t, string(data), "https://example.com/a")
	assert.Contains(t, string(data), "https://example.com/b")
}

// --- RunAddURLs edge cases ---

func TestRunAddURLsNilConfig(t *testing.T) {
	_, err := RunAddURLs(context.Background(), AddInput{})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "config is required")
}

func TestRunAddURLsNoURLs(t *testing.T) {
	_, err := RunAddURLs(context.Background(), AddInput{Config: testConfig(t)})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "at least one URL")
}

// --- RunDigest edge cases ---

func TestRunDigestNilConfig(t *testing.T) {
	_, err := RunDigest(context.Background(), DigestInput{})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "config is required")
}

func TestRunDigestNoInboxFile(t *testing.T) {
	_, err := RunDigest(context.Background(), DigestInput{Config: testConfig(t)})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "inbox file")
}

func TestRunDigestEmptyInbox(t *testing.T) {
	deps := newFakeDeps()
	deps.inbox.entries = nil
	cfg := testConfig(t)
	require.NoError(t, os.WriteFile(filepath.Join(cfg.Wiki.WikiRoot, "inbox.md"), []byte(""), 0o600))
	result, err := RunDigest(context.Background(), DigestInput{Config: cfg, deps: deps.dependencies()})
	require.NoError(t, err)
	assert.True(t, result.OK())
	assert.Empty(t, result.URLResults)
}

// --- RunAudit edge cases ---

func TestRunAuditNilConfig(t *testing.T) {
	_, err := RunAudit(context.Background(), AuditInput{})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "config is required")
}

// --- LoadConfig edge cases ---

func TestLoadConfigInvalidFile(t *testing.T) {
	_, err := LoadConfig("/tmp/nonexistent-config-12345.yml", "")
	require.Error(t, err)
}

func TestLoadConfigInvalidYAML(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bad.yml")
	require.NoError(t, os.WriteFile(path, []byte("wiki:\n  concurrency: not-a-number"), 0o600))
	_, err := LoadConfig(path, "")
	require.Error(t, err)
}

// --- formatConfigLoadError ---

func TestFormatConfigLoadErrorStageRead(t *testing.T) {
	err := &configutil.LoadError{Stage: configutil.StageRead, Err: errors.New("file missing")}
	result := formatConfigLoadError(err)
	require.Error(t, result)
	assert.Contains(t, result.Error(), "read config")
	assert.Contains(t, result.Error(), "file missing")
}

func TestFormatConfigLoadErrorStageParse(t *testing.T) {
	err := &configutil.LoadError{Stage: configutil.StageParse, Err: errors.New("bad yaml")}
	result := formatConfigLoadError(err)
	require.Error(t, result)
	assert.Contains(t, result.Error(), "parse config")
	assert.Contains(t, result.Error(), "bad yaml")
}

func TestFormatConfigLoadErrorStageUnmarshal(t *testing.T) {
	err := &configutil.LoadError{Stage: configutil.StageUnmarshal, Err: errors.New("type mismatch")}
	result := formatConfigLoadError(err)
	require.Error(t, result)
	assert.Contains(t, result.Error(), "unmarshal config")
	assert.Contains(t, result.Error(), "type mismatch")
}

func TestFormatConfigLoadErrorStageValidate(t *testing.T) {
	err := &configutil.LoadError{Stage: configutil.StageValidate, Err: errors.New("required field")}
	result := formatConfigLoadError(err)
	require.Error(t, result)
	assert.Contains(t, result.Error(), "validate config")
	assert.Contains(t, result.Error(), "required field")
}

func TestFormatConfigLoadErrorUnknownStage(t *testing.T) {
	err := &configutil.LoadError{Stage: "unknown", Err: errors.New("something")}
	result := formatConfigLoadError(err)
	require.Error(t, result)
	// Unknown stage returns the original error
	assert.Contains(t, result.Error(), "something")
}

// --- RunDigest parse inbox error ---

func TestRunDigestParseInboxError(t *testing.T) {
	deps := newFakeDeps()
	deps.inbox.parseErr = errors.New("parse failed")
	cfg := testConfig(t)
	require.NoError(t, os.WriteFile(filepath.Join(cfg.Wiki.WikiRoot, "inbox.md"), []byte("bad content"), 0o600))

	_, err := RunDigest(context.Background(), DigestInput{Config: cfg, deps: deps.dependencies()})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "parse inbox")
}

// --- RunDigest flush inbox error ---

func TestRunDigestFlushInboxError(t *testing.T) {
	deps := newFakeDeps()
	deps.inbox.entries = []wikiwrite.InboxEntry{{URL: "https://example.com/a", LineIndex: 1}}
	deps.inbox.flushErr = errors.New("flush failed")
	deps.fetcher.results["https://example.com/a"] = &wikitypes.ContentFetchResult{Title: "A", Body: "body"}
	deps.classifier.results["https://example.com/a"] = &wikitypes.ClassifyResult{
		TopicPath:   "topic/path",
		WikiType:    wikitypes.TypeDeepDive,
		ContentType: wikitypes.ContentText,
		Summary:     &wikitypes.StructuredSummary{Overview: "summary"},
	}
	cfg := testConfig(t)
	require.NoError(t, os.WriteFile(filepath.Join(cfg.Wiki.WikiRoot, "inbox.md"), []byte("- https://example.com/a\n"), 0o600))

	result, err := RunDigest(context.Background(), DigestInput{Config: cfg, deps: deps.dependencies()})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "flush inbox")
	// Result is still returned even on flush error
	assert.NotNil(t, result)
}

// --- RunAudit changed-only but no RunCmd ---

func TestRunAuditChangedOnlyNoRunCmd(t *testing.T) {
	cfg := testConfig(t)
	// No RunCmd provided but ChangedOnly=true → will fail in changedWikiMarkdownPaths
	// because it uses a nil CommandRunner
	_, err := RunAudit(context.Background(), AuditInput{
		Config:      cfg,
		ChangedOnly: true,
	})
	require.Error(t, err)
}

// --- prepareURLAttempt ---

func TestPrepareURLAttemptNilFetchResult(t *testing.T) {
	deps := newFakeDeps()
	// Configure fetcher to return nil
	deps.fetcher.results["https://example.com/a"] = nil
	deps.fetcher.returnNil = true

	pending := onlyPending(t, prepareURLAttempt(context.Background(), deps.dependencies(), "https://example.com/a"))
	assert.Equal(t, pendingFetchFailure, pending.Kind)
	assert.Equal(t, wikitypes.FailureFetch, pending.FailureType)
}

func TestPrepareURLAttemptEmptyFetchResultError(t *testing.T) {
	deps := newFakeDeps()
	deps.fetcher.results["https://example.com/a"] = &wikitypes.ContentFetchResult{
		Error:       "connection refused",
		FailureKind: wikitypes.FailureFetch,
	}

	pending := onlyPending(t, prepareURLAttempt(context.Background(), deps.dependencies(), "https://example.com/a"))
	assert.Equal(t, pendingFetchFailure, pending.Kind)
	assert.Equal(t, wikitypes.FailureFetch, pending.FailureType)
}

func TestPrepareURLAttemptVideoContentTooShort(t *testing.T) {
	deps := newFakeDeps()
	deps.fetcher.results["https://www.bilibili.com/video/BV1abc/"] = &wikitypes.ContentFetchResult{
		Title: "Video",
		Body:  "short", // < 600 runes
	}

	result := onlyPending(t, prepareURLAttempt(context.Background(), deps.dependencies(), "https://www.bilibili.com/video/BV1abc/"))
	assert.Equal(t, pendingExtractFailure, result.Kind)
	assert.Contains(t, result.ExtraInfo, "too short")
}

func TestPrepareURLAttemptNilClassifierEmptyContent(t *testing.T) {
	deps := newFakeDeps()
	deps.fetcher.results["https://example.com/a"] = &wikitypes.ContentFetchResult{
		Title: "Title",
		Body:  "  ", // whitespace-only → empty after trim
	}
	// No classifier result set → returns nil

	result := onlyPending(t, prepareURLAttempt(context.Background(), deps.dependencies(), "https://example.com/a"))
	assert.Equal(t, pendingExtractFailure, result.Kind)
	assert.Contains(t, result.ExtraInfo, "empty content")
}

func TestPrepareURLAttemptNilClassifierNonEmptyContent(t *testing.T) {
	deps := newFakeDeps()
	deps.fetcher.results["https://example.com/a"] = &wikitypes.ContentFetchResult{
		Title: "Title",
		Body:  "some real content here",
	}
	// No classifier result → AI unavailable pending (handled failure, not unhandled err)

	pending := onlyPending(t, prepareURLAttempt(context.Background(), deps.dependencies(), "https://example.com/a"))
	assert.Equal(t, pendingAIError, pending.Kind)
	assert.Contains(t, pending.Error, "AI classify unavailable")
}

func TestPrepareURLAttemptCatalogUnavailable(t *testing.T) {
	deps := newFakeDeps()
	deps.fetcher.results["https://example.com/a"] = &wikitypes.ContentFetchResult{
		Title: "Title",
		Body:  "some real content here",
	}
	deps.classifier.errs["https://example.com/a"] = wikiclassify.ErrCatalogUnavailable

	pending := onlyPending(t, prepareURLAttempt(context.Background(), deps.dependencies(), "https://example.com/a"))
	assert.Equal(t, pendingAIError, pending.Kind)
	assert.Equal(t, wikitypes.FailureReasonCatalog, pending.FailureReason)
	assert.Contains(t, pending.Error, "topic catalog unavailable")
}

func TestPrepareURLAttemptClassifyFailure(t *testing.T) {
	deps := newFakeDeps()
	deps.fetcher.results["https://example.com/a"] = &wikitypes.ContentFetchResult{
		Title: "Title",
		Body:  "some real content here",
	}
	deps.classifier.results["https://example.com/a"] = &wikitypes.ClassifyResult{
		TopicPath:    "none",
		WikiType:     wikitypes.TypeInbox,
		RejectReason: "low quality",
	}

	result := onlyPending(t, prepareURLAttempt(context.Background(), deps.dependencies(), "https://example.com/a"))
	assert.Equal(t, pendingClassifyFailure, result.Kind)
}

// --- prepareInboxEntry ---

func TestPrepareInboxEntryFetchFailureError(t *testing.T) {
	deps := newFakeDeps()
	deps.fetcher.results["https://example.com/a"] = &wikitypes.ContentFetchResult{
		Error:       "resolve: HTTP 403",
		FailureKind: wikitypes.FailureResolve,
	}

	entry := wikiwrite.InboxEntry{URL: "https://example.com/a", LineIndex: 0}
	inboxCfg := inboxConfig{concurrency: 1, perURLTimeout: 60 * time.Second}
	result := onlyPending(t, prepareInboxEntry(context.Background(), deps.dependencies(), entry, inboxCfg))
	assert.Equal(t, pendingFetchFailure, result.Kind)
	assert.Equal(t, wikitypes.FailureResolve, result.FailureType)
}

func TestPrepareInboxEntryClassifyRetryError(t *testing.T) {
	deps := newFakeDeps()
	deps.fetcher.results["https://example.com/a"] = &wikitypes.ContentFetchResult{
		Title: "Title",
		Body:  "some real content here",
	}
	// No classifier result → AI error JSONL path (not raw uncat dump)

	entry := wikiwrite.InboxEntry{URL: "https://example.com/a", LineIndex: 0}
	inboxCfg := inboxConfig{concurrency: 1, perURLTimeout: 60 * time.Second}
	result := onlyPending(t, prepareInboxEntry(context.Background(), deps.dependencies(), entry, inboxCfg))
	assert.Equal(t, pendingAIError, result.Kind)
	assert.Contains(t, result.Error, "AI classify unavailable")
	assert.Nil(t, result.Item)
}

func TestWritePendingRetryExhaustedFlushes(t *testing.T) {
	deps := newFakeDeps()
	result := writePendingURL(deps.dependencies(), &pendingURLWrite{
		URL:           "https://example.com/a",
		Kind:          pendingFetchFailure,
		FailureType:   wikitypes.FailureExtract,
		FailureReason: wikitypes.FailureReasonRetryExhausted,
		ExtraInfo:     "retry limit reached",
	}, false)
	assert.Equal(t, StatusFailureWritten, result.Status)
	assert.True(t, result.Handled)
	assert.False(t, result.Retryable)
	assert.Equal(t, wikitypes.FailureReasonRetryExhausted, result.FailureReason)
}

func TestPrepareInboxEntryAuthRetryExhausted(t *testing.T) {
	deps := newFakeDeps()
	d := deps.dependencies()
	d.failures = &failureHistory{authCounts: map[string]int{
		urlutil.NormalizeForDedup("https://example.com/a"): maxAuthFailures,
	}}

	entry := wikiwrite.InboxEntry{URL: "https://example.com/a", LineIndex: 0}
	inboxCfg := inboxConfig{concurrency: 1, perURLTimeout: 60 * time.Second}
	result := onlyPending(t, prepareInboxEntry(context.Background(), d, entry, inboxCfg))
	assert.Equal(t, pendingFetchFailure, result.Kind)
	assert.Equal(t, wikitypes.FailureReasonRetryExhausted, result.FailureReason)
	assert.Contains(t, result.ExtraInfo, "prior auth failures")
}

// --- processAddURL ---

func TestProcessAddURLFetchFailure(t *testing.T) {
	deps := newFakeDeps()
	deps.fetcher.results["https://example.com/a"] = &wikitypes.ContentFetchResult{
		Error:       "resolve: HTTP 403",
		FailureKind: wikitypes.FailureResolve,
	}

	results := processAddURL(context.Background(), deps.dependencies(), "https://example.com/a", false)
	require.Len(t, results, 1)
	assert.Equal(t, StatusFailureWritten, results[0].Status)
	assert.Equal(t, wikitypes.FailureResolve, results[0].FailureType)
}

func TestProcessAddURLUnhandledError(t *testing.T) {
	deps := newFakeDeps()
	deps.fetcher.results["https://example.com/a"] = nil
	deps.fetcher.returnNil = true

	results := processAddURL(context.Background(), deps.dependencies(), "https://example.com/a", false)
	// nil fetch result → fetch failure pending → writePendingURL → failure written
	require.Len(t, results, 1)
	assert.Equal(t, StatusFailureWritten, results[0].Status)
}

// --- writeClassifyFailure ---

func TestWriteClassifyFailureWriterError(t *testing.T) {
	deps := newFakeDeps()
	deps.writer.failureErr = errors.New("disk full")
	item := &wikitypes.ClassifyItem{URL: "https://example.com", Title: "Test"}

	result := writeClassifyFailure(deps.dependencies(), item, "info", false)
	assert.Equal(t, StatusUnhandledError, result.Status)
	assert.Contains(t, result.Error, "disk full")
	assert.Equal(t, wikitypes.FailureClassify, result.FailureType)
}

// --- writeExtractFailure ---

func TestWriteExtractFailureWriterError(t *testing.T) {
	deps := newFakeDeps()
	deps.writer.failureErr = errors.New("write failed")
	item := &wikitypes.ClassifyItem{URL: "https://example.com", Title: "Test"}

	result := writeExtractFailure(deps.dependencies(), item, wikitypes.FailureReasonEmpty, "info", false)
	assert.Equal(t, StatusUnhandledError, result.Status)
	assert.Contains(t, result.Error, "write failed")
	assert.Equal(t, wikitypes.FailureExtract, result.FailureType)
}

func TestWriteExtractFailureDryRun(t *testing.T) {
	deps := newFakeDeps()
	item := &wikitypes.ClassifyItem{URL: "https://example.com", Title: "Test"}

	result := writeExtractFailure(deps.dependencies(), item, wikitypes.FailureReasonEmpty, "info", true)
	assert.Equal(t, StatusDryRunFailure, result.Status)
	assert.True(t, result.Handled)
	assert.True(t, deps.writer.failures[0].dryRun)
}

// --- writeFetchFailure ---

func TestWriteFetchFailureWriterError(t *testing.T) {
	deps := newFakeDeps()
	deps.writer.failureErr = errors.New("write failed")

	result := writeFetchFailure(deps.dependencies(), "https://example.com", wikitypes.FailureFetch, wikitypes.FailureReasonHTTPError, "timeout", false)
	assert.Equal(t, StatusUnhandledError, result.Status)
	assert.Contains(t, result.Error, "write failed")
	assert.Equal(t, wikitypes.FailureFetch, result.FailureType)
}

func TestWriteFetchFailureDryRun(t *testing.T) {
	deps := newFakeDeps()

	result := writeFetchFailure(deps.dependencies(), "https://example.com", wikitypes.FailureFetch, wikitypes.FailureReasonHTTPError, "timeout", true)
	assert.Equal(t, StatusDryRunFailure, result.Status)
	assert.False(t, result.Handled, "transient failures keep the inbox line")
	assert.True(t, result.Retryable)
	assert.True(t, deps.writer.failures[0].dryRun)
}

// --- writeAIError ---

func TestWriteAIErrorWriterError(t *testing.T) {
	deps := newFakeDeps()
	deps.writer.failureErr = errors.New("write failed")

	result := writeAIError(deps.dependencies(), "https://example.com", wikitypes.FailureReasonAI, "AI timeout", false)
	assert.Equal(t, StatusUnhandledError, result.Status)
	assert.Contains(t, result.Error, "write failed")
	assert.Equal(t, wikitypes.FailureAI, result.FailureType)
}

func TestWriteAIErrorDryRun(t *testing.T) {
	deps := newFakeDeps()

	result := writeAIError(deps.dependencies(), "https://example.com", wikitypes.FailureReasonAI, "AI timeout", true)
	assert.Equal(t, StatusDryRunFailure, result.Status)
	assert.False(t, result.Handled, "AI failure is transient; keep the inbox line")
	assert.True(t, result.Retryable)
	assert.True(t, deps.writer.failures[0].dryRun)
}

func TestWriteCatalogErrorIsRetryableAndDistinct(t *testing.T) {
	deps := newFakeDeps()

	result := writeAIError(deps.dependencies(), "https://example.com", wikitypes.FailureReasonCatalog, "catalog down", true)
	assert.Equal(t, wikitypes.FailureReasonCatalog, result.FailureReason)
	assert.True(t, result.Retryable)
	assert.False(t, result.Handled)
}

// --- writeSummary ---

func TestWriteSummaryNeedsManualReview(t *testing.T) {
	deps := newFakeDeps()
	// NMR + legal topic path + overview → promote to topic write (recall)
	item := &wikitypes.ClassifyItem{
		URL:               "https://example.com",
		Title:             "Test",
		TopicPath:         "topic/path",
		Type:              wikitypes.TypeDeepDive,
		Summary:           &wikitypes.StructuredSummary{Overview: "summary"},
		NeedsManualReview: true,
	}

	result := writeSummary(deps.dependencies(), item, false, false)
	assert.Equal(t, StatusSummaryWritten, result.Status)
	assert.True(t, result.Handled)
	assert.Contains(t, result.OutputPath, "summary.md")
	assert.NotContains(t, result.OutputPath, "uncat.md")
	assert.False(t, item.NeedsManualReview)
}

func TestWriteSummaryNeedsManualReviewNoTopicGoesUncat(t *testing.T) {
	deps := newFakeDeps()
	item := &wikitypes.ClassifyItem{
		URL:               "https://example.com",
		Title:             "Test",
		TopicPath:         "",
		Type:              wikitypes.TypeInbox,
		Summary:           &wikitypes.StructuredSummary{Overview: "summary"},
		NeedsManualReview: true,
		RouteReason:       wikitypes.RouteReasonNoTopicMatch,
	}

	result := writeSummary(deps.dependencies(), item, false, false)
	assert.Equal(t, StatusSummaryWritten, result.Status)
	assert.True(t, result.Handled)
	assert.Contains(t, result.OutputPath, "uncat.md")
}

func TestWriteSummaryManualReviewWriterError(t *testing.T) {
	deps := newFakeDeps()
	deps.writer.failureErr = errors.New("disk full")
	// No topic path → stays on uncat path and hits WriteManualReviewEntry error
	item := &wikitypes.ClassifyItem{
		URL:               "https://example.com",
		Title:             "Test",
		TopicPath:         "",
		Type:              wikitypes.TypeInbox,
		Summary:           &wikitypes.StructuredSummary{Overview: "summary"},
		NeedsManualReview: true,
	}

	result := writeSummary(deps.dependencies(), item, false, false)
	assert.Equal(t, StatusUnhandledError, result.Status)
	assert.Contains(t, result.Error, "disk full")
}

func TestWriteSummaryWriterError(t *testing.T) {
	deps := newFakeDeps()
	deps.writer.summaryErr = errors.New("write failed")
	item := &wikitypes.ClassifyItem{
		URL:       "https://example.com",
		Title:     "Test",
		TopicPath: "topic/path",
		Type:      wikitypes.TypeDeepDive,
		Summary:   &wikitypes.StructuredSummary{Overview: "summary"},
	}

	result := writeSummary(deps.dependencies(), item, false, false)
	assert.Equal(t, StatusUnhandledError, result.Status)
	assert.Contains(t, result.Error, "write failed")
}

// --- requireDir non-IsNotExist stat error ---

func TestRequireDirStatError(t *testing.T) {
	// Use a path with null byte to trigger a stat error that's not IsNotExist
	err := requireDir("/tmp/\x00invalid-path", "test dir")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "stat test dir")
}

// --- writeSummary manual review dry run ---

func TestWriteSummaryNeedsManualReviewDryRun(t *testing.T) {
	deps := newFakeDeps()
	item := &wikitypes.ClassifyItem{
		URL:               "https://example.com",
		Title:             "Test",
		TopicPath:         "topic/path",
		Type:              wikitypes.TypeDeepDive,
		Summary:           &wikitypes.StructuredSummary{Overview: "summary"},
		NeedsManualReview: true,
	}

	result := writeSummary(deps.dependencies(), item, true, false)
	assert.Equal(t, StatusDryRunSummary, result.Status)
	assert.True(t, result.Handled)
}

// --- RunAddURLs wikiRoot not found ---

func TestRunAddURLsWikiRootNotFound(t *testing.T) {
	cfg := &Config{
		AI:   AIConfig{Model: "model", BaseURL: "https://example.com/v1"},
		Wiki: WikiConfig{WikiRoot: "/tmp/nonexistent-wiki-root-12345"},
	}
	_, err := RunAddURLs(context.Background(), AddInput{
		Config: cfg,
		URLs:   []string{"https://example.com/a"},
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "wiki root")
}

// --- RunDigest wikiRoot not found ---

func TestRunDigestWikiRootNotFound(t *testing.T) {
	cfg := &Config{
		AI:   AIConfig{Model: "model", BaseURL: "https://example.com/v1"},
		Wiki: WikiConfig{WikiRoot: "/tmp/nonexistent-wiki-root-12345"},
	}
	_, err := RunDigest(context.Background(), DigestInput{Config: cfg})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "wiki root")
}

// --- RunAudit wikiRoot not found ---

func TestRunAuditWikiRootNotFound(t *testing.T) {
	cfg := &Config{
		AI:   AIConfig{Model: "model", BaseURL: "https://example.com/v1"},
		Wiki: WikiConfig{WikiRoot: "/tmp/nonexistent-wiki-root-12345"},
	}
	_, err := RunAudit(context.Background(), AuditInput{Config: cfg})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "wiki root")
}

// --- prepareURLAttempt title fallback ---

func TestPrepareURLAttemptTitleFallback(t *testing.T) {
	deps := newFakeDeps()
	deps.fetcher.results["https://example.com/a"] = &wikitypes.ContentFetchResult{
		Title: "", // empty title → falls back to URL
		Body:  "some real content here with enough data for classification",
	}
	deps.classifier.results["https://example.com/a"] = &wikitypes.ClassifyResult{
		TopicPath:   "topic/path",
		WikiType:    wikitypes.TypeDeepDive,
		ContentType: wikitypes.ContentText,
		Summary:     &wikitypes.StructuredSummary{Overview: "summary"},
	}

	result := onlyPending(t, prepareURLAttempt(context.Background(), deps.dependencies(), "https://example.com/a"))
	assert.NotNil(t, result.Item)
	assert.Equal(t, "https://example.com/a", result.Item.Title)
}

// --- processAddURL unhandled error ---

func TestProcessAddURLUnhandledClassifyRetryError(t *testing.T) {
	deps := newFakeDeps()
	deps.fetcher.results["https://example.com/a"] = &wikitypes.ContentFetchResult{
		Title: "Title",
		Body:  "some real content",
	}
	// No classifier result → AI failure JSONL (retryable), not unhandled.

	results := processAddURL(context.Background(), deps.dependencies(), "https://example.com/a", false)
	require.Len(t, results, 1)
	assert.Equal(t, StatusFailureWritten, results[0].Status)
	assert.False(t, results[0].Handled, "transient AI failure keeps the inbox line")
	assert.Equal(t, wikitypes.FailureAI, results[0].FailureType)
}

// --- RunDigest no entries handled (unhandled error) ---

func TestRunDigestNoEntriesHandled(t *testing.T) {
	deps := newFakeDeps()
	deps.inbox.entries = []wikiwrite.InboxEntry{{URL: "https://example.com/a", LineIndex: 1}}
	deps.fetcher.returnNil = true
	cfg := testConfig(t)
	require.NoError(t, os.WriteFile(filepath.Join(cfg.Wiki.WikiRoot, "inbox.md"), []byte("- https://example.com/a\n"), 0o600))

	result, err := RunDigest(context.Background(), DigestInput{Config: cfg, deps: deps.dependencies()})
	require.NoError(t, err)
	// A nil fetch result is a driver bug/cancellation, so keep the inbox line.
	assert.True(t, result.OK())
	assert.Equal(t, 0, result.Flushed)
	require.Len(t, result.URLResults, 1)
	assert.False(t, result.URLResults[0].Handled)
	assert.True(t, result.URLResults[0].Retryable)
}

// --- LoadConfig validation error ---

// --- resolveDependencies coverage ---

func TestResolveDependenciesNilDeps(t *testing.T) {
	cfg := testConfig(t)
	deps := resolveDependencies(cfg, nil)
	assert.NotNil(t, deps)
	assert.NotNil(t, deps.fetcher)
	assert.NotNil(t, deps.classifier)
	assert.NotNil(t, deps.writer)
	assert.NotNil(t, deps.inbox)
}

func TestResolveDependenciesPartialDeps(t *testing.T) {
	cfg := testConfig(t)
	deps := resolveDependencies(cfg, &dependencies{
		fetcher: &fakeFetcher{results: map[string]*wikitypes.ContentFetchResult{}},
	})
	assert.NotNil(t, deps)
	assert.NotNil(t, deps.fetcher)
	assert.NotNil(t, deps.classifier)
	assert.NotNil(t, deps.writer)
	assert.NotNil(t, deps.inbox)
}

// --- changedMarkdownPathsFromGit git error ---

func TestChangedMarkdownPathsFromGitGitError(t *testing.T) {
	runCmd := func(_ context.Context, _, _ string, _ ...string) ([]byte, error) {
		return []byte("error"), errors.New("git failed")
	}
	_, err := changedMarkdownPathsFromGit(context.Background(), "/repo", "wiki", runCmd)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "list changed wiki files")
}

// --- changedWikiGitRoots filepath.Abs error ---

func TestChangedWikiGitRootsAbsError(t *testing.T) {
	// filepath.Abs can fail on some systems with invalid paths, but on Unix
	// it almost never fails. Test with empty string (returns cwd, no error).
	// Instead, test the gitOutput nil CommandRunner path inside changedWikiGitRoots.
	runCmd := func(_ context.Context, _, _ string, _ ...string) ([]byte, error) {
		return []byte(""), errors.New("git not found")
	}
	_, err := changedWikiGitRoots(context.Background(), t.TempDir(), runCmd)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "find git worktree")
}

func TestFailureReasonForFetchResultNotFound(t *testing.T) {
	assert.Equal(t, wikitypes.FailureReasonNotFound, failureReasonForFetchResult(&wikitypes.ContentFetchResult{
		Error:       "GET https://example.com: 404 Not Found",
		FailureKind: wikitypes.FailureResolve,
	}))
	assert.False(t, failureRetryable(wikitypes.FailureReasonNotFound))
}

func TestFailureRetryableTerminalAndAuthReasons(t *testing.T) {
	assert.False(t, failureRetryable(wikitypes.FailureReasonPaidContent))
	assert.False(t, failureRetryable(wikitypes.FailureReasonEmpty))
	assert.True(t, failureRetryable(wikitypes.FailureReasonBrowserError),
		"transient browser errors stay retryable")
	assert.False(t, failureRetryable(wikitypes.FailureReasonBrowserUnreachable),
		"DNS/TLS/connection-refused pages are terminal")
	assert.True(t, failureRetryable(wikitypes.FailureReasonAuthRequired),
		"non-Bilibili auth failures can recover after a site login")
}
