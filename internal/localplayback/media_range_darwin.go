package localplayback

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
)

func strongETag(h http.Header) string {
	tags := h.Values("ETag")
	if len(tags) != 1 {
		return ""
	}
	tag := tags[0]
	if len(tag) < 3 || tag[0] != '"' || tag[len(tag)-1] != '"' {
		return ""
	}
	for _, c := range []byte(tag[1 : len(tag)-1]) {
		if c < 0x21 || c == '"' || c == 0x7f {
			return ""
		}
	}
	return tag
}

func identityMedia(r *http.Response, kind streamKind) bool {
	return !r.Uncompressed && len(r.Header.Values("Content-Encoding")) == 0 &&
		len(r.Header.Values("Content-Type")) == 1 && mediaKind(r.Header.Get("Content-Type")) == kind
}

func rangeTag(original *http.Response, kind streamKind) string {
	if original.StatusCode != http.StatusOK || original.ContentLength <= 0 || !identityMedia(original, kind) || original.Request == nil || original.Request.URL == nil || original.Request.URL.User != nil {
		return ""
	}
	ranges := original.Header.Values("Accept-Ranges")
	if len(ranges) != 1 || !strings.EqualFold(ranges[0], "bytes") {
		return ""
	}
	return strongETag(original.Header)
}

// Reuse only the final media URL. A redirect or a full response to
// If-Range is not evidence that the representations match.
func requestSuffix(probe context.Context, original *http.Response, offset int64, tag string, kind streamKind) *http.Response {
	req := original.Request.Clone(probe)
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
	req.Header.Set("If-Range", tag)
	req.Header.Set("Accept-Encoding", "identity")
	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

	partial, err := client.Do(req)
	if err != nil {
		return nil
	}
	if !matchesMediaRange(partial, offset, original.ContentLength, tag, kind) {
		partial.Body.Close()
		return nil
	}
	return partial
}

func matchesMediaRange(r *http.Response, offset, total int64, tag string, kind streamKind) bool {
	return tag != "" && offset > 0 && offset < total && r.StatusCode == http.StatusPartialContent && r.ContentLength == total-offset &&
		identityMedia(r, kind) && strongETag(r.Header) == tag && len(r.Header.Values("Content-Range")) == 1 &&
		r.Header.Get("Content-Range") == fmt.Sprintf("bytes %d-%d/%d", offset, total-1, total)
}

type replayBody struct {
	io.Reader
	io.Closer
}

// A successful probe owns the selected response body. A declined probe
// leaves the complete original bytes readable for normal preparation.
func primeRangedAudio(ctx context.Context, r *http.Response) (*audioStream, error) {
	switch mediaKind(r.Header.Get("Content-Type")) {
	case streamMP3:
		q, partial, err := primeMP3Range(ctx, r)
		if partial != nil {
			r.Body.Close()
			r.Body = partial.Body
		}
		return q, err
	case streamM4A:
		return primeTailMovie(ctx, r)
	default:
		return nil, nil
	}
}
