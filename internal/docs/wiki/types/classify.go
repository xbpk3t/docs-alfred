package types

import (
	"reflect"
	"slices"
	"strings"
)

// RouteReason values explain why an item went to uncat.md (or related routes).
const (
	RouteReasonNeedsManualReview  = "needs_manual_review"
	RouteReasonNoTopicMatch       = "no_topic_match"
	RouteReasonInvalidTopicPath   = "invalid_topic_path"
	RouteReasonAIUnavailable      = "ai_classify_unavailable"
	RouteReasonCatalogUnavailable = "catalog_unavailable"
)

// ClassifyType represents the wiki entry type.
type ClassifyType string

const (
	TypeRepoEval ClassifyType = "review"
	TypeDeepDive ClassifyType = "research"
	TypeInbox    ClassifyType = "inbox"
	// OKF v0.1 curated types (used by wiki check / stats alongside the
	// pipeline types above). Single source of truth for the type set.
	TypeBlog   ClassifyType = "blog"
	TypeLog    ClassifyType = "log"
	TypeDigest ClassifyType = "digest"
)

// ArtifactDir is the sub-directory (within a topic) that holds pipeline
// artifact productions — transcript/ is the canonical case. Files under a
// <topic>/<ArtifactDir>/ subtree are produced content, not OKF wiki entries.
const ArtifactDir = "transcript"

// BlogArtifactDir is the sub-directory of a blog tree that holds build
// artifacts (public/redirects.json) rather than posts; files under it are
// skipped by the blog checker.
const BlogArtifactDir = "public"

// Fixed-name per-topic artifact files and the OKF type their frontmatter MUST
// carry. The workspace checker validates them against this table. The placement
// depth of each artifact is a checker-only concern (topicArtifacts in
// internal/docs/check), not part of this table.
const (
	SummaryFile = "summary.md"
	LogFile     = "log.md"
)

// ArtifactTypeFor returns the frontmatter type required by the given fixed-name
// per-topic artifact, or "" when the name has no binding. summary.md→digest and
// log.md→log are invariant regardless of the underlying entry: these files
// aggregate many entries, so their type reflects their role, not any single item.
func ArtifactTypeFor(base string) ClassifyType {
	switch base {
	case SummaryFile:
		return TypeDigest
	case LogFile:
		return TypeLog
	default:
		return ""
	}
}

// EntryTypes is the single source of truth for the frontmatter type values a
// wiki .md entry may carry (the OKF v0.1 set). Pipeline-only routing states
// such as TypeInbox are deliberately absent: they are never written as an
// entry's frontmatter. Consumers must use IsEntryType instead of keeping
// their own allowlist copy.
var EntryTypes = []ClassifyType{
	TypeRepoEval, TypeDeepDive,
	TypeBlog, TypeLog, TypeDigest,
}

// IsEntryType reports whether typ is a valid wiki entry frontmatter type.
func IsEntryType(typ string) bool {
	return slices.Contains(EntryTypes, ClassifyType(typ))
}

// ClassifyItem holds the full classification result for a URL. Timeline is
// the chat-mode markdown body; when set it replaces StructuredSummary.
type ClassifyItem struct {
	Summary           *StructuredSummary `json:"summary"`
	URL               string             `json:"url"`
	Title             string             `json:"title"`
	ContentType       string             `json:"contentType"`
	TopicPath         string             `json:"topicPath"`
	Type              ClassifyType       `json:"type"`
	Timeline          string             `json:"timeline,omitempty"`
	MetadataBlock     string             `json:"metadataBlock,omitempty"`
	SuggestedTopic    string             `json:"suggestedTopic,omitempty"`
	RouteReason       string             `json:"routeReason,omitempty"`
	TranscriptURL     string             `json:"transcriptUrl,omitempty"`
	Confidence        float64            `json:"confidence,omitempty"`
	NeedsManualReview bool               `json:"needsManualReview,omitempty"`
}

// ClassifyResult is the structured output from classifyItem. Timeline is the
// chat-mode markdown body; when set it replaces StructuredSummary.
type ClassifyResult struct {
	TopicPath         string             `json:"topicPath"`
	WikiType          ClassifyType       `json:"wikiType"`
	ContentType       string             `json:"contentType"`
	Summary           *StructuredSummary `json:"summary"`
	Timeline          string             `json:"timeline,omitempty"`
	MetadataBlock     string             `json:"metadataBlock,omitempty"`
	RejectReason      string             `json:"rejectReason,omitempty"`
	SuggestedTopic    string             `json:"suggestedTopic,omitempty"`
	RouteReason       string             `json:"routeReason,omitempty"`
	Confidence        float64            `json:"confidence,omitempty"`
	NeedsManualReview bool               `json:"needsManualReview,omitempty"`
}

// StructuredSummary holds the AI-generated summary broken into sections.
// Field order controls #### heading order in RenderStructuredSummary, and the
// json tags are the single source of truth for the heading set the audit
// checker allows (see audit.canonicalSectionHeadings).
type StructuredSummary struct {
	Overview         string   `json:"overview"                   validate:"required"`
	Detail           string   `json:"detail,omitempty"`
	WorthNoting      string   `json:"worthNoting,omitempty"`
	Verify           string   `json:"verify,omitempty"`
	KeyQuotes        []string `json:"keyQuotes,omitempty"`
	KeyPoints        []string `json:"keyPoints"                  validate:"required|min_len:1"`
	ActionableAdvice []string `json:"actionableAdvice,omitempty"`
}

// SummarySectionHeadings returns the #### heading names a StructuredSummary can
// render, in field order. The struct is the single source of truth for the
// section set — the renderer writes one heading per non-empty json-tagged
// field, so the audit checker derives its allowlist from here instead of
// keeping a second list that drifts.
func SummarySectionHeadings() []string {
	t := reflect.TypeOf(StructuredSummary{})
	out := make([]string, 0, t.NumField())
	for i := range t.NumField() {
		if name := JSONFieldName(t.Field(i).Tag); name != "" {
			out = append(out, name)
		}
	}

	return out
}

// JSONFieldName returns the name in a json struct tag, or "" when the tag is
// absent or explicitly skipped ("-"). It is the one definition of "struct tag →
// section name", shared by the summary renderer (which emits the heading) and
// SummarySectionHeadings (which allowlists it), so the two cannot disagree
// about what a field renders as.
func JSONFieldName(tag reflect.StructTag) string {
	name, _, _ := strings.Cut(tag.Get("json"), ",")
	if name == "-" {
		return ""
	}

	return name
}

// EntryMetadata holds additional metadata fields from AI classification.
type EntryMetadata struct {
	ContentType       string `json:"contentType"                 validate:"required|in:text,media,repo"`
	Quality           string `json:"quality,omitempty"           validate:"quality"`
	Author            string `json:"author,omitempty"`
	Uncertainties     string `json:"uncertainties,omitempty"`
	Duration          string `json:"duration,omitempty"          validate:"duration"`
	TranscriptQuality string `json:"transcriptQuality,omitempty" validate:"in:good,fair,poor"`
	Verdict           string `json:"verdict,omitempty"           validate:"in:watch,skip,try"`
	Language          string `json:"language,omitempty"`
	// [2026-07-21] Drop max_len:8 on tags: AI often returns >8 keywords; hard-failing
	// classification for that alone forced full retries and sank digest success rate.
	// Soft upper bound still lives in classify-json.txt prompt (3-8); only enforce min.
	Tags  []string `json:"tags,omitempty"              validate:"required|min_len:3"`
	Stars int      `json:"stars,omitempty"`
}
