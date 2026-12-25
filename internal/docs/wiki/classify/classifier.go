package classify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/xbpk3t/docs-alfred/internal/docs/wiki/fetch"
	"github.com/xbpk3t/docs-alfred/internal/docs/wiki/prompt"
	"github.com/xbpk3t/docs-alfred/internal/docs/wiki/types"
	"log/slog"
	"maps"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/samber/lo"
	"github.com/xbpk3t/docs-alfred/internal/gh/index"
	"github.com/xbpk3t/docs-alfred/pkg/ai"
	"github.com/xbpk3t/docs-alfred/pkg/textutil"
	"github.com/xbpk3t/docs-alfred/pkg/validator"
)

const noneVal = "none"

// minContentForVideo is the minimum content length (in runes) for video content
// to be classified. Below this threshold the fetched content is likely just
// metadata (title, stats, description) without a transcript, making classification
// unreliable.
const minContentForVideo = 600

var (
	// ErrCatalogUnavailable reports that topic candidates could not be loaded
	// before classification. Callers must treat it as a transient catalog
	// outage, not as an AI failure.
	ErrCatalogUnavailable = errors.New("topic catalog unavailable")
	// ErrVideoTooShort reports video metadata without a usable transcript.
	ErrVideoTooShort = errors.New("video content too short (likely no transcript)")
)

// chatFn is the AI chat entrypoint; tests may inject a fake.
type chatFn func(ctx context.Context, cfg *ai.ClientConfig, messages []ai.Message) (string, error)

// Classifier handles AI-powered classification of URLs.
type Classifier struct {
	catalogErr     error
	AIConfig       *ai.ClientConfig
	chat           chatFn
	loadGHTopics   func() ([]ghindex.TopicCandidate, error)
	WikiRoot       string
	GhTopicsURL    string
	catalog        []ghindex.TopicCandidate
	MinConfidence  float64
	MaxContentSize int // max chars sent to AI; 0 defaults to 20000
	catalogMu      sync.Mutex
	catalogLoaded  bool
}

// ClassifierOption customizes a classifier.
type ClassifierOption func(*Classifier)

// WithMaxContentSize sets the max character count sent to AI for content.
func WithMaxContentSize(n int) ClassifierOption {
	return func(c *Classifier) { c.MaxContentSize = n }
}

// WithChatFn injects a chat implementation (tests).
func WithChatFn(fn chatFn) ClassifierOption {
	return func(c *Classifier) { c.chat = fn }
}

// NewClassifier creates a new Classifier.
func NewClassifier(aiCfg *ai.ClientConfig, wikiRoot, ghTopicsURL string, opts ...ClassifierOption) *Classifier {
	c := &Classifier{
		AIConfig:       aiCfg,
		chat:           ai.ChatContext,
		WikiRoot:       wikiRoot,
		GhTopicsURL:    ghTopicsURL,
		MinConfidence:  0.30,
		MaxContentSize: 20000,
	}
	for _, opt := range opts {
		opt(c)
	}
	if c.MinConfidence <= 0 {
		c.MinConfidence = 0.45
	}
	if c.chat == nil {
		c.chat = ai.ChatContext
	}

	return c
}

// DetectContentType determines the content type from a URL.
// ClassifyURL performs full classification on a URL with fetched title + content.
// Pipeline: classify-json (topic+summary) then optional light verify pass
// (text/media only; repo skips — reserved for vs pathway).
// A non-nil error distinguishes a catalog/AI outage from an empty result.
func (c *Classifier) ClassifyURL(ctx context.Context, urlStr, title, content string) (*types.ClassifyResult, error) {
	return c.ClassifyURLInTopic(ctx, urlStr, title, content, TopicPin{})
}

// ClassifyURLInTopic classifies a child post that inherits its container's
// archive location instead of choosing one (a zhihu answer inside a question
// thread). A zero pin keeps the normal choose-your-own-topic behavior.
// Empty content returns (nil, nil); catalog and AI failures return typed errors.
func (c *Classifier) ClassifyURLInTopic(
	ctx context.Context,
	urlStr, title, content string,
	pin TopicPin,
) (*types.ClassifyResult, error) {
	contentType := fetch.DetectContentType(strings.ToLower(urlStr))
	if strings.TrimSpace(content) == "" {
		slog.Warn("Classification skipped for empty content", "url", urlStr)

		return nil, nil
	}

	// For video content, require transcript-length content. Short content
	// (e.g., 492 bytes of bilibili metadata without subtitles) can't produce
	// meaningful summaries; treat as extraction failure instead of routing to
	// uncategorized.
	if contentType == types.ContentVideo && len([]rune(content)) < minContentForVideo {
		slog.Warn("Video content too short (likely no transcript)", "url", urlStr, "len", len(content))

		return nil, fmt.Errorf("%w: %d chars", ErrVideoTooShort, len([]rune(content)))
	}

	// A pinned post already knows where it goes, so it needs no catalog: an
	// outage must not turn every child of a thread into a classify failure.
	var candidates []ghindex.TopicCandidate
	if !pin.IsSet() {
		var err error
		candidates, err = c.classificationCandidates(ctx, urlStr, title, content)
		if err != nil {
			slog.Warn("Classification candidates unavailable", "url", urlStr, "error", err)

			return nil, fmt.Errorf("%w: %w", ErrCatalogUnavailable, err)
		}
		if len(candidates) == 0 {
			slog.Warn("Classification skipped with no topic candidates", "url", urlStr)

			return nil, ErrCatalogUnavailable
		}
	}

	maxLen := c.MaxContentSize
	if maxLen <= 0 {
		maxLen = 20000
	}

	unit := types.DetectUnit(urlStr)

	// Single-step classification using the unit's prompt, which returns both
	// classification (topic, type, metadata) and structured summary.
	classified, err := c.classifyOnly(ctx, urlStr, unit, title, contentType, content, candidates, maxLen, pin)
	if err != nil {
		slog.Warn("AI classification failed", "url", urlStr, "error", err)

		return nil, fmt.Errorf("AI classify failed: %w", err)
	}
	pin.applyTo(classified)

	// Light verify pass: never blocks digest success.
	c.maybeVerify(ctx, classified, unit, pin.IsSet(), urlStr, title, contentType, content, maxLen)

	result := c.buildClassifyResult(classified, contentType, candidates, urlStr)
	if result == nil {
		return nil, errors.New("classification returned no result")
	}

	return result, nil
}

// TopicPin pins the archive location of a child post to its container's
// classification. The zero value means "choose your own topic".
type TopicPin struct {
	TopicPath string
	WikiType  types.ClassifyType
}

// IsSet reports whether the pin carries a usable archive location.
func (p TopicPin) IsSet() bool {
	return strings.TrimSpace(p.TopicPath) != "" && p.WikiType != ""
}

// applyTo overwrites the AI's topic/type choice with the pin. The pinned path
// was already resolved against the catalog by the container's own
// classification, so re-deriving it from model output — which could paraphrase
// it or invent "none" — would only lose information.
func (p TopicPin) applyTo(classified *aiClassification) {
	if !p.IsSet() || classified == nil {
		return
	}

	classified.TopicPath = p.TopicPath
	classified.WikiType = p.WikiType
}

// buildClassifyResult processes the AI classification result and builds a types.ClassifyResult.
// It handles manual review, rejection, validation, metadata building, and empty summary checks.
//
// Recall-oriented routing: when the AI marks needsManualReview but still provides a
// candidate-valid topicPath with confidence >= MinConfidence and a non-empty overview,
// the item is treated as a normal topic write (NMR is cleared).
func (c *Classifier) buildClassifyResult(classified *aiClassification, contentType string, candidates []ghindex.TopicCandidate, urlStr string) *types.ClassifyResult {
	if classified == nil {
		return nil
	}

	suggested := suggestedTopicFromAI(classified.TopicPath)

	if !hasClassifyContent(classified) {
		if classified.RejectReason != "" {
			return rejectedClassifyResult(classified, contentType, errors.New(classified.RejectReason))
		}
		slog.Warn("Empty summary/timeline from classification", "url", urlStr)

		return nil
	}

	if classified.RejectReason != "" {
		return rejectedClassifyResult(classified, contentType, errors.New(classified.RejectReason))
	}

	// NMR + good summary: try to promote to topic when path is usable; else uncat with reason.
	if classified.NeedsManualReview {
		return c.routeManualReviewWithGoodContent(classified, contentType, candidates, suggested)
	}

	if validationErr := c.validateAIClassificationBasics(classified); validationErr != nil {
		// Low confidence with good summary → uncat (not hard reject), keep suggested topic.
		if classified.Confidence < c.MinConfidence {
			return c.manualReviewRouteResult(classified, contentType, suggested, types.RouteReasonNeedsManualReview)
		}
		slog.Warn("AI classification rejected", "url", urlStr, "error", validationErr)

		return rejectedClassifyResult(classified, contentType, validationErr)
	}

	topicPath, topicOK := c.resolveWritableTopicPath(classified.TopicPath, candidates)
	if !topicOK {
		reason := types.RouteReasonNoTopicMatch
		raw := strings.TrimSpace(classified.TopicPath)
		if raw != "" && raw != noneVal && raw != "inbox" {
			reason = types.RouteReasonInvalidTopicPath
		}

		return c.manualReviewRouteResult(classified, contentType, suggested, reason)
	}

	metaBlock := buildMetaBlock(classified)

	return &types.ClassifyResult{
		TopicPath:         topicPath,
		WikiType:          normalizeWritableWikiType(classified),
		ContentType:       contentType,
		Summary:           classified.Summary,
		Timeline:          classified.Timeline,
		MetadataBlock:     metaBlock,
		SuggestedTopic:    suggested,
		Confidence:        classified.Confidence,
		NeedsManualReview: false,
	}
}

// hasClassifyContent reports whether the AI returned a usable body: either the
// legacy StructuredSummary or the chat-mode timeline.
func hasClassifyContent(c *aiClassification) bool {
	if c == nil {
		return false
	}
	if strings.TrimSpace(c.Timeline) != "" {
		return true
	}

	return c.Summary != nil && strings.TrimSpace(c.Summary.Overview) != ""
}

// normalizeWritableWikiType resolves the contradiction a resolved topic path
// can still carry: the AI returning wikiType "inbox" (or an unknown value)
// next to a candidate-valid path. The path is authoritative once resolved, so
// the type must name a real write target; repo metadata keeps its review type.
func normalizeWritableWikiType(classified *aiClassification) types.ClassifyType {
	wikiType := classified.WikiType
	if isValidClassifyType(wikiType) && wikiType != types.TypeInbox {
		return wikiType
	}
	if classified.Metadata != nil && classified.Metadata.ContentType == types.DisplayTypeRepo {
		return types.TypeRepoEval
	}

	return types.TypeDeepDive
}

// routeManualReviewWithGoodContent implements recall-oriented NMR handling.
func (c *Classifier) routeManualReviewWithGoodContent(
	classified *aiClassification,
	contentType string,
	candidates []ghindex.TopicCandidate,
	suggested string,
) *types.ClassifyResult {
	topicPath, topicOK := c.resolveWritableTopicPath(classified.TopicPath, candidates)
	if topicOK && classified.Confidence >= c.MinConfidence {
		metaBlock := buildMetaBlock(classified)

		return &types.ClassifyResult{
			TopicPath:         topicPath,
			WikiType:          normalizeWritableWikiType(classified),
			ContentType:       contentType,
			Summary:           classified.Summary,
			Timeline:          classified.Timeline,
			MetadataBlock:     metaBlock,
			SuggestedTopic:    suggested,
			Confidence:        classified.Confidence,
			NeedsManualReview: false,
		}
	}

	reason := types.RouteReasonNeedsManualReview
	if !topicOK {
		raw := strings.TrimSpace(classified.TopicPath)
		if raw == "" || raw == noneVal || raw == "inbox" {
			reason = types.RouteReasonNoTopicMatch
		} else {
			reason = types.RouteReasonInvalidTopicPath
		}
	}

	return c.manualReviewRouteResult(classified, contentType, suggested, reason)
}

// manualReviewRouteResult builds an uncat-bound result with preserved summary + attribution.
func (c *Classifier) manualReviewRouteResult(
	classified *aiClassification,
	contentType string,
	suggested string,
	reason string,
) *types.ClassifyResult {
	wikiType := classified.WikiType
	if !isValidClassifyType(wikiType) {
		wikiType = types.TypeInbox
	}

	return &types.ClassifyResult{
		TopicPath:         "",
		WikiType:          wikiType,
		ContentType:       contentType,
		Summary:           classified.Summary,
		Timeline:          classified.Timeline,
		MetadataBlock:     "",
		SuggestedTopic:    suggested,
		RouteReason:       reason,
		Confidence:        classified.Confidence,
		NeedsManualReview: true,
	}
}

// suggestedTopicFromAI keeps AI's original path for observability when non-sentinel.
func suggestedTopicFromAI(topicPath string) string {
	topicPath = strings.TrimSpace(topicPath)
	if topicPath == "" || topicPath == noneVal || topicPath == "inbox" {
		return ""
	}

	return topicPath
}

// resolveWritableTopicPath returns a candidate-valid depth-3 path, or false.
// Exact match first; then fuzzy leaf match (strip ***, parens, wrong parent type).
func (c *Classifier) resolveWritableTopicPath(topicPath string, candidates []ghindex.TopicCandidate) (string, bool) {
	topicPath = strings.TrimSpace(topicPath)
	if topicPath == "" || topicPath == noneVal || topicPath == "inbox" {
		return "", false
	}
	if err := ValidateRelativeWikiPath(c.WikiRoot, topicPath); err != nil {
		// still try fuzzy — AI often invents almost-right paths
		if resolved, ok := fuzzyMatchTopicPath(topicPath, candidates); ok {
			return resolved, true
		}

		return "", false
	}
	if ValidateTopicPathDepth(topicPath) {
		if len(candidates) == 0 || candidatePathSet(candidates)[topicPath] {
			return topicPath, true
		}
	}
	if resolved, ok := fuzzyMatchTopicPath(topicPath, candidates); ok {
		return resolved, true
	}

	return "", false
}

// normalizeTopicLeafKey strips markdown stars, parenthetical notes, and lowercases
// for leaf comparison (e.g. "***golang代码常用写法***（…）" → "golang代码常用写法").
func normalizeTopicLeafKey(s string) string {
	s = strings.TrimSpace(s)
	s = strings.ReplaceAll(s, "*", "")
	s = stripParentheticalNotes(s)
	s = strings.Join(strings.Fields(s), "")

	return strings.ToLower(s)
}

func stripParentheticalNotes(s string) string {
	for {
		next := stripOneParenthetical(s, "（", "）")
		next = stripOneParenthetical(next, "(", ")")
		next = strings.TrimSpace(next)
		if next == s {
			return s
		}
		s = next
	}
}

func stripOneParenthetical(s, open, closeDelim string) string {
	i := strings.Index(s, open)
	if i < 0 {
		return s
	}
	j := strings.Index(s[i:], closeDelim)
	if j < 0 {
		return s
	}

	return s[:i] + s[i+j+len(closeDelim):]
}

// leafKeysSimilar reports whether two normalized leaf keys are a confident match.
func leafKeysSimilar(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	if a == b {
		return true
	}
	if len(a) < 4 && len(b) < 4 {
		return false
	}
	if !strings.Contains(a, b) && !strings.Contains(b, a) {
		return false
	}
	short, long := a, b
	if len(short) > len(long) {
		short, long = long, short
	}

	return len(short) >= 4 && len(short)*2 >= len(long)
}

type fuzzyTopicHit struct {
	path string
	tag  string
	typ  string
}

func candidateMatchesLeaf(c ghindex.TopicCandidate, leafKey string) bool {
	parts := strings.Split(strings.Trim(c.Path, "/"), "/")
	if len(parts) != 3 {
		return false
	}
	if leafKeysSimilar(normalizeTopicLeafKey(parts[2]), leafKey) {
		return true
	}

	return leafKeysSimilar(normalizeTopicLeafKey(c.Display), leafKey)
}

func collectFuzzyTopicHits(leafKey string, candidates []ghindex.TopicCandidate) []fuzzyTopicHit {
	var hits []fuzzyTopicHit
	seen := map[string]bool{}
	for _, c := range candidates {
		if !candidateMatchesLeaf(c, leafKey) || seen[c.Path] {
			continue
		}
		parts := strings.Split(strings.Trim(c.Path, "/"), "/")
		if len(parts) != 3 {
			continue
		}
		seen[c.Path] = true
		hits = append(hits, fuzzyTopicHit{path: c.Path, tag: parts[0], typ: parts[1]})
	}

	return hits
}

func pickUniqueHit(hits []fuzzyTopicHit) (string, bool) {
	if len(hits) == 1 {
		return hits[0].path, true
	}

	return "", false
}

func filterHitsByTagType(hits []fuzzyTopicHit, tag, typ string) []fuzzyTopicHit {
	var out []fuzzyTopicHit
	for _, h := range hits {
		if strings.EqualFold(h.tag, tag) && strings.EqualFold(h.typ, typ) {
			out = append(out, h)
		}
	}

	return out
}

func filterHitsByTag(hits []fuzzyTopicHit, tag string) []fuzzyTopicHit {
	var out []fuzzyTopicHit
	for _, h := range hits {
		if strings.EqualFold(h.tag, tag) {
			out = append(out, h)
		}
	}

	return out
}

// disambiguateFuzzyHits prefers same tag/type, then same tag.
func disambiguateFuzzyHits(parts []string, hits []fuzzyTopicHit) (string, bool) {
	if path, ok := pickUniqueHit(hits); ok {
		return path, true
	}
	switch {
	case len(parts) >= 3:
		if path, ok := pickUniqueHit(filterHitsByTagType(hits, parts[0], parts[1])); ok {
			return path, true
		}
		return pickUniqueHit(filterHitsByTag(hits, parts[0]))
	case len(parts) == 2:
		return pickUniqueHit(filterHitsByTag(hits, parts[0]))
	default:
		return "", false
	}
}

// fuzzyMatchTopicPath maps an AI-invented path onto a unique catalog path by leaf.
// Examples:
//
//	kernel/NP/QUIC → kernel/HTTP/QUIC
//	langs/golang/golang代码常用写法 → langs/golang/***golang代码常用写法***（…）
func fuzzyMatchTopicPath(topicPath string, candidates []ghindex.TopicCandidate) (string, bool) {
	if len(candidates) == 0 {
		return "", false
	}
	parts := strings.Split(strings.Trim(topicPath, "/"), "/")
	if len(parts) == 0 {
		return "", false
	}
	leafKey := normalizeTopicLeafKey(parts[len(parts)-1])
	if leafKey == "" {
		return "", false
	}
	hits := collectFuzzyTopicHits(leafKey, candidates)
	if len(hits) == 0 {
		return "", false
	}

	return disambiguateFuzzyHits(parts, hits)
}

// ResolveTopicPathAmong maps topicPath onto a key in valid (exact or fuzzy leaf).
// Used by the write layer when ValidTopicPaths rejects an almost-correct AI path.
func ResolveTopicPathAmong(topicPath string, valid map[string]bool) (string, bool) {
	topicPath = strings.TrimSpace(topicPath)
	if topicPath == "" || valid == nil {
		return "", false
	}
	if valid[topicPath] {
		return topicPath, true
	}
	cands := make([]ghindex.TopicCandidate, 0, len(valid))
	for p := range valid {
		cands = append(cands, ghindex.TopicCandidate{Path: p, Display: filepath.Base(p)})
	}

	return fuzzyMatchTopicPath(topicPath, cands)
}

// aiClassification holds the parsed classification result from the AI call.
// Timeline is the chat-mode body; when present the summary is unused.
type aiClassification struct {
	Summary           *types.StructuredSummary `json:"summary"`
	Metadata          *types.EntryMetadata     `json:"metadata"`
	TopicPath         string                   `json:"topicPath"`
	WikiType          types.ClassifyType       `json:"wikiType"`
	ContentType       string                   `json:"contentType"`
	Timeline          string                   `json:"timeline,omitempty"`
	RejectReason      string                   `json:"rejectReason,omitempty"`
	Confidence        float64                  `json:"confidence"`
	NeedsManualReview bool                     `json:"needsManualReview"`
}

// buildMetaBlock builds the metadata codeblock body from an aiClassification.
func buildMetaBlock(result *aiClassification) string {
	if result.Metadata != nil {
		kv := metadataToMap(result.Metadata)
		if len(kv) > 0 {
			var pairs []string
			// Deterministic order: Type first, then alphabetical.
			if v, ok := kv["Type"]; ok {
				pairs = append(pairs, "Type: "+v)
				delete(kv, "Type")
			}
			for _, k := range slices.Sorted(maps.Keys(kv)) {
				pairs = append(pairs, k+": "+kv[k])
			}

			return strings.Join(pairs, "\n")
		}
	}

	return ""
}

func metadataToMap(m *types.EntryMetadata) map[string]string {
	if m == nil {
		return nil
	}
	kv := make(map[string]string, 2)
	for _, f := range [...][2]string{
		{"Type", m.ContentType},
		{"quality", m.Quality},
		{"author", m.Author},
		{"uncertainties", m.Uncertainties},
		{"duration", m.Duration},
		{"transcriptQuality", m.TranscriptQuality},
		{"verdict", m.Verdict},
		{"language", m.Language},
	} {
		if f[1] != "" {
			kv[f[0]] = f[1]
		}
	}
	if len(m.Tags) > 0 {
		kv["tags"] = strings.Join(m.Tags, ", ")
	}
	if m.Stars > 0 {
		kv["stars"] = strconv.Itoa(m.Stars)
	}

	return kv
}

// RenderStructuredSummary converts a types.StructuredSummary to markdown sections.
// Iterates struct fields in order, using JSON tags as headings.
// Add/remove fields in types.StructuredSummary — rendering adapts automatically.
func RenderStructuredSummary(s *types.StructuredSummary) string {
	if s == nil {
		return ""
	}

	var b strings.Builder
	v := reflect.ValueOf(*s)
	t := v.Type()
	for i := range t.NumField() {
		field := t.Field(i)
		key := types.JSONFieldName(field.Tag)
		if key == "" {
			continue
		}
		fv := v.Field(i)
		switch fv.Kind() {
		case reflect.String:
			s := fv.String()
			if s == "" {
				continue
			}
			fmt.Fprintf(&b, "#### %s\n%s\n\n", key, s)
		case reflect.Slice:
			if fv.Len() == 0 {
				continue
			}
			fmt.Fprintf(&b, "#### %s\n", key)
			renderSliceElements(&b, fv)
			b.WriteString("\n")
		}
	}

	return strings.TrimSpace(b.String())
}

// renderSliceElements writes one line per slice element.
func renderSliceElements(b *strings.Builder, fv reflect.Value) {
	for j := range fv.Len() {
		fmt.Fprintf(b, "- %s\n", fv.Index(j).String())
	}
}

// classifyOnlyResult holds the parsed JSON from the classify-only AI call.
// It shares the same shape as aiClassification and can be used interchangeably.
type classifyOnlyResult = aiClassification

// classifyOnly runs the AI classification call. AI/network failures are
// retried only inside ChatContext; malformed JSON/validation failures get a
// bounded re-ask here without multiplying the transport retries.
func (c *Classifier) classifyOnly(
	ctx context.Context,
	urlStr string,
	unit types.UnitType,
	title, contentType, content string,
	candidates []ghindex.TopicCandidate,
	maxLen int,
	pin TopicPin,
) (*aiClassification, error) {
	// A pinned post renders its template against the pin, so it has no
	// candidates to render; the template's {{if .TopicPath}} skips the block.
	selection := prompt.SelectDetail(urlStr, unit)
	if selection.Mode == prompt.ModeChat && utf8.RuneCountInString(content) > maxLen {
		return c.classifyChatChunked(ctx, urlStr, title, contentType, content, candidates, maxLen, pin)
	}

	promptContent := textutil.TruncateUTF8(content, maxLen)
	if selection.Mode == prompt.ModeChat {
		// Chat mode budgets by runes and chunks over-limit conversations;
		// a within-budget transcript must arrive whole (TruncateUTF8 counts bytes).
		promptContent = content
	}
	promptText, err := prompt.Render(selection.File, &promptData{
		CandidateTree: FormatTopicCandidatesGrouped(candidates),
		Title:         textutil.TruncateUTF8(title, 200),
		URL:           urlStr,
		ContentType:   contentType,
		Content:       promptContent,
		TopicPath:     pin.TopicPath,
		WikiType:      string(pin.WikiType),
		PromptMode:    selection.Mode,
	})
	if err != nil {
		return nil, fmt.Errorf("render classify prompt: %w", err)
	}

	return c.callClassifyPrompt(ctx, promptText, selection.Mode)
}

// callClassifyPrompt asks the model for one classification JSON and retries
// only malformed/structurally invalid output. c.chat already performs bounded
// transport retries with jitter/Retry-After; retrying AI/network failures here
// would multiply one slow call into nine attempts.
func (c *Classifier) callClassifyPrompt(ctx context.Context, promptText, mode string) (*aiClassification, error) {
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		r, err := c.chat(ctx, c.AIConfig, []ai.Message{{Role: "user", Content: promptText}})
		if err != nil {
			return nil, fmt.Errorf("AI classify call: %w", err)
		}

		parsed, err := parseClassifyOnlyResult(r)
		if err != nil {
			lastErr = fmt.Errorf("parse classify JSON: %w", err)

			continue
		}
		if err := validateClassifyResultForMode(parsed, mode); err != nil {
			lastErr = fmt.Errorf("validate classify result: %w", err)

			continue
		}

		return parsed, nil
	}

	return nil, lastErr
}

// aiChatChunkTurn is one turn returned by the per-chunk map prompt.
type aiChatChunkTurn struct {
	Me         string   `json:"me"`
	Status     string   `json:"status"`
	AI         []string `json:"ai"`
	Conclusion []string `json:"conclusion"`
	Number     int      `json:"number"`
}

// aiChatChunkResult is the JSON shape of the per-chunk map prompt. Chunk
// turns are structured (not free-form markdown) so multiple fragments of one
// oversized turn merge under a single Turn heading.
type aiChatChunkResult struct {
	Digest string            `json:"digest"`
	Turns  []aiChatChunkTurn `json:"turns"`
}

// classifyChatChunked handles long AI-chat conversations with a map step over
// turn chunks and a final summary step. Each chunk is one AI call bounded by
// maxLen runes; its Turn fragments are merged into the timeline, while only
// the compact per-chunk digests feed the final classification/summary call.
func (c *Classifier) classifyChatChunked(
	ctx context.Context,
	urlStr, title, contentType, content string,
	candidates []ghindex.TopicCandidate,
	maxLen int,
	pin TopicPin,
) (*aiClassification, error) {
	chunks := chunkAIChatUnits(splitAIChatTurns(content), maxLen)
	slog.Info("AI chat chunked classification",
		"url", urlStr, "chunks", len(chunks), "chars", utf8.RuneCountInString(content))
	results := make([]aiChatChunkResult, 0, len(chunks))
	digests := make([]string, 0, len(chunks))
	for i, chunk := range chunks {
		promptText, err := prompt.Render("ai-chat-chunk.txt", &promptData{
			Title:       textutil.TruncateUTF8(title, 200),
			URL:         urlStr,
			ContentType: contentType,
			Content:     chunk,
		})
		if err != nil {
			return nil, fmt.Errorf("render chat chunk prompt %d: %w", i+1, err)
		}
		res, err := c.callChatChunkPrompt(ctx, promptText)
		if err != nil {
			return nil, fmt.Errorf("chat chunk %d/%d: %w", i+1, len(chunks), err)
		}
		results = append(results, *res)
		digests = append(digests, fmt.Sprintf("### 片段 %d\n%s", i+1, strings.TrimSpace(res.Digest)))
	}

	promptText, err := prompt.Render("ai-chat-summary.txt", &promptData{
		CandidateTree: FormatTopicCandidatesGrouped(candidates),
		Title:         textutil.TruncateUTF8(title, 200),
		URL:           urlStr,
		ContentType:   contentType,
		Content:       strings.Join(digests, "\n\n"),
		TopicPath:     pin.TopicPath,
		WikiType:      string(pin.WikiType),
		PromptMode:    prompt.ModeChat,
	})
	if err != nil {
		return nil, fmt.Errorf("render chat summary prompt: %w", err)
	}
	classified, err := c.callClassifyPrompt(ctx, promptText, prompt.ModeChat)
	if err != nil {
		return nil, fmt.Errorf("chat summary classify: %w", err)
	}
	classified.Timeline = mergeChatTimeline(results, classified.Timeline)

	return classified, nil
}

// callChatChunkPrompt asks the model for one chunk's structured Turn content
// and digest.
func (c *Classifier) callChatChunkPrompt(ctx context.Context, promptText string) (*aiChatChunkResult, error) {
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		r, err := c.chat(ctx, c.AIConfig, []ai.Message{{Role: "user", Content: promptText}})
		if err != nil {
			return nil, fmt.Errorf("AI chat chunk call: %w", err)
		}
		var parsed aiChatChunkResult
		if err := json.Unmarshal([]byte(stripMarkdownFences(strings.TrimSpace(r))), &parsed); err != nil {
			lastErr = fmt.Errorf("parse chat chunk JSON: %w", err)

			continue
		}
		if err := validateAIChatChunkResult(&parsed); err != nil {
			lastErr = err

			continue
		}

		return &parsed, nil
	}

	return nil, lastErr
}

func validateAIChatChunkResult(res *aiChatChunkResult) error {
	if strings.TrimSpace(res.Digest) == "" || len(res.Turns) == 0 {
		return errors.New("chat chunk result requires turns and digest")
	}
	for _, turn := range res.Turns {
		if turn.Number <= 0 {
			return errors.New("chat chunk turn requires a positive number")
		}
		if strings.TrimSpace(turn.Me) == "" && len(turn.AI) == 0 && len(turn.Conclusion) == 0 {
			return fmt.Errorf("chat chunk turn %d has no content", turn.Number)
		}
	}

	return nil
}

// aiChatTurnUnit is one original turn split out of a driver transcript.
type aiChatTurnUnit struct {
	content string
	number  int
}

// splitAIChatTurns splits a driver-rendered transcript on its numbered turn
// headings. Content without headings becomes one unit numbered 1.
func splitAIChatTurns(content string) []aiChatTurnUnit {
	lines := strings.Split(content, "\n")
	var units []aiChatTurnUnit
	var cur []string
	curNum := 0
	flush := func() {
		text := strings.TrimSpace(strings.Join(cur, "\n"))
		if text != "" {
			if curNum <= 0 {
				curNum = len(units) + 1
			}
			units = append(units, aiChatTurnUnit{number: curNum, content: text})
		}
		cur = nil
		curNum = 0
	}
	for _, line := range lines {
		if strings.HasPrefix(line, fetch.AIChatTurnHeadingPrefix) {
			flush()
			curNum = parseAIChatTurnNumber(line)
		}
		cur = append(cur, line)
	}
	flush()

	return units
}

func parseAIChatTurnNumber(line string) int {
	rest := strings.TrimSpace(strings.TrimPrefix(line, fetch.AIChatTurnHeadingPrefix))
	end := 0
	for end < len(rest) && rest[end] >= '0' && rest[end] <= '9' {
		end++
	}
	if end == 0 {
		return 0
	}
	n, err := strconv.Atoi(rest[:end])
	if err != nil {
		return 0
	}

	return n
}

// chunkAIChatUnits greedily packs turn units into chunks of at most maxRunes
// runes. Every fragment of an oversized turn keeps its Turn heading so the
// chunk prompt can report the original number and merge it back as one turn.
func chunkAIChatUnits(units []aiChatTurnUnit, maxRunes int) []string {
	if maxRunes <= 0 {
		maxRunes = 20000
	}
	var chunks []string
	var cur strings.Builder
	curRunes := 0
	flush := func() {
		if cur.Len() == 0 {
			return
		}
		chunks = append(chunks, strings.TrimSpace(cur.String()))
		cur.Reset()
		curRunes = 0
	}
	for _, unit := range units {
		unit.content = strings.TrimSpace(unit.content)
		if unit.content == "" {
			continue
		}
		n := utf8.RuneCountInString(unit.content)
		if n > maxRunes {
			flush()
			chunks = append(chunks, splitLongChatUnit(unit, maxRunes)...)

			continue
		}
		if cur.Len() > 0 && curRunes+2+n > maxRunes {
			flush()
		}
		if cur.Len() > 0 {
			cur.WriteString("\n\n")
			curRunes += 2
		}
		cur.WriteString(unit.content)
		curRunes += n
	}
	flush()

	return chunks
}

// splitLongChatUnit cuts one oversized turn into windows of at most maxRunes,
// re-prefixing each fragment with the same Turn heading and preferring a
// newline boundary in the second half of the window.
func splitLongChatUnit(unit aiChatTurnUnit, maxRunes int) []string {
	heading := fmt.Sprintf("%s%d", fetch.AIChatTurnHeadingPrefix, unit.number)
	body := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(unit.content), heading))
	if body == "" {
		body = strings.TrimSpace(unit.content)
	}
	if utf8.RuneCountInString(unit.content) <= maxRunes {
		return []string{strings.TrimSpace(unit.content)}
	}
	bodyBudget := maxRunes - utf8.RuneCountInString(heading) - 2
	if bodyBudget < 1 {
		bodyBudget = maxRunes
	}
	runes := []rune(body)
	var out []string
	for len(runes) > 0 {
		cut := bodyBudget
		if cut > len(runes) {
			cut = len(runes)
		}
		if cut < len(runes) {
			for i := cut; i > cut/2; i-- {
				if runes[i-1] == '\n' {
					cut = i

					break
				}
			}
		}
		if part := strings.TrimSpace(string(runes[:cut])); part != "" {
			out = append(out, heading+"\n\n"+part)
		}
		runes = runes[cut:]
	}

	return out
}

type mergedChatTurn struct {
	status     string
	me         []string
	ai         []string
	conclusion []string
	number     int
}

// mergeChatTimeline folds per-chunk structured turns into one timeline: all
// fragments of the same Turn number share one heading, in first-seen order.
func mergeChatTimeline(results []aiChatChunkResult, summary string) string {
	order := collectMergedChatTurns(results)

	var b strings.Builder
	b.WriteString("## Turn")
	for _, turn := range order {
		writeMergedChatTurn(&b, turn)
	}
	writeChatSummary(&b, summary)

	return strings.TrimSpace(b.String())
}

func collectMergedChatTurns(results []aiChatChunkResult) []*mergedChatTurn {
	var order []*mergedChatTurn
	byNumber := make(map[int]*mergedChatTurn)
	for _, res := range results {
		for i := range res.Turns {
			turn := &res.Turns[i]
			merged := byNumber[turn.Number]
			if merged == nil {
				merged = &mergedChatTurn{number: turn.Number}
				byNumber[turn.Number] = merged
				order = append(order, merged)
			}
			mergeChatTurn(merged, turn)
		}
	}

	return order
}

func mergeChatTurn(merged *mergedChatTurn, turn *aiChatChunkTurn) {
	if me := strings.TrimSpace(turn.Me); me != "" {
		merged.me = appendUniqueString(merged.me, me)
	}
	for _, item := range turn.AI {
		merged.ai = appendUniqueString(merged.ai, strings.TrimSpace(item))
	}
	for _, item := range turn.Conclusion {
		merged.conclusion = appendUniqueString(merged.conclusion, strings.TrimSpace(item))
	}
	if status := strings.TrimSpace(turn.Status); status != "" {
		merged.status = status
	}
}

func writeMergedChatTurn(b *strings.Builder, turn *mergedChatTurn) {
	fmt.Fprintf(b, "\n\n### Turn #%d", turn.number)
	if len(turn.me) > 0 {
		fmt.Fprintf(b, "\n\n**Me**：\n\n%s", strings.Join(turn.me, "\n\n"))
	}
	if len(turn.ai) > 0 {
		b.WriteString("\n\n**AI**：")
		writeChatBulletLines(b, turn.ai)
	}
	if len(turn.conclusion) > 0 || turn.status != "" {
		b.WriteString("\n\n**结论 / 状态**：")
		writeChatBulletLines(b, turn.conclusion)
		if turn.status != "" {
			fmt.Fprintf(b, "\n- **状态**：%s", turn.status)
		}
	}
	b.WriteString("\n\n---")
}

func writeChatBulletLines(b *strings.Builder, items []string) {
	for _, item := range items {
		fmt.Fprintf(b, "\n- %s", item)
	}
}

func writeChatSummary(b *strings.Builder, summary string) {
	summary = strings.TrimSpace(summary)
	if summary == "" {
		return
	}
	if !strings.HasPrefix(summary, "## 总结") {
		summary = "## 总结\n\n" + summary
	}
	b.WriteString("\n\n")
	b.WriteString(summary)
}

func appendUniqueString(dst []string, value string) []string {
	if value == "" || slices.Contains(dst, value) {
		return dst
	}

	return append(dst, value)
}

type verifyPromptData struct {
	URL         string
	Title       string
	ContentType string
	Overview    string
	Content     string
	KeyPoints   []string
}

// shouldSkipVerify reports whether the light verify pass should be skipped.
// Repo reviews are reserved for the vs pathway (zzz/repo/vs); digest verify
// targets text/media technical content. A pinned child post skips too: its
// thread's synthesis entry already runs verify, and that is where
// cross-answer contradictions surface. The predicate is child-ness, not the
// URL's shape — a standalone answer permalink has no synthesis to defer to.
func shouldSkipVerify(classified *aiClassification, pinned bool) bool {
	if classified == nil {
		return true
	}
	if pinned {
		return true
	}
	if classified.Metadata != nil && classified.Metadata.ContentType == types.DisplayTypeRepo {
		return true
	}
	// Fallback: review wikiType without explicit metadata still skips.
	if classified.WikiType == types.TypeRepoEval {
		return true
	}
	return false
}

// maybeVerify runs a best-effort second AI pass and fills summary.verify.
// Failures are logged and never fail classification.
func (c *Classifier) maybeVerify(
	ctx context.Context,
	classified *aiClassification,
	unit types.UnitType,
	pinned bool,
	urlStr, title, contentType, content string,
	maxLen int,
) {
	if shouldSkipVerify(classified, pinned) {
		slog.Debug("verify pass skipped", "url", urlStr, "reason", "repo_review_or_pinned_child", "unit", unit)
		return
	}
	if classified.Summary == nil {
		return
	}
	if ctx.Err() != nil {
		slog.Warn("verify pass skipped: context done", "url", urlStr, "error", ctx.Err())
		return
	}

	verifyText, err := c.runVerify(ctx, urlStr, title, contentType, content, classified.Summary, maxLen)
	if err != nil {
		slog.Warn("verify pass failed; continuing without verify section", "url", urlStr, "error", err)
		return
	}
	classified.Summary.Verify = verifyText
}

func (c *Classifier) runVerify(
	ctx context.Context,
	urlStr, title, contentType, content string,
	summary *types.StructuredSummary,
	maxLen int,
) (string, error) {
	overview := ""
	var keyPoints []string
	if summary != nil {
		overview = summary.Overview
		keyPoints = summary.KeyPoints
	}
	// Keep verify prompt smaller than classify; assertions need less raw body.
	verifyMax := maxLen
	if verifyMax > 12000 {
		verifyMax = 12000
	}
	promptText, err := prompt.Render("verify-simple.txt", &verifyPromptData{
		URL:         urlStr,
		Title:       textutil.TruncateUTF8(title, 200),
		ContentType: contentType,
		Overview:    textutil.TruncateUTF8(overview, 1500),
		KeyPoints:   keyPoints,
		Content:     textutil.TruncateUTF8(content, verifyMax),
	})
	if err != nil {
		return "", fmt.Errorf("render verify prompt: %w", err)
	}

	// c.chat already retries transient AI/network failures; the verify pass is
	// best-effort, so one call (plus ChatContext's bounded retries) is enough.
	r, err := c.chat(ctx, c.AIConfig, []ai.Message{{Role: "user", Content: promptText}})
	if err != nil {
		return "", fmt.Errorf("AI verify call: %w", err)
	}
	parsed := parseVerifyOutput(r)
	if parsed == "" {
		return "", errors.New("empty verify output")
	}

	return parsed, nil
}

// parseVerifyOutput accepts plain markdown or a thin JSON wrapper {"verify":"..."}.
func parseVerifyOutput(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	raw = stripMarkdownFences(raw)
	// Thin JSON wrapper {"verify":"..."}.
	if strings.HasPrefix(raw, "{") {
		var wrap struct {
			Verify string `json:"verify"`
		}
		if err := json.Unmarshal([]byte(raw), &wrap); err == nil && strings.TrimSpace(wrap.Verify) != "" {
			return strings.TrimSpace(wrap.Verify)
		}
	}
	return raw
}

// stripMarkdownFences strips outer ```lang ... ``` fences when present.
func stripMarkdownFences(s string) string {
	if !strings.HasPrefix(s, "```") {
		return s
	}
	s = strings.TrimPrefix(s, "```")
	if nl := strings.IndexByte(s, '\n'); nl >= 0 {
		first := strings.TrimSpace(s[:nl])
		if first == "" || first == "markdown" || first == "md" || first == "json" {
			s = s[nl+1:]
		}
	}
	if idx := strings.LastIndex(s, "```"); idx >= 0 {
		s = s[:idx]
	}
	return strings.TrimSpace(s)
}

func parseClassifyOnlyResult(raw string) (*classifyOnlyResult, error) {
	raw = strings.TrimSpace(raw)
	var result classifyOnlyResult
	if err := json.Unmarshal([]byte(raw), &result); err != nil {
		return nil, err
	}
	return &result, nil
}

// validateClassifyResult validates the parsed classification result using struct tags.
// Returns an error if any field violates its constraints (e.g., tags is not an array,
// quality format is invalid, required fields are missing).
func validateClassifyResult(result *classifyOnlyResult) error {
	if result == nil {
		return errors.New("nil classify result")
	}

	if result.Summary != nil {
		if err := validator.Struct(result.Summary); err != nil {
			return fmt.Errorf("summary: %w", err)
		}
	}

	if result.Metadata != nil {
		if err := validator.Struct(result.Metadata); err != nil {
			return fmt.Errorf("metadata: %w", err)
		}
	}

	return nil
}

// validateClassifyResultForMode adds the mode-specific body contract on top of
// struct validation: chat prompts must return a non-empty timeline instead of
// the legacy summary.
func validateClassifyResultForMode(result *classifyOnlyResult, mode string) error {
	if mode == prompt.ModeChat {
		normalizeChatClassification(result)
	}
	if err := validateClassifyResult(result); err != nil {
		return err
	}
	if mode == prompt.ModeChat && strings.TrimSpace(result.Timeline) == "" {
		return errors.New("timeline is required for chat mode")
	}
	if mode == prompt.ModeChat {
		rawTopic := strings.TrimSpace(result.TopicPath)
		if rawTopic != "" && rawTopic != noneVal && rawTopic != "inbox" &&
			!ValidateTopicPathDepth(rawTopic) {
			return fmt.Errorf("chat topicPath must be a full tag/type/topic path: %q", rawTopic)
		}
	}

	return nil
}

// normalizeChatClassification drops metadata fields that belong only to media
// or repo entries. Chat prompts should omit them, but free/loose models often
// echo placeholders such as transcriptQuality="N/A", which would fail strict
// enum validation and kill an otherwise good digest.
func normalizeChatClassification(result *classifyOnlyResult) {
	if result == nil {
		return
	}
	result.ContentType = types.ContentText
	if result.Metadata == nil {
		return
	}
	result.Metadata.ContentType = types.ContentText
	result.Metadata.Duration = ""
	result.Metadata.TranscriptQuality = ""
	result.Metadata.Verdict = ""
	result.Metadata.Stars = 0
}

type promptData struct {
	DirTree       string
	GHTopicTree   string
	CandidateTree string
	Title         string
	URL           string
	Type          string
	ContentType   string
	Content       string
	TopicPath     string
	WikiType      string
	// PromptMode selects the shared output-schema variant: "quick-repo" for
	// the nix-about adopt-or-skip verdict, "chat" for the AI-chat timeline,
	// "" for the standard deep summary. A single field keeps the JSON contract
	// in one shared template.
	PromptMode string
}

func (c *Classifier) classificationCandidates(
	_ context.Context,
	_,
	_,
	_ string,
) ([]ghindex.TopicCandidate, error) {
	remote, err := c.ghTopicCatalog()
	if err != nil {
		return nil, err
	}

	return remote, nil
}

func (c *Classifier) ghTopicCatalog() ([]ghindex.TopicCandidate, error) {
	c.catalogMu.Lock()
	defer c.catalogMu.Unlock()

	if c.catalogLoaded && c.catalogErr == nil {
		return c.catalog, nil
	}

	loader := c.loadGHTopics
	if loader == nil {
		loader = c.defaultGHTopicsLoader
	}
	catalog, err := loader()
	if err != nil {
		c.catalogErr = err
		slog.Warn("Remote wiki topic catalog unavailable; using local candidates only", "error", err)

		return nil, err
	}

	c.catalog = catalog
	c.catalogErr = nil
	c.catalogLoaded = true

	return c.catalog, nil
}

// defaultGHTopicsLoader loads topic candidates from the remote gh.yml URL when
// configured; otherwise falls back to the local split data/gh tree.
func (c *Classifier) defaultGHTopicsLoader() ([]ghindex.TopicCandidate, error) {
	cfg := ghindex.LocalGHConfig{WikiRoot: c.WikiRoot}
	if strings.TrimSpace(c.GhTopicsURL) == "" {
		return ghindex.LocalTopicCatalog(cfg)
	}

	return ghindex.RemoteTopicCatalog(cfg, c.GhTopicsURL)
}

func (c *Classifier) validateAIClassificationBasics(result *aiClassification) error {
	if result == nil {
		return errors.New("classification result is nil")
	}
	if result.NeedsManualReview {
		return errors.New("AI marked result for manual review")
	}
	if result.Confidence < c.MinConfidence {
		return fmt.Errorf("confidence %.2f below %.2f", result.Confidence, c.MinConfidence)
	}
	if !isValidClassifyType(result.WikiType) {
		return fmt.Errorf("invalid wiki type: %s", result.WikiType)
	}
	if result.ContentType != "" && !isValidContentType(result.ContentType) {
		return fmt.Errorf("invalid content type: %s", result.ContentType)
	}

	return nil
}

// validateTopicPathDepth ensures topicPath has exactly 3 segments (folder/type/topic).
func ValidateTopicPathDepth(topicPath string) bool {
	return strings.Count(topicPath, "/") == 2
}

func rejectedClassifyResult(result *aiClassification, detectedContentType string, rejectErr error) *types.ClassifyResult {
	if result == nil {
		return nil
	}
	reason := "classification rejected"
	if rejectErr != nil {
		reason = rejectErr.Error()
	}
	contentType := detectedContentType
	if contentType == "" {
		contentType = result.ContentType
	}

	return &types.ClassifyResult{
		TopicPath:         strings.TrimSpace(result.TopicPath),
		WikiType:          result.WikiType,
		ContentType:       contentType,
		Summary:           result.Summary,
		Timeline:          result.Timeline,
		SuggestedTopic:    suggestedTopicFromAI(result.TopicPath),
		Confidence:        result.Confidence,
		NeedsManualReview: result.NeedsManualReview,
		RejectReason:      reason,
	}
}

func candidatePathSet(candidates []ghindex.TopicCandidate) map[string]bool {
	return lo.SliceToMap(candidates, func(c ghindex.TopicCandidate) (string, bool) {
		return c.Path, true
	})
}

func isValidClassifyType(typ types.ClassifyType) bool {
	switch typ {
	case types.TypeRepoEval, types.TypeDeepDive, types.TypeInbox:
		return true
	default:
		return false
	}
}

func isValidContentType(contentType string) bool {
	switch contentType {
	case types.ContentText, types.ContentVideo, types.ContentAudio:
		return true
	default:
		return false
	}
}

// ValidateRelativeWikiPath ensures a relative path doesn't escape wikiRoot.
func ValidateRelativeWikiPath(wikiRoot, relativePath string) error {
	if err := validateWikiPathInput(wikiRoot, relativePath); err != nil {
		return err
	}
	if err := validateWikiPathSegments(relativePath); err != nil {
		return err
	}

	return ensureWithinWikiRoot(wikiRoot, relativePath)
}

func validateWikiPathInput(wikiRoot, relativePath string) error {
	if wikiRoot == "" {
		return errors.New("wiki root is empty")
	}
	if relativePath == "" {
		return errors.New("relative path is empty")
	}
	if filepath.IsAbs(relativePath) {
		return fmt.Errorf("absolute path not allowed: %s", relativePath)
	}

	return nil
}

func validateWikiPathSegments(relativePath string) error {
	segments := strings.SplitSeq(relativePath, "/")
	for seg := range segments {
		if seg == "" || seg == "." || seg == ".." {
			return fmt.Errorf("invalid segment: %q", seg)
		}
		if strings.ContainsAny(seg, "\\\x00\n\r") {
			return fmt.Errorf("invalid characters in segment: %q", seg)
		}
	}

	return nil
}

func ensureWithinWikiRoot(wikiRoot, relativePath string) error {
	root := filepath.Clean(wikiRoot)
	resolved := filepath.Clean(filepath.Join(root, relativePath))
	rel, err := filepath.Rel(root, resolved)
	if err != nil {
		return fmt.Errorf("resolve relative path: %w", err)
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return fmt.Errorf("path traversal detected: %s escapes %s", relativePath, wikiRoot)
	}

	return nil
}

// ErrClassificationUnavailable is returned when AI classification is not available.
var ErrClassificationUnavailable = errors.New("classification unavailable")

// FormatTopicCandidatesGrouped formats topic candidates grouped by tag for progressive classification.
// Output is hierarchical:
//
//	### AI
//	  LLM: LLM, claude-code, model-routing
//	  agent: agent, agent-fwk, agent-memory
//	### algo
//	  algo: 算法思维, 动态规划
func FormatTopicCandidatesGrouped(candidates []ghindex.TopicCandidate) string {
	// Group by tag → type → topics.
	groups := make(map[string]map[string][]string)
	var tagOrder []string
	seenTag := make(map[string]bool)
	for _, c := range candidates {
		parts := strings.SplitN(c.Path, "/", 3)
		if len(parts) < 2 {
			continue
		}
		tag := parts[0]
		typ := parts[1]
		topic := ""
		if len(parts) > 2 {
			topic = parts[2]
		}
		if _, ok := groups[tag]; !ok {
			groups[tag] = make(map[string][]string)
			if !seenTag[tag] {
				seenTag[tag] = true
				tagOrder = append(tagOrder, tag)
			}
		}
		if topic != "" && topic != typ {
			groups[tag][typ] = append(groups[tag][typ], topic)
		}
	}

	var lines []string
	for _, tag := range tagOrder {
		lines = append(lines, fmt.Sprintf("### %s", tag))
		byType := groups[tag]
		var typeOrder []string
		for typ := range byType {
			typeOrder = append(typeOrder, typ)
		}
		sort.Strings(typeOrder)
		for _, typ := range typeOrder {
			topics := byType[typ]
			lines = append(lines, fmt.Sprintf("  %s: %s", typ, strings.Join(topics, ", ")))
		}
		lines = append(lines, "")
	}

	return strings.Join(lines, "\n")
}

// LoadClassificationCandidates loads topic candidates from remote gh.yml
// (when ghTopicsURL is set) or data/gh beside wikiRoot as fallback.
// Used by ccx session export for topic path validation.
func LoadClassificationCandidates(wikiRoot, ghTopicsURL string) []ghindex.TopicCandidate {
	remote, err := ghindex.RemoteTopicCatalog(
		ghindex.LocalGHConfig{WikiRoot: wikiRoot},
		ghTopicsURL,
	)
	if err != nil {
		slog.Warn("Topic catalog unavailable", "error", err)

		return nil
	}

	return remote
}
