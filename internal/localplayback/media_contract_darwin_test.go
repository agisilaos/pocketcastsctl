package localplayback

import (
	"bytes"
	"io"
	"net/http"
	"net/url"
	"testing"
)

func TestParserHintsAndFormatBounds(t *testing.T) {
	for kind, want := range map[streamKind]uint32{
		streamMP3: audioCode("MPG3"), streamADTS: audioCode("adts"), streamM4A: 0, streamGeneric: 0,
	} {
		if hint := kind.hint(); hint != want {
			t.Errorf("stream %d: hint %x want %x", kind, hint, want)
		}
	}
	mp3 := audioFormat{id: audioCode(".mp3")}
	if !streamMP3.accepts(mp3) || streamUnknown.accepts(mp3) || streamGeneric.accepts(mp3) {
		t.Error("only an identified MP3 stream can accept MP3 packets")
	}
	for _, tc := range []struct {
		rate     float64
		channels uint32
		want     bool
	}{
		{8000, 1, true}, {96000, 2, true}, {7999, 1, false}, {96001, 2, false}, {44100, 0, false},
	} {
		format := audioFormat{id: audioCode("aac "), packetFrames: 1024, channels: tc.channels, rate: tc.rate}
		for _, kind := range []streamKind{streamADTS, streamM4A} {
			if kind.accepts(format) != tc.want {
				t.Errorf("stream %d: format %+v, want accepted=%t", kind, format, tc.want)
			}
		}
	}
}

func TestM4AShortFinalSample(t *testing.T) {
	for _, tc := range []struct {
		name  string
		count uint32
		table []byte
		want  bool
	}{
		{"minimum tail", 4, words(0, 2, 3, 1024, 1, 1), true},
		{"maximum tail", 4, words(0, 2, 3, 1024, 1, 1023), true},
		{"empty tail", 4, words(0, 2, 3, 1024, 1, 0), false},
		{"oversized tail", 4, words(0, 2, 3, 1024, 1, 1025), false},
		{"duplicate final samples", 4, words(0, 2, 2, 1024, 2, 512), false},
		{"missing leading samples", 1, words(0, 2, 0, 1024, 1, 512), false},
		{"wrong leading duration", 4, words(0, 2, 3, 960, 1, 512), false},
		{"count mismatch", 4, words(0, 2, 4, 1024, 1, 512), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if validSampleTimes(tc.table, tc.count) != tc.want {
				t.Fatalf("expected valid=%t", tc.want)
			}
		})
	}
}

func TestRangeProbeDeclinesUnusableOriginal(t *testing.T) {
	for label, change := range map[string]func(*http.Response){
		"partial original":     func(r *http.Response) { r.StatusCode = 206 },
		"unknown size":         func(r *http.Response) { r.ContentLength = -1 },
		"missing request":      func(r *http.Response) { r.Request = nil },
		"missing URL":          func(r *http.Response) { r.Request.URL = nil },
		"URL user info":        func(r *http.Response) { r.Request.URL.User = url.User("fixture") },
		"ambiguous media type": func(r *http.Response) { r.Header.Add("Content-Type", "audio/mp4") },
		"ambiguous ranges":     func(r *http.Response) { r.Header.Add("Accept-Ranges", "bytes") },
		"non-byte ranges":      func(r *http.Response) { r.Header.Set("Accept-Ranges", "items") },
	} {
		t.Run(label, func(t *testing.T) {
			req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://example.invalid/audio", nil)
			if err != nil {
				t.Fatal(err)
			}
			r := &http.Response{StatusCode: 200, ContentLength: 100, Request: req, Header: make(http.Header)}
			r.Header.Set("Content-Type", "audio/mpeg")
			r.Header.Set("ETag", `"original"`)
			r.Header.Set("Accept-Ranges", "Bytes")
			if rangeTag(r, streamMP3) != `"original"` {
				t.Fatal("valid original rejected")
			}
			change(r)
			if rangeTag(r, streamMP3) != "" {
				t.Error("invalid original allowed a suffix request")
			}
		})
	}
}

func TestDeclinedRangePreservesBody(t *testing.T) {
	for _, mime := range []string{"audio/mp4", "audio/mpeg", "audio/aac", "application/octet-stream"} {
		t.Run(mime, func(t *testing.T) {
			data := []byte("original bytes")
			r := &http.Response{Header: http.Header{"Content-Type": {mime}}, ContentLength: int64(len(data)), Body: io.NopCloser(bytes.NewReader(data))}
			defer r.Body.Close()
			stream, err := primeRangedAudio(t.Context(), r)
			if err != nil || stream != nil {
				t.Fatalf("expected fallback, got %v, %v", stream, err)
			}
			if got, err := io.ReadAll(r.Body); err != nil || !bytes.Equal(got, data) {
				t.Fatalf("remaining body %q, err=%v", got, err)
			}
		})
	}
}
