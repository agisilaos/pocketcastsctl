package localplayback

import (
	"bytes"
	"context"
	"encoding/binary"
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

func words(v ...uint32) []byte {
	var b []byte
	for _, n := range v {
		b = binary.BigEndian.AppendUint32(b, n)
	}
	return b
}

func box(name string, parts ...[]byte) []byte {
	data := append(words(0), name...)
	for _, p := range parts {
		data = append(data, p...)
	}
	binary.BigEndian.PutUint32(data, uint32(len(data)))
	return data
}

// Structurally eligible layout with deliberately unusable codec data.
func tailFixture() ([]byte, int) {
	ftyp := box("ftyp", []byte("M4A "), words(0))
	mdat := box("mdat", bytes.Repeat([]byte{0x5a}, 65536))
	entry := make([]byte, 28)
	entry[7] = 1
	entry[17] = 2
	entry[19] = 16
	copy(entry[24:], words(44100<<16))
	sizes := words(0, 0, 64)
	for range 64 {
		sizes = append(sizes, words(1024)...)
	}
	stbl := box("stbl",
		box("stsd", words(0, 1), box("mp4a", entry, box("esds", []byte{0, 0, 0, 0, 3}))),
		box("stts", words(0, 1, 64, 1024)),
		box("sgpd", words(1<<24, 0x726f6c6c, 2, 1), []byte{255, 255}),
		box("sbgp", words(0, 0x726f6c6c, 1, 64, 1)),
		box("stsc", words(0, 1, 1, 64, 1)), box("stsz", sizes), box("stco", words(0, 1, 24)))
	info := box("minf", box("smhd", words(0, 0)), box("dinf", box("dref", words(0, 1), box("url ", words(1)))), stbl)
	header := make([]byte, 100)
	copy(header[12:], words(44100, 65536))
	track := make([]byte, 84)
	track[3] = 3
	copy(track[20:], words(65536))
	edits := box("edts", box("elst", words(0, 1, 65536, 0, 65536)))
	media := box("mdia", box("mdhd", header[:24]), box("hdlr", words(0, 0), []byte("soun"), make([]byte, 12)), info)
	movie := box("moov", box("mvhd", header), box("trak", box("tkhd", track), edits, media))
	return bytes.Join([][]byte{ftyp, mdat, movie}, nil), len(ftyp) + len(mdat)
}

func TestTailMovieLayout(t *testing.T) {
	data, end := tailFixture()
	pos, off := tailLayout(data[:audioBlock], int64(len(data)))
	if pos != 16 || off != int64(end) {
		t.Fatal(pos, off)
	}
	for _, n := range []int64{-1, 0, int64(end), int64(end + 7), int64(end + 1<<20 + 1), 1 << 32} {
		if _, off := tailLayout(data[:audioBlock], n); off != 0 {
			t.Errorf("accepted length %d", n)
		}
	}
	for _, typ := range []string{"moov", "moof", "wide", "free"} {
		b := bytes.Clone(data[:audioBlock])
		copy(b[20:], typ)
		if _, off := tailLayout(b, int64(len(data))); off != 0 {
			t.Errorf("accepted %s", typ)
		}
	}
	tail := data[end:]
	original := bytes.Clone(tail)
	moved, count := relocateMovie(tail, 24, 65536)
	if count != 64 || !bytes.Equal(original, tail) {
		t.Fatal("relocation mutated source or failed")
	}
	i := bytes.Index(original, []byte("stco")) + 12
	binary.BigEndian.PutUint32(original[i:], uint32(24+len(tail)))
	if !bytes.Equal(original, moved) {
		t.Fatal("unexpected changes outside chunk offset")
	}
	for i := range tail {
		if b, _ := relocateMovie(tail[:i], 24, 65536); b != nil {
			t.Fatalf("truncation at %d", i)
		}
	}
	for _, tc := range []struct {
		name  string
		delta int
		value uint32
	}{
		{"tkhd", 4, 0}, {"smhd", 4, 1}, {"esds", 4, 1}, {"mp4a", 20, 3<<16 | 16}, {"mvhd", 16, 0}, {"mdhd", 16, 48000}, {"mdhd", 20, 65535}, {"tkhd", 24, 65535},
		{"elst", 12, 0}, {"elst", 12, 65535}, {"elst", 16, 1}, {"sgpd", 18, 1 << 16}, {"sbgp", 16, 65}, {"mp4a", 28, 0},
		{"moov", -4, 1}, {"trak", -4, 0xffffffff}, {"mdia", -4, 0}, {"soun", 0, 0}, {"url ", 4, 0},
		{"mp4a", 0, 0}, {"stco", 8, 2}, {"stco", 12, 25}, {"stsc", 16, 1}, {"stts", 12, 63},
		{"stsz", 12, 0xffffffff}, {"stsz", 16, 0}, {"stsz", 16, 1023}, {"stsz", 16, 0xffffffff},
	} {
		b := bytes.Clone(tail)
		binary.BigEndian.PutUint32(b[bytes.Index(b, []byte(tc.name))+tc.delta:], tc.value)
		if moved, _ := relocateMovie(b, 24, 65536); moved != nil {
			t.Errorf("accepted %+v", tc)
		}
	}
	if b, _ := relocateMovie(append(bytes.Clone(tail), tail...), 24, 65536); b != nil {
		t.Fatal("duplicate moov")
	}
}

func TestMovieEndRequiresOriginalMetadata(t *testing.T) {
	for _, s := range []string{"abc", "ab", "abd", "abcd"} {
		r := &movieEnd{bytes.NewBufferString(s), []byte("abc")}
		b, err := io.ReadAll(r)
		if len(b) != 0 || (s == "abc") != (err == nil) {
			t.Fatal(s, err)
		}
	}
}

func tailServer(t *testing.T, data []byte, end int, mode string, calls *atomic.Int32) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "audio/mp4")
		w.Header().Set("Accept-Ranges", "bytes")
		w.Header().Set("ETag", `"original"`)
		if r.Header.Get("Range") == "" {
			if mode == "weak" {
				w.Header().Set("ETag", `W/"original"`)
			}
			w.Header().Set("Content-Length", fmt.Sprint(len(data)))
			if mode == "original truncated" {
				w.Write(data[:audioBlock+32])
				return
			}
			if mode == "hold" {
				w.Write(data[:32768])
				w.(http.Flusher).Flush()
				<-r.Context().Done()
				return
			}
			w.Write(data)
			return
		}
		if r.Header.Get("Range") != fmt.Sprintf("bytes=%d-", end) || r.Header.Get("If-Range") != `"original"` || r.Header.Get("Accept-Encoding") != "identity" {
			t.Error("wrong suffix request")
		}
		start := end
		switch mode {
		case "changed":
			w.Header().Set("ETag", `"other"`)
		case "wrong range":
			start++
		case "ignored":
			w.Write(data)
			return
		case "redirect":
			http.Redirect(w, r, "/other", 302)
			return
		case "stall":
			<-r.Context().Done()
			return
		}
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, len(data)-1, len(data)))
		w.Header().Set("Content-Length", fmt.Sprint(len(data)-end))
		switch mode {
		case "duplicate tag":
			w.Header().Add("ETag", `"original"`)
		case "duplicate range":
			w.Header().Add("Content-Range", w.Header().Get("Content-Range"))
		case "encoded":
			w.Header().Set("Content-Encoding", "gzip")
		case "other type":
			w.Header().Set("Content-Type", "audio/mpeg")
		}
		w.WriteHeader(206)
		if mode == "short" {
			w.Write(data[end : len(data)-1])
			return
		}
		w.Write(data[end:])
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestTailMovieExactFallback(t *testing.T) {
	t.Parallel()
	data, end := tailFixture()
	for _, mode := range []string{"weak", "changed", "wrong range", "ignored", "redirect", "short", "stall", "decoder rejection"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			var calls atomic.Int32
			srv := tailServer(t, data, end, mode, &calls)
			ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
			defer cancel()
			p, err := prepareStream(ctx, srv.URL, runtimeOptions{cacheDir: t.TempDir()}, "/usr/bin/afplay")
			if p.staged != nil {
				p.staged.abort()
				t.Fatal("invalid movie staged")
			}
			if err != nil {
				t.Fatal(err)
			}
			b, err := os.ReadFile(p.cacheFile)
			want := int32(2)
			if mode == "weak" {
				want = 1
			}
			if err != nil || !bytes.Equal(b, data) || calls.Load() != want {
				t.Fatalf("calls=%d bytes=%d err=%v", calls.Load(), len(b), err)
			}
		})
	}
}

func TestTailMovieRejectsTruncatedOriginal(t *testing.T) {
	data, end := tailFixture()
	var calls atomic.Int32
	srv := tailServer(t, data, end, "original truncated", &calls)
	dir := t.TempDir()
	p, err := prepareStream(t.Context(), srv.URL, runtimeOptions{cacheDir: dir}, "/usr/bin/afplay")
	if p.staged != nil {
		p.staged.abort()
		t.Fatal("staged truncated body")
	}
	if err == nil || calls.Load() != 2 {
		t.Fatalf("calls=%d err=%v", calls.Load(), err)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
		t.Fatal("left incomplete file")
	}
}

func TestTailMovieNative(t *testing.T) {
	data := readAudioFixture(t, "POCKETCASTS_LOCAL_TAIL_M4A_FIXTURE")
	pos, offset := tailLayout(data, int64(len(data)))
	end := int(offset)
	if len(data) < 65536 || end < 32768 {
		t.Fatal("expected a file of at least 64 KiB with a trailing moov")
	}
	t.Run("reject after read ahead", func(t *testing.T) {
		tail := data[end:]
		movie, count := relocateMovie(tail, uint32(pos+8), uint32(end-pos-8))
		if movie == nil {
			t.Fatal("expected supported layout")
		}
		source := bytes.NewReader(data[audioBlock:])
		r := &http.Response{ContentLength: int64(len(data)), StatusCode: 200, Header: make(http.Header)}
		r.Header.Set("Content-Type", "audio/mp4")
		// Force a packet-count disagreement after native preparation.
		q, err := primeRelocated(t.Context(), r, io.NopCloser(source), data[:audioBlock], pos, tail, movie, count+1)
		if q != nil {
			q.close()
			t.Fatal("accepted packet mismatch")
		}
		if err != nil || source.Len() >= len(data)-audioBlock {
			t.Fatalf("expected read ahead, err=%v", err)
		}
		got, err := io.ReadAll(r.Body)
		if err != nil || !bytes.Equal(got, data) {
			t.Fatal("read ahead changed fallback bytes", err)
		}
	})
	for _, mode := range []string{"hold", "duplicate tag", "duplicate range", "encoded", "other type", "redirect", "ignored", "changed", "wrong range", "short", "play"} {
		t.Run(mode, func(t *testing.T) {
			var calls atomic.Int32
			srv := tailServer(t, data, end, mode, &calls)
			if mode == "play" {
				testNativePlaybackURL(t, srv.URL)
			} else {
				ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
				defer cancel()
				p, err := prepareStream(ctx, srv.URL, runtimeOptions{cacheDir: t.TempDir()}, "/usr/bin/afplay")
				if p.staged != nil {
					defer p.staged.abort()
				}
				if err != nil || (p.staged != nil) != (mode == "hold") {
					t.Fatalf("staged=%v error=%v", p.staged != nil, err)
				}
				if p.staged == nil {
					b, err := os.ReadFile(p.cacheFile)
					if err != nil || !bytes.Equal(b, data) {
						t.Fatal("lost original")
					}
				}
			}
			if calls.Load() != 2 {
				t.Fatal(calls.Load())
			}
		})
	}
}

func TestMovieRangeCancellation(t *testing.T) {
	data, _ := tailFixture()
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { cancel(); <-r.Context().Done() }))
	defer srv.Close()
	req, _ := http.NewRequest("GET", srv.URL, nil)
	r := &http.Response{Request: req, Body: io.NopCloser(bytes.NewReader(data)), StatusCode: 200, ContentLength: int64(len(data)), Header: make(http.Header)}
	r.Header.Set("Accept-Ranges", "bytes")
	r.Header.Set("Content-Type", "audio/mp4")
	r.Header.Set("ETag", `"original"`)
	if _, err := primeTailMovie(ctx, r); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation lost: %v", err)
	}
}

func TestTailMovieBatchLimits(t *testing.T) {
	for _, tc := range []struct {
		name                string
		offset, first, ones uint32
		valid               bool
	}{
		{"dense", 0, 4096, 513, false}, {"packet boundary", 0, 4096, 512, true},
		{"oversize", 1, 8192, 1, false}, {"byte boundary", 1, 8191, 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			count := tc.ones + 1
			sizes := words(0, 0, count, tc.first)
			for range tc.ones {
				sizes = append(sizes, words(1)...)
			}
			tables := map[string][]byte{"stsz": sizes, "stsc": words(0, 1, 1, count, 1), "stts": words(0, 1, count, 1024)}
			if got := sampleCount(tables, tc.offset, tc.first+tc.ones); (got == count) != tc.valid {
				t.Fatalf("count=%d", got)
			}
		})
	}
}
