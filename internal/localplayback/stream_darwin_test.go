package localplayback

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"testing/iotest"
	"time"
)

func TestMain(m *testing.M) {
	EnableWorker()
	os.Exit(m.Run())
}

func TestWorkerSupportBelongsToController(t *testing.T) {
	dir := t.TempDir()
	opts := Options{StatePath: filepath.Join(dir, "state.json"), CacheDir: dir}
	native := opts
	native.Worker = EnableWorker()
	withWorker, err := New(native)
	if err != nil {
		t.Fatal(err)
	}
	withoutWorker, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	if !withWorker.runtime.worker.Enabled() || withoutWorker.runtime.worker.Enabled() {
		t.Fatal("controller did not preserve its own worker support")
	}
}

func TestStreamPreparationRejectsIncompleteMedia(t *testing.T) {
	for _, tc := range []struct {
		name, kind string
		status     int
		size       string
	}{
		{"partial", "audio/mpeg", 206, "5"},
		{"truncated", "audio/mpeg", 200, "2000"},
		{"generic truncated", "application/octet-stream", 200, "2000"},
		{"truncated M4A", "audio/mp4", 200, "8192"},
		{"truncated ADTS", "audio/aac", 200, "8192"},
		{"interrupted chunked fallback", "application/octet-stream", 200, ""},
		{"empty", "audio/mpeg", 200, "0"},
		{"denied", "audio/mpeg", 403, "5"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", tc.kind)
				if tc.size == "" {
					// Force fallback, then break the response before the final chunk.
					w.Write([]byte(strings.Repeat("x", audioBlock+100)))
					w.(http.Flusher).Flush()
					panic(http.ErrAbortHandler)
				}
				w.Header().Set("Content-Length", tc.size)
				w.WriteHeader(tc.status)
				if tc.size != "0" {
					w.Write([]byte("audio"))
				}
			}))
			defer server.Close()
			dir := t.TempDir()
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			p, err := prepareStream(ctx, server.URL+"/secret", runtimeOptions{cacheDir: dir}, "/usr/bin/afplay")
			if p.staged != nil {
				p.staged.abort()
			}
			if err == nil || strings.Contains(err.Error(), "secret") {
				t.Error("expected sanitized media failure")
			}
			if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
				t.Error("incomplete media left a cache file")
			}
		})
	}
}

func TestStreamPreparationCancellation(t *testing.T) {
	started := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	go func() {
		select {
		case <-started:
			cancel()
		case <-ctx.Done():
		}
	}()
	_, err := prepareStream(ctx, server.URL, runtimeOptions{cacheDir: t.TempDir()}, "/usr/bin/afplay")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("prepare error %v", err)
	}
}

func TestStreamPreparationFallsBackWithoutRefetch(t *testing.T) {
	invalid := strings.Repeat("not an mp3", 3000)
	for _, tc := range []struct{ kind, body, ext string }{
		{"audio/x-m4a", invalid, ".m4a"}, {"audio/mpeg", invalid, ".mp3"},
		{"application/octet-stream", invalid, ".mp3"},
		{"application/octet-stream", "\xff\xfb\x90\xc4" + invalid, ".mp3"},
		{"application/octet-stream", "ID3\x04\x00\x00\x00\x00\x00\x00" + "\xff\xf1\x50\x80" + invalid, ".mp3"},
		{"binary/octet-stream", "ID3\x04\x00\x00\x00\x00\x00\x00" + invalid, ".mp3"},
		{"audio/octet-stream", "ID3", ".mp3"},
		{"audio/mp4", "\x00\x00\x00\x10ftypM4A \x00\x00\x00\x00" + invalid, ".m4a"},
		{"application/octet-stream", "\x00\x00\x00\x10ftypisom\x00\x00\x00\x00" + invalid, ".m4a"},
		{"audio/aac", "\xff\xf1\x50\x80\x15\x7f\xfc" + invalid, ".aac"},
		{"audio/aac", "\xff\xf1\x10\x80\x15\x7f\xfc" + invalid, ".aac"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if r.UserAgent() != "fixture" {
					t.Error("missing user agent")
				}
				w.Header().Set("Content-Type", tc.kind)
				w.Write([]byte(tc.body))
			}))
			defer server.Close()
			dir := t.TempDir()
			p, err := prepareStream(context.Background(), server.URL, runtimeOptions{cacheDir: dir, userAgent: "fixture"}, "/usr/bin/afplay")
			if err != nil {
				t.Fatal(err)
			}
			if p.staged != nil {
				p.staged.abort()
				t.Fatal("invalid stream activated")
			}
			server.Close()
			if calls.Load() != 1 || p.player != "afplay" || filepath.Dir(p.cacheFile) != dir || filepath.Ext(p.cacheFile) != tc.ext {
				t.Fatal("unexpected fallback")
			}
			data, err := os.ReadFile(p.cacheFile)
			if err != nil || string(data) != tc.body {
				t.Fatal("lost fallback bytes")
			}
		})
	}
}

func readAudioFixture(t *testing.T, key string) []byte {
	t.Helper()
	path := os.Getenv(key)
	if path == "" {
		t.Skipf("requires a four-second fixture in %s and an audio device", key)
	}
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return body
}

func TestNativeQueuePauseAndNaturalEnd(t *testing.T) {
	testNativePlayback(t, readAudioFixture(t, "POCKETCASTS_LOCAL_AUDIO_FIXTURE"), "audio/mpeg")
}

func testNativePlayback(t *testing.T, body []byte, kind string) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", kind)
		w.Write(body)
	}))
	defer server.Close()
	testNativePlaybackURL(t, server.URL)
}

func testNativePlaybackURL(t *testing.T, url string) {
	t.Helper()
	t.Setenv("PATH", "/usr/bin:/bin")
	dir := t.TempDir()
	c, err := New(Options{Worker: EnableWorker(), StatePath: filepath.Join(dir, "state.json"), CacheDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	defer c.Stop(context.Background())
	start, err := c.Start(ctx, StartRequest{URL: url + "/private"})
	if err != nil || start.Player != "audioqueue" {
		t.Fatalf("native player start: %v", err)
	}
	began := time.Now()
	data, err := os.ReadFile(filepath.Join(dir, "state.json"))
	if err != nil || strings.Contains(string(data), "private") || strings.Contains(string(data), "cache_file") {
		t.Fatal("invalid streaming state")
	}
	time.Sleep(500 * time.Millisecond)
	played := time.Since(began)
	paused, err := c.Pause(ctx)
	if err != nil || paused.Status != StatusPaused {
		t.Fatalf("pause: %v", err)
	}
	time.Sleep(2 * time.Second)
	resumed, err := c.Resume(ctx)
	if err != nil || resumed.Status != StatusPlaying {
		t.Fatalf("resume: %v", err)
	}
	playingSince := time.Now()
	for i := range 3 {
		played += time.Since(playingSince)
		if _, err := c.Pause(ctx); err != nil {
			t.Fatalf("rapid pause %d at %s: %v", i+1, time.Since(began), err)
		}
		if _, err := c.Resume(ctx); err != nil {
			t.Fatalf("rapid resume %d at %s: %v", i+1, time.Since(began), err)
		}
		playingSince = time.Now()
	}
	// Target 2.9 seconds of playback regardless of scheduling delays.
	time.Sleep(2900*time.Millisecond - played - time.Since(playingSince))
	if _, err := c.Pause(ctx); err != nil {
		t.Fatalf("late pause at %s: %v", time.Since(began), err)
	}
	time.Sleep(300 * time.Millisecond)
	if _, err := c.Resume(ctx); err != nil {
		t.Fatalf("late resume at %s: %v", time.Since(began), err)
	}
	for {
		snapshot, err := c.Snapshot(ctx)
		if err != nil {
			t.Fatalf("snapshot at %s: %v", time.Since(began), err)
		}
		if snapshot.Status == StatusStopped {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if elapsed := time.Since(began); elapsed < 5500*time.Millisecond || elapsed > 8*time.Second {
		t.Fatalf("duration including pause: %s", elapsed)
	}
}

func TestLockRefusesSymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "other")
	if err := os.WriteFile(target, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(target, 0644); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "state.lock")
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	unlock, err := defaultLifecycleLock(path).Acquire(context.Background())
	if err == nil {
		unlock()
		t.Fatal("followed a foreign lock symlink")
	}
	if info, err := os.Stat(target); err != nil || info.Mode().Perm() != 0644 {
		t.Fatal("changed lock target")
	}
}

func TestStreamStateIsolation(t *testing.T) {
	store := fileStateStore{path: filepath.Join(t.TempDir(), "state")}
	record := testStateRecord(processIdentity{PID: 123, BirthUnixMicros: 456})
	record.Version = streamStateVersion
	record.Player = "audioqueue"
	if err := store.Save(record); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.Load()
	if err != nil || loaded.kind != loadCurrent || loaded.record.Process != record.Process {
		t.Fatal("stream state did not round trip")
	}
	record.CacheFile = "pocketcastsctl-foreign"
	if err := store.Save(record); err == nil {
		t.Error("stream accepted cache ownership")
	}
	record.CacheFile = ""
	record.Version = stateSchemaVersion
	if err := store.Save(record); err == nil {
		t.Error("legacy schema accepted stream")
	}
}

func TestMPVStillUsesProgress(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "mpv"), []byte("#!/bin/sh\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	p, err := (darwinProcessBackend{}).Prepare(context.Background(), StartRequest{URL: "https://example.invalid", StartAt: 123}, runtimeOptions{})
	if err != nil || p.player != "mpv" || p.staged != nil || !p.startOffsetApplied || !strings.Contains(strings.Join(p.args, " "), "--start=123 -- https://example.invalid") {
		t.Fatal("mpv selection or offset changed")
	}
}

func TestNativeRejectsInvalidPacketRanges(t *testing.T) {
	for _, p := range []audioPacket{{offset: -1, size: 1}, {offset: 1 << 62, size: 1}, {offset: 1, size: 2}, {size: 0}} {
		var q audioStream
		b := [2]byte{}
		q.collect(0, 2, 1, &b[0], &p)
		if !q.invalid {
			t.Errorf("accepted %+v", p)
		}
	}
}

func TestPausedStreamCannotExpireWhileSuspended(t *testing.T) {
	var s audioStream
	ticks := make(chan time.Time)
	progress := make(chan struct{})
	quit := make(chan struct{})
	defer close(quit)
	expired := make(chan bool, 1)
	go func() { expired <- !s.watchProgress(ticks, progress, quit) }()
	s.paused.Store(true)
	send := func(n int) {
		t.Helper()
		for range n {
			select {
			case ticks <- time.Time{}:
			case <-expired:
				t.Fatal("premature timeout")
			}
		}
	}
	send(100)
	progress <- struct{}{}
	s.paused.Store(false)
	send(59)
	progress <- struct{}{}
	send(60)
	select {
	case ok := <-expired:
		if !ok {
			t.Fatal("stalled stream did not expire")
		}
	case <-time.After(time.Second):
		t.Fatal("missing timeout")
	}
}

func TestMislabeledM4AUsesPlayableExtension(t *testing.T) {
	const file = "\x00\x00\x00\x1cftypM4A \x00\x00\x02\x00M4A isomiso2"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "audio/mpeg")
		w.Write([]byte(file))
	}))
	defer server.Close()
	p, err := prepareStream(context.Background(), server.URL, runtimeOptions{cacheDir: t.TempDir()}, "/usr/bin/afplay")
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Ext(p.cacheFile) != ".m4a" {
		t.Fatal("M4A container would be opened as an MP3")
	}
	if data, err := os.ReadFile(p.cacheFile); err != nil || string(data) != file {
		t.Fatal("changed the prefix")
	}
}

func TestNativeRejectsOverlappingPackets(t *testing.T) {
	for _, desc := range [][2]audioPacket{
		{{size: 2}, {offset: 1, size: 1}}, {{offset: 1, size: 1}, {size: 1}},
	} {
		var q audioStream
		data := [2]byte{}
		q.collect(0, 2, 2, &data[0], &desc[0])
		if !q.invalid {
			t.Error("accepted overlapping or reversed packets")
		}
	}
}

func TestCacheRejectsSwappedDirectory(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "cache")
	target := t.TempDir()
	if err := ensureCache(root); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(root); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, root); err != nil {
		t.Fatal(err)
	}
	if _, err := cacheAudio(root, ".mp3", strings.NewReader("private")); err == nil {
		t.Fatal("followed symlink during cache write")
	}
}

func TestNativeBufferReturns(t *testing.T) {
	owned, foreign := &audioBuffer{}, &audioBuffer{}
	for _, tc := range []struct {
		name  string
		queue uintptr
		buf   *audioBuffer
	}{
		{"nil", 1, nil}, {"foreign", 1, foreign}, {"wrong queue", 2, owned}, {"duplicate", 1, owned},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := audioStream{queue: 1, free: make(chan *queueSlot, queueDepth), failed: make(chan struct{}, 1)}
			s.slots[0].buffer = owned
			s.slots[0].queued.Store(true)
			want := 0
			if tc.name == "duplicate" {
				s.recycle(0, 1, owned)
				if len(s.failed) != 0 || len(s.free) != 1 {
					t.Fatal("valid return failed")
				}
				want = 1
			}
			s.recycle(0, tc.queue, tc.buf)
			if len(s.failed) != 1 || len(s.free) != want {
				t.Fatal("invalid buffer recycled")
			}
		})
	}
}

func TestNativeResumeDuringDrain(t *testing.T) {
	for _, fail := range []bool{false, true} {
		state, err := os.CreateTemp(t.TempDir(), "state")
		if err != nil {
			t.Fatal(err)
		}
		defer state.Close()
		s := audioStream{phase: drainWaiting, api: &audioAPI{}}
		s.paused.Store(true)
		s.api.start = func(uintptr, uintptr) int32 { return 0 }
		probes := 0
		s.api.property = func(_ uintptr, _ uint32, running, size *uint32) int32 {
			probes++
			if !s.paused.Load() {
				t.Fatal("pause cleared before running")
			}
			if fail {
				return -1
			}
			if probes == 3 {
				*running = 1
			}
			return 0
		}
		if done, err := s.drainStep(); done || err != nil || probes != 0 {
			t.Fatal("paused drain advanced")
		}
		err = s.control(state, syscall.SIGCONT)
		if fail {
			if err == nil || !s.paused.Load() {
				t.Fatal("failed restart accepted")
			}
		} else if err != nil || s.paused.Load() || s.phase != drainIdle || probes != 3 {
			t.Fatalf("restart: %v probes=%d", err, probes)
		}
	}
}

func TestCommitRejectsMissingWorkerAcknowledgement(t *testing.T) {
	for _, reply := range []string{"", "S"} {
		cmd := exec.Command("/bin/sh", "-c", "dd bs=1 count=1 of=/dev/null 2>/dev/null; printf %s "+reply)
		in, err := cmd.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		out, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		p := stagedStream{cmd: cmd, input: in, output: out}
		if err := p.commit(); !errors.Is(err, ErrPostcondition) {
			t.Fatalf("commit reply %q: %v", reply, err)
		}
		if err := p.abort(); err != nil {
			t.Fatal(err)
		}
		if cmd.ProcessState == nil {
			t.Fatal("child was not reaped")
		}
	}
}

func TestGenericMP3StreamsBeforeEOF(t *testing.T) {
	testStreamBeforeEOF(t, readAudioFixture(t, "POCKETCASTS_LOCAL_AUDIO_FIXTURE"), "Application/Octet-Stream; charset=binary", "")
}

func testStreamBeforeEOF(t *testing.T, body []byte, kinds ...string) {
	t.Helper()
	for _, kind := range kinds {
		t.Run("type="+kind, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if kind == "" {
					w.Header()["Content-Type"] = nil
				} else {
					w.Header().Set("Content-Type", kind)
				}
				w.Write(body)
				w.(http.Flusher).Flush()
				// Withhold EOF until the worker has primed or timed out.
				select {
				case <-r.Context().Done():
				case <-ctx.Done():
				}
			}))
			defer server.Close()
			defer cancel()
			dir := t.TempDir()
			p, err := prepareStream(ctx, server.URL+"/opaque", runtimeOptions{cacheDir: dir}, "/usr/bin/afplay")
			if p.staged != nil {
				defer p.staged.abort()
			}
			if err != nil || p.staged == nil || p.player != "audioqueue" || p.cacheFile != "" {
				t.Fatalf("expected native preparation before EOF, got %q, %v", p.player, err)
			}
		})
	}
}

func TestPossibleMP3(t *testing.T) {
	for _, header := range []string{
		"ID3\x04\x00\x00\x00\x00\x00\x23",
		"\xff\xfb\x90\xc4", // MPEG-1
		"\xff\xf2\x80\x00", // MPEG-2 with CRC
		"\xff\xe3\x80\x00", // MPEG-2.5
	} {
		if !possibleMP3([]byte(header)) {
			t.Errorf("missed candidate %x", header)
		}
	}
	for _, header := range []string{
		"", "ID3", "ID3\x04\x00\x00\x00\x00\x80\x00", "ID3\xff\x00\x00\x00\x00\x00\x00",
		"\x00\x00\x00\x1cftypM4A ", "OggS", "RIFF", "\xff\xf1\x50\x80", // ADTS
		"\xff\xfb\x90", "\xff\xeb\x90\x00", "\xff\xfd\x90\x00", "\xff\xfb\xf0\x00", "\xff\xfb\x9c\x00",
	} {
		if possibleMP3([]byte(header)) {
			t.Errorf("unexpected candidate %x", header)
		}
	}
}

func TestMediaProbeReadBound(t *testing.T) {
	for _, tc := range []struct {
		kind string
		want int
	}{
		{"application/octet-stream", audioBlock}, {"", audioBlock},
		{"audio/mp4", audioBlock}, {"audio/aac", audioBlock}, {"text/html", 0},
	} {
		body := strings.NewReader(strings.Repeat("x", 3*audioBlock))
		resp := &http.Response{Header: make(http.Header), Body: io.NopCloser(body)}
		resp.Header.Set("Content-Type", tc.kind)
		var stream audioStream
		prefix, ready, err := stream.prime(resp)
		if err != nil || ready || stream.api != nil || len(prefix) != tc.want || body.Len() != 3*audioBlock-tc.want {
			t.Errorf("%q: prefix %d remaining %d ready %t err %v", tc.kind, len(prefix), body.Len(), ready, err)
		}
	}
}

// A transport can return bytes and a terminal error together, then EOF.
type failedMediaRead struct {
	data string
	err  error
}

func (r *failedMediaRead) Read(p []byte) (int, error) {
	if len(r.data) == 0 {
		return 0, io.EOF
	}
	n := copy(p, r.data)
	r.data = r.data[n:]
	if len(r.data) > 0 {
		return n, nil
	}
	return n, r.err
}

func TestProbePreservesTransportErrors(t *testing.T) {
	for _, tc := range []struct {
		name string
		size int
		err  error
	}{
		{"truncated chunk", 11, io.ErrUnexpectedEOF},
		{"truncated full block", audioBlock, io.ErrUnexpectedEOF},
		{"bad checksum", audioBlock, errors.New("bad checksum")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reader := &failedMediaRead{strings.Repeat("x", tc.size), tc.err}
			resp := &http.Response{ContentLength: -1, Body: io.NopCloser(reader)}
			var stream audioStream
			if prefix, ready, err := stream.prime(resp); !errors.Is(err, tc.err) || ready || len(prefix) != 0 {
				t.Fatalf("prefix %d ready %t err %v", len(prefix), ready, err)
			}
		})
	}
}

func TestProbeRejectsPrematureEOFWithDeclaredLength(t *testing.T) {
	reader := &failedMediaRead{strings.Repeat("x", audioBlock), io.EOF}
	resp := &http.Response{ContentLength: audioBlock + 1, Body: io.NopCloser(reader)}
	var stream audioStream
	if _, ready, err := stream.prime(resp); !errors.Is(err, io.ErrUnexpectedEOF) || ready {
		t.Fatalf("ready %t err %v", ready, err)
	}
}

func TestProbeReplaysFragmentedBody(t *testing.T) {
	for _, size := range []int{1, audioBlock - 1, audioBlock, audioBlock + 1, 3*audioBlock + 7} {
		data := strings.Repeat("x", size)
		body := io.NopCloser(iotest.OneByteReader(strings.NewReader(data)))
		resp := &http.Response{ContentLength: -1, Body: body}
		var stream audioStream
		prefix, ready, err := stream.prime(resp)
		tail, readErr := io.ReadAll(body)
		if ready || err != nil || readErr != nil || string(prefix)+string(tail) != data {
			t.Fatalf("size %d prefix %d tail %d ready %t err %v readErr %v", size, len(prefix), len(tail), ready, err, readErr)
		}
	}
}

func TestStreamDoesNotDrainAfterTruncation(t *testing.T) {
	for _, size := range []int{9, audioBlock} {
		var parsed bool
		stream := audioStream{api: &audioAPI{parse: func(uintptr, uint32, *byte, uint32) int32 {
			parsed = true
			return -1
		}}}
		err := stream.stream(&failedMediaRead{strings.Repeat("x", size), io.ErrUnexpectedEOF})
		if !errors.Is(err, io.ErrUnexpectedEOF) || parsed {
			t.Fatalf("size %d parsed %t err %v", size, parsed, err)
		}
	}
}

func TestNativeDrainNeedsConfirmedStop(t *testing.T) {
	s := audioStream{api: &audioAPI{
		stop:     func(uintptr, uint8) int32 { return 0 },
		property: func(uintptr, uint32, *uint32, *uint32) int32 { return -1 },
	}}
	if done, err := s.drainStep(); err == nil || done || s.phase != drainFailed {
		t.Fatalf("drainStep = %v, %v, want failed observation without completion", done, err)
	}
}

func TestNativeDrainFinishesOnce(t *testing.T) {
	stops, probes := 0, 0
	s := audioStream{api: &audioAPI{
		stop: func(uintptr, uint8) int32 { stops++; return 0 },
		property: func(_ uintptr, _ uint32, running, _ *uint32) int32 {
			probes++
			if probes == 1 {
				*running = 1
			}
			return 0
		},
	}}
	for _, want := range []drainPhase{drainWaiting, drainComplete, drainComplete} {
		done, err := s.drainStep()
		if err != nil || done != (want == drainComplete) || s.phase != want {
			t.Fatalf("drainStep = %v, %v, phase %d want %d", done, err, s.phase, want)
		}
	}
	if stops != 1 || probes != 2 {
		t.Fatalf("stops=%d probes=%d", stops, probes)
	}
}
