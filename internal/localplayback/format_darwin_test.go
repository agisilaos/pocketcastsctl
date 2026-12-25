package localplayback

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"testing"
	"unsafe"
)

func TestAACNativePlayback(t *testing.T) {
	for _, tc := range []struct{ key, kind string }{
		{"POCKETCASTS_LOCAL_M4A_FIXTURE", "audio/mp4"},
		{"POCKETCASTS_LOCAL_AAC_FIXTURE", "audio/aac"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			body := readAudioFixture(t, tc.key)
			testStreamBeforeEOF(t, body, tc.kind, "application/octet-stream", "")
			testNativePlayback(t, body, tc.kind)
		})
	}
}

func TestAACProbe(t *testing.T) {
	const mp4 = "\x00\x00\x00\x10ftypM4A \x00\x00\x00\x00"
	const adts = "\xff\xf1\x50\x80\x15\x7f\xfc"
	for _, tc := range []struct {
		kind, header string
		want         streamKind
	}{
		{"Audio/MP4; codecs=mp4a.40.2", mp4, streamM4A},
		{"audio/x-m4a", mp4, streamM4A}, {"application/octet-stream", mp4, streamM4A},
		{"audio/aac", adts, streamADTS}, {"", adts, streamADTS},
		{"audio/mp4", adts, streamUnknown}, {"audio/aac", mp4, streamUnknown},
		{"video/mp4", mp4, streamUnknown}, {"text/html", adts, streamUnknown},
		{"audio/mp4", mp4[:10], streamUnknown}, {"audio/mp4", "\xff\xff\xff\xff" + mp4[4:], streamUnknown},
		{"audio/aac", adts[:6], streamUnknown}, {"audio/aac", "\xff\xf1\x7c\x80\x15\x7f\xfc", streamUnknown},
		{"audio/aac", "\xff\xf1\x50\x80\x00\xff\xfc", streamUnknown},
		{"audio/aac", "\xff\xfb\x90\xc4xxx", streamUnknown},
	} {
		if got := mediaKind(tc.kind).probe([]byte(tc.header)); got != tc.want {
			t.Errorf("%q %x got %d want %d", tc.kind, tc.header, got, tc.want)
		}
	}
}

func TestAACFormatRequiresSupportedPackets(t *testing.T) {
	valid := audioFormat{id: audioCode("aac "), packetFrames: 1024, channels: 2, rate: 44100}
	for _, kind := range []streamKind{streamM4A, streamADTS} {
		if !kind.accepts(valid) || streamMP3.accepts(valid) {
			t.Fatal("wrong codec selection")
		}
		for _, change := range []func(*audioFormat){
			func(f *audioFormat) { f.id = audioCode("alac") },
			func(f *audioFormat) { f.id = audioCode(".mp3") },
			func(f *audioFormat) { f.packetFrames = 0 },
			func(f *audioFormat) { f.channels = 6 },
			func(f *audioFormat) { f.rate = 0 },
		} {
			f := valid
			change(&f)
			if kind.accepts(f) {
				t.Errorf("accepted %+v", f)
			}
		}
	}
}

func TestAACDecoderConfiguration(t *testing.T) {
	for _, tc := range []struct {
		container      string
		size, returned uint32
		setStatus      int32
		ok             bool
	}{
		{"m4af", 4, 4, 0, true}, {"mp4f", 4, 4, 0, true},
		{"adts", 4, 4, 0, false}, {"m4af", 0, 0, 0, false}, {"m4af", 65537, 65537, 0, false},
		{"m4af", 4, 3, 0, false}, {"m4af", 4, 5, 0, false}, {"m4af", 4, 4, -1, false},
	} {
		installed := false
		api := &audioAPI{
			info: func(_ uintptr, key uint32, n *uint32, _ *uint8) int32 {
				if key != audioCode("mgic") {
					t.Fatal("wrong cookie key")
				}
				*n = tc.size
				return 0
			},
			get: func(_ uintptr, key uint32, n *uint32, dst unsafe.Pointer) int32 {
				if key == audioCode("ffmt") {
					*(*uint32)(dst) = audioCode(tc.container)
					return 0
				}
				if key != audioCode("mgic") || *n != 4 {
					t.Fatal("unexpected cookie read")
				}
				copy(unsafe.Slice((*byte)(dst), 4), "data")
				*n = tc.returned
				return 0
			},
			set: func(_ uintptr, key uint32, b *byte, n uint32) int32 {
				if key != audioCode("aqmc") || n != 4 || string(unsafe.Slice(b, 4)) != "data" {
					t.Fatal("wrong cookie")
				}
				installed = true
				return tc.setStatus
			},
		}
		s := audioStream{api: api, kind: streamM4A}
		if err := s.configureAAC(); (err == nil) != tc.ok || installed != (tc.ok || tc.setStatus != 0) {
			t.Errorf("%+v installed %t err %v", tc, installed, err)
		}
	}
}

func TestCacheRejectsInterruptedHeader(t *testing.T) {
	dir := t.TempDir()
	if _, err := cacheAudio(dir, ".m4a", &failedMediaRead{"short", io.ErrUnexpectedEOF}); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("lost read error: %v", err)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
		t.Fatal("incomplete cache file")
	}
}

func TestM4ARejectsShortenedBodyBeforeHandoff(t *testing.T) {
	body := readAudioFixture(t, "POCKETCASTS_LOCAL_M4A_FIXTURE")
	if len(body) <= 2*audioBlock {
		t.Fatal("need more than two blocks")
	}
	body = body[:len(body)-1]
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "audio/mp4")
		w.Header().Set("Content-Length", strconv.Itoa(len(body)))
		w.Write(body)
	}))
	defer server.Close()
	dir := t.TempDir()
	p, err := prepareStream(context.Background(), server.URL, runtimeOptions{cacheDir: dir}, "/usr/bin/afplay")
	if p.staged != nil {
		p.staged.abort()
	}
	if err == nil || p.staged != nil || p.cacheFile != "" {
		t.Fatal("shortened media accepted for replacement")
	}
}

func TestM4AContainerBounds(t *testing.T) {
	prefix := []byte("padding!\x00\x00\x00\x18mdat")
	for _, tc := range []struct {
		offset, payload, packets uint64
		length                   int64
		want                     error
	}{
		{16, 16, 2, 32, nil}, {16, 16, 2, -1, nil}, {16, 16, 2, 31, io.ErrUnexpectedEOF},
		{16, 16, 2, 7, io.ErrUnexpectedEOF}, {16, 15, 2, 32, errAudio},
		{8, 16, 2, 32, errAudio}, {17, 16, 2, 32, errAudio}, {^uint64(0), 16, 2, 32, errAudio},
		{16, ^uint64(0), 2, 32, errAudio}, {16, 16, 0, 32, errAudio}, {16, 16, 17, 32, errAudio},
	} {
		s := audioStream{api: &audioAPI{get: func(_ uintptr, key uint32, n *uint32, dst unsafe.Pointer) int32 {
			if *n != 8 {
				t.Fatal("unexpected property size")
			}
			*(*uint64)(dst) = map[uint32]uint64{audioCode("doff"): tc.offset, audioCode("bcnt"): tc.payload, audioCode("pcnt"): tc.packets}[key]
			return 0
		}}}
		if err := s.checkM4A(prefix, tc.length); !errors.Is(err, tc.want) || (err == nil && s.expectedPackets != tc.packets) {
			t.Errorf("%+v got %v", tc, err)
		}
	}
}

func TestAACFrameBoundaries(t *testing.T) {
	// Two 10-byte frames. Every split must preserve the frame boundary.
	const frame = "\xff\xf1\x50\x80\x01\x5f\xfcabc"
	data := []byte(frame + frame)
	for split := 0; split <= len(data); split++ {
		var a adtsBoundary
		if !a.consume(data[:split]) || a.partial() != (split%len(frame) != 0) || !a.consume(data[split:]) || a.partial() {
			t.Fatalf("split %d", split)
		}
	}
	var a adtsBoundary
	if a.consume([]byte(frame + "invalid")) {
		t.Fatal("lost frame sync")
	}
}

func TestAACIncompleteEOFDoesNotDrain(t *testing.T) {
	for _, s := range []*audioStream{
		{kind: streamM4A, expectedPackets: 2, parsedPackets: 1},
		{kind: streamADTS, adts: adtsBoundary{used: 3}},
		{kind: streamADTS, adts: adtsBoundary{remaining: 1}},
	} {
		s.api = &audioAPI{parse: func(uintptr, uint32, *byte, uint32) int32 { return 0 }}
		if err := s.drain(); !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Fatalf("drain: %v", err)
		}
	}
}

func TestADTSHeaderAtHandoff(t *testing.T) {
	frame := func(size int, crc bool) []byte {
		data := make([]byte, size)
		copy(data, []byte{0xff, 0xf1, 0x50, byte(size >> 11), byte(size >> 3), byte(size << 5), 0xfc})
		if crc {
			data[1] = 0xf0
		}
		return data
	}
	for _, tc := range []struct {
		name           string
		split, left    int
		crc, wantReady bool
	}{
		{"three header bytes at EOF", 3, 0, false, false},
		{"no room for payload", 3, 4, false, false},
		{"CRC needs two extra bytes", 3, 5, true, false},
		{"one header byte", 1, 0, false, false},
		{"known frame length", 6, 4, false, false},
		{"complete frames", 0, 0, false, true},
		{"undersized tail", 0, 3, false, false},
		{"split with enough bytes", 3, 17, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := append(frame(audioBlock, false), frame(audioBlock-tc.split, false)...)
			data = append(data, frame(20, tc.crc)[:tc.split+tc.left]...)
			resp := &http.Response{Header: http.Header{"Content-Type": {"audio/aac"}}, ContentLength: int64(len(data)), Body: io.NopCloser(bytes.NewReader(data))}
			// Simulate a decoder ready to prime after two blocks. Only the
			// framing check can tell that the next packet cannot fit.
			s := audioStream{kind: streamADTS, parser: 1, api: &audioAPI{}}
			blocks := 0
			s.api.parse = func(uintptr, uint32, *byte, uint32) int32 {
				blocks++
				if blocks == 2 {
					s.queue = 1
				}
				return 0
			}
			s.api.prime = func(_ uintptr, _ uint32, n *uint32) int32 { *n = 1024; return 0 }
			_, ready, err := s.prime(resp)
			if ready != tc.wantReady || (ready && err != nil) || (!ready && !errors.Is(err, io.ErrUnexpectedEOF)) {
				t.Fatalf("ready %t err %v", ready, err)
			}
		})
	}
}
