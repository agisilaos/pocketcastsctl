package localplayback

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"
)

const largeID3 = "ID3\x04\x00\x00\x00\x08\x00\x00"
const audioOffset = minID3Size + 10
const rangeStart = audioOffset - mp3Lookbehind

func TestMP3Offset(t *testing.T) {
	const total = audioOffset + 2*audioBlock
	for _, version := range []byte{3, 4} {
		b := []byte(largeID3)
		b[3] = version
		if mp3Offset(b, total) != audioOffset || mp3Offset(b, total-1) != 0 || mp3Offset(b[:9], total) != 0 {
			t.Fatal("wrong offset or insufficient data")
		}
	}
	for i, c := range []byte{'x', 'x', 'x', 2, 1, 0x10, 128, 7, 128, 128} {
		b := []byte(largeID3)
		b[i] = c
		if mp3Offset(b, 1<<30) != 0 {
			t.Errorf("accepted %x", b)
		}
	}
}

func TestMP3RangeFramePair(t *testing.T) {
	for _, tc := range []struct {
		header string
		size   int
	}{
		{"\xff\xfb\x90\xc4", 417}, {"\xff\xfb\x92\xc4", 418},
		{"\xff\xf3\x80\xc4", 208}, {"\xff\xe3\x80\xc4", 417},
	} {
		b := make([]byte, tc.size+4)
		copy(b, tc.header)
		copy(b[tc.size:], tc.header)
		if !mp3FramePair(b) || mp3FramePair(b[:len(b)-1]) {
			t.Fatalf("frame length %d", tc.size)
		}
		for _, i := range []int{3, tc.size + 3} {
			b[i] |= 2
			if mp3FramePair(b) {
				t.Error("accepted reserved emphasis")
			}
			b[i] &^= 2
		}
		b[tc.size+2] ^= 4
		if mp3FramePair(b) {
			t.Error("accepted inconsistent sample rates")
		}
	}
	for i := 0; i <= 255; i++ {
		if mp3FramePair([]byte{0xff, 0xfb, byte(i), 0}) {
			t.Error("single header accepted")
		}
	}
}

func TestMP3RangeIdentity(t *testing.T) {
	const tag = `"same"`
	for _, bad := range []string{"", `W/"weak"`, `"a", "b"`, "unquoted", `"a b"`} {
		h := make(http.Header)
		h.Set("ETag", bad)
		if strongETag(h) != "" {
			t.Errorf("accepted %q", bad)
		}
	}
	for _, change := range []func(*http.Response){
		func(r *http.Response) { r.StatusCode = 200 },
		func(r *http.Response) { r.ContentLength-- },
		func(r *http.Response) { r.Header.Set("Content-Range", "bytes 11-99/100") },
		func(r *http.Response) { r.Header.Add("Content-Range", "bytes 10-99/100") },
		func(r *http.Response) { r.Header.Set("ETag", `"other"`) },
		func(r *http.Response) { r.Header.Add("ETag", tag) },
		func(r *http.Response) { r.Header.Set("Content-Type", "audio/mp4") },
		func(r *http.Response) { r.Header.Set("Content-Encoding", "gzip") },
		func(r *http.Response) { r.Uncompressed = true },
	} {
		r := &http.Response{StatusCode: 206, ContentLength: 90, Header: make(http.Header)}
		r.Header.Set("Content-Type", "audio/mpeg")
		r.Header.Set("Content-Range", "bytes 10-99/100")
		r.Header.Set("ETag", tag)
		if !matchesMediaRange(r, 10, 100, tag, streamMP3) {
			t.Fatal("rejected exact range")
		}
		change(r)
		if matchesMediaRange(r, 10, 100, tag, streamMP3) {
			t.Errorf("accepted %+v", r)
		}
	}
}

func TestMP3RangeFallbackPreservesOriginal(t *testing.T) {
	t.Parallel()
	body := append([]byte(largeID3), make([]byte, minID3Size+3*audioBlock)...)
	copy(body[audioOffset:], "not an MP3")
	for _, mode := range []string{"weak", "unsupported", "ignored", "redirect", "changed", "truncated", "bad frames", "stalled"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			var calls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				w.Header().Set("Content-Type", "audio/mpeg")
				w.Header().Set("ETag", `"original"`)
				if r.URL.Path != "/media" {
					t.Error("followed redirect")
					w.WriteHeader(404)
					return
				}
				if r.Header.Get("Range") == "" {
					if mode != "unsupported" {
						w.Header().Set("Accept-Ranges", "bytes")
					}
					if mode == "weak" {
						w.Header().Set("ETag", `W/"original"`)
					}
					w.Header().Set("Content-Length", fmt.Sprint(len(body)))
					w.Write(body)
					return
				}
				if r.Header.Get("Range") != fmt.Sprintf("bytes=%d-", rangeStart) || r.Header.Get("If-Range") != `"original"` || r.Header.Get("Accept-Encoding") != "identity" || r.UserAgent() != "fixture" {
					t.Error("invalid range request")
				}
				switch mode {
				case "stalled":
					<-r.Context().Done()
					return
				case "ignored":
					w.Write([]byte("different"))
					return
				case "redirect":
					http.Redirect(w, r, "/other", 302)
					return
				case "changed":
					w.Header().Set("ETag", `"changed"`)
				}
				w.Header().Set("Content-Length", fmt.Sprint(len(body)-rangeStart))
				w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", rangeStart, len(body)-1, len(body)))
				w.WriteHeader(206)
				if mode != "truncated" {
					w.Write(body[rangeStart:])
				}
			}))
			defer srv.Close()
			ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
			defer cancel()
			p, err := prepareStream(ctx, srv.URL+"/media", runtimeOptions{cacheDir: t.TempDir(), userAgent: "fixture"}, "/usr/bin/afplay")
			if p.staged != nil {
				p.staged.abort()
				t.Fatal("played invalid audio")
			}
			if err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(p.cacheFile)
			want := int32(2)
			if mode == "weak" || mode == "unsupported" {
				want = 1
			}
			if err != nil || !bytes.Equal(got, body) || calls.Load() != want {
				t.Fatalf("requests=%d size=%d err=%v", calls.Load(), len(got), err)
			}
		})
	}
}

func TestMP3RangeHeaderRead(t *testing.T) {
	req, _ := http.NewRequest("GET", "http://example.invalid", nil)
	header := make(http.Header)
	header.Set("ETag", `"original"`)
	header.Set("Content-Type", "audio/mpeg")
	header.Set("Accept-Ranges", "bytes")
	transportErr := errors.New("bad checksum")
	for _, tc := range []struct {
		name   string
		reader io.Reader
		want   error
	}{
		{"truncated tag", bytes.NewBufferString(largeID3[:9]), io.ErrUnexpectedEOF},
		{"premature EOF", &failedMediaRead{largeID3, io.EOF}, io.ErrUnexpectedEOF},
		{"error with full header", &failedMediaRead{largeID3, transportErr}, transportErr},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := &http.Response{Request: req, StatusCode: 200, ContentLength: audioOffset + 2*audioBlock, Header: header, Body: io.NopCloser(tc.reader)}
			if _, _, err := primeMP3Range(t.Context(), r); !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
		})
	}
}

func TestMP3RangeCancellation(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cancel()
		<-r.Context().Done()
	}))
	defer srv.Close()
	req, _ := http.NewRequest("GET", srv.URL, nil)
	r := &http.Response{Request: req, StatusCode: 200, ContentLength: audioOffset + 2*audioBlock, Header: make(http.Header), Body: io.NopCloser(bytes.NewBufferString(largeID3))}
	r.Header.Set("ETag", `"original"`)
	r.Header.Set("Content-Type", "audio/mpeg")
	r.Header.Set("Accept-Ranges", "bytes")
	if _, _, err := primeMP3Range(ctx, r); !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v", err)
	}
}

func mp3FixtureFrames(t *testing.T) []byte {
	t.Helper()
	audio := readAudioFixture(t, "POCKETCASTS_LOCAL_AUDIO_FIXTURE")
	if len(audio) >= 10 && string(audio[:3]) == "ID3" {
		size := 0
		for _, b := range audio[6:10] {
			size = size*128 + int(b)
		}
		if size+10 > len(audio) {
			t.Fatal("truncated fixture tag")
		}
		audio = audio[size+10:]
	}
	if !mp3FramePair(audio) {
		t.Fatal("fixture must begin with consecutive MP3 frames after its ID3 header")
	}
	return audio
}

// Hold the original response after its header. Only the small lookbehind
// at the end of the artwork is available through the range.
func TestMP3RangeBeforeArtwork(t *testing.T) {
	audio := mp3FixtureFrames(t)
	var calls atomic.Int32
	total := audioOffset + len(audio)
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "audio/mpeg")
		w.Header().Set("Accept-Ranges", "bytes")
		w.Header().Set("ETag", `"audio"`)
		if r.Header.Get("Range") == "" {
			w.Header().Set("Content-Length", fmt.Sprint(total))
			io.WriteString(w, largeID3)
			w.(http.Flusher).Flush()
			select {
			case <-release:
			case <-r.Context().Done():
			}
			return
		}
		w.Header().Set("Content-Length", fmt.Sprint(total-rangeStart))
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", rangeStart, total-1, total))
		w.WriteHeader(206)
		w.Write(make([]byte, mp3Lookbehind))
		w.Write(audio)
	}))
	defer srv.Close()
	defer close(release)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	p, err := prepareStream(ctx, srv.URL, runtimeOptions{cacheDir: t.TempDir()}, "/usr/bin/afplay")
	if p.staged != nil {
		defer p.staged.abort()
	}
	if err != nil || p.staged == nil || calls.Load() != 2 {
		t.Fatalf("calls=%d staged=%t err=%v", calls.Load(), p.staged != nil, err)
	}
}

func TestMP3RangeRejectsOverstatedID3(t *testing.T) {
	for _, tc := range []struct {
		header string
		size   int
	}{
		{"\xff\xfb\x90\xc4", 417}, {"\xff\xfb\xea\xc4", 1441}, {"\xff\xe3\xea\xc4", 1441},
	} {
		tail := make([]byte, mp3Lookbehind)
		copy(tail[len(tail)-tc.size:], tc.header)
		r := &http.Response{Body: io.NopCloser(bytes.NewReader(tail)), ContentLength: 8192 + mp3Lookbehind}
		if skipTagTail(r) {
			t.Errorf("overlooked %d-byte frame", tc.size)
		}
	}
}

func TestMP3RangeRejectsPlayableSubstitution(t *testing.T) {
	audio := mp3FixtureFrames(t)
	original := append([]byte(largeID3), make([]byte, minID3Size+len(audio))...)
	for _, mode := range []string{"changed", "wrong offset", "duplicate tag", "earlier frame"} {
		t.Run(mode, func(t *testing.T) {
			var calls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				w.Header().Set("Content-Type", "audio/mpeg")
				w.Header().Set("ETag", `"audio"`)
				if r.Header.Get("Range") == "" {
					w.Header().Set("Accept-Ranges", "bytes")
					w.Header().Set("Content-Length", fmt.Sprint(len(original)))
					w.Write(original)
					return
				}
				start := rangeStart
				tail := make([]byte, mp3Lookbehind)
				switch mode {
				case "changed":
					w.Header().Set("ETag", `"changed"`)
				case "wrong offset":
					start++
				case "duplicate tag":
					w.Header().Add("ETag", `"audio"`)
				case "earlier frame":
					copy(tail[len(tail)-417:], "\xff\xfb\x90\xc4")
				}
				w.Header().Set("Content-Length", fmt.Sprint(len(original)-rangeStart))
				w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, len(original)-1, len(original)))
				w.WriteHeader(206)
				w.Write(tail)
				w.Write(audio)
			}))
			defer srv.Close()
			p, err := prepareStream(t.Context(), srv.URL, runtimeOptions{cacheDir: t.TempDir()}, "/usr/bin/afplay")
			if p.staged != nil {
				p.staged.abort()
				t.Fatal("staged substituted audio")
			}
			if err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(p.cacheFile)
			if err != nil || calls.Load() != 2 || !bytes.Equal(got, original) {
				t.Fatalf("calls=%d bytes=%d err=%v", calls.Load(), len(got), err)
			}
		})
	}
}
