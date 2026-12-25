package wikiingest

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"
	"regexp"
	"strings"

	wikifetch "github.com/xbpk3t/docs-alfred/internal/docs/wiki/fetch"
	wikitypes "github.com/xbpk3t/docs-alfred/internal/docs/wiki/types"
	"github.com/xbpk3t/docs-alfred/pkg/litter"
	"github.com/xbpk3t/docs-alfred/pkg/opencli"
)

// mediaStore is the R2 surface the digest needs: upload transcripts and read
// the rss2nl trns index. *litter.R2 implements it; tests fake it.
type mediaStore interface {
	Upload(ctx context.Context, filename, content string) (*litter.Result, error)
	Delete(ctx context.Context, key string) error
	ListKeys(ctx context.Context, prefix string) ([]string, error)
	GetObject(ctx context.Context, key string) ([]byte, error)
}

// transcriptSectionMarker aliases the wikitypes marker so both the driver that
// writes the section and the ingest that extracts it share one spelling.
const transcriptSectionMarker = wikitypes.TranscriptSectionMarker

// maybeUploadTranscript uploads the fetched transcript (media or AI chat) to R2
// and returns its public URL. Returns "" when R2 is not configured, the content
// carries no transcript, or the upload fails — the entry still writes without
// the Transcript link, and the failure reason lands in the log.
func maybeUploadTranscript(
	ctx context.Context,
	deps *dependencies,
	urlStr string,
	fetchResult *wikitypes.ContentFetchResult,
) string {
	if deps.r2 == nil || fetchResult == nil {
		return ""
	}
	transcript := extractTranscript(urlStr, fetchResult)
	if transcript == "" {
		return ""
	}

	result, err := deps.r2.Upload(ctx, transcriptObjectKey(urlStr), transcriptDocument(fetchResult.Title, urlStr, transcript))
	if err != nil {
		slog.Warn("wiki digest: transcript upload failed", "url", urlStr, "error", err)

		return ""
	}
	slog.Info("wiki digest: transcript uploaded", "url", urlStr, "transcript", result.URL)

	return result.URL
}

// extractTranscript pulls the transcript text out of a fetch result: video
// bodies carry it under the 字幕内容 section, audio bodies are the transcript
// itself, and AI-chat bodies are already the complete rendered conversation.
// Other text content yields "".
func extractTranscript(urlStr string, fetchResult *wikitypes.ContentFetchResult) string {
	body := fetchResult.Body
	if isAIChatURL(urlStr) {
		return strings.TrimSpace(body)
	}
	switch wikifetch.DetectContentType(urlStr) {
	case wikitypes.ContentVideo:
		idx := strings.Index(body, transcriptSectionMarker)
		if idx < 0 {
			return ""
		}

		return strings.TrimSpace(strings.TrimPrefix(body[idx:], transcriptSectionMarker))
	case wikitypes.ContentAudio:
		return strings.TrimSpace(body)
	default:
		return ""
	}
}

// isAIChatURL reports whether the URL routes to an AI chat conversation
// adapter. Transcript archival keeps the full conversation for these URLs even
// though the digest timeline is a condensed view.
func isAIChatURL(urlStr string) bool {
	adapter, _ := opencli.CommandForURL(urlStr)
	switch adapter {
	case opencli.AdapterChatGPT, opencli.AdapterGrok, opencli.AdapterDeepseek:
		return true
	default:
		return false
	}
}

// transcriptDocument wraps a transcript into a self-contained markdown file
// with its source link.
func transcriptDocument(title, urlStr, transcript string) string {
	var b strings.Builder
	if t := strings.TrimSpace(title); t != "" {
		fmt.Fprintf(&b, "# %s\n\n", t)
	}
	fmt.Fprintf(&b, "Source: %s\n\n%s\n", urlStr, transcript)

	return b.String()
}

var bvIDRe = regexp.MustCompile(`BV[0-9A-Za-z]{10}`)

// transcriptObjectKey names the uploaded transcript: bilibili videos use the
// stable BV id, everything else a short hash of the episode URL.
func transcriptObjectKey(urlStr string) string {
	if bv := bvIDRe.FindString(urlStr); bv != "" {
		return "transcript-" + bv + ".md"
	}
	sum := sha256.Sum256([]byte(urlStr))

	return "transcript-" + hex.EncodeToString(sum[:8]) + ".md"
}
