//go:build darwin

package localplayback

import (
	"context"
	"errors"
	"flag"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

const playbackHelperEnv = "POCKETCASTSCTL_LOCAL_PLAYBACK_HELPER"

type helperProcessBackend struct {
	darwinProcessBackend
	ignoreTermReady string
}

func (backend helperProcessBackend) Prepare(context.Context, StartRequest, Options) (preparedPlayback, error) {
	args := []string{"-test.run=^TestLocalPlaybackHelperProcess$"}
	if backend.ignoreTermReady != "" {
		args = append(args, "--", "ignore-term", backend.ignoreTermReady)
	}
	return preparedPlayback{
		executable: os.Args[0],
		args:       args,
		player:     "mpv",
	}, nil
}

func TestLocalPlaybackHelperProcess(t *testing.T) {
	if os.Getenv(playbackHelperEnv) != "1" {
		return
	}
	if args := flag.Args(); len(args) == 2 && args[0] == "ignore-term" {
		signal.Ignore(syscall.SIGTERM)
		if err := os.WriteFile(args[1], nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for {
		time.Sleep(time.Hour)
	}
}

func TestControllerWithDarwinHelperSurvivesStartAndControlsObservedState(t *testing.T) {
	t.Setenv(playbackHelperEnv, "1")
	statePath := filepath.Join(t.TempDir(), "state.json")
	cacheDir := t.TempDir()
	controller := newController(Options{CacheDir: cacheDir}, controllerDependencies{
		store:     fileStateStore{path: statePath},
		lock:      defaultLifecycleLock(statePath + ".lock"),
		processes: helperProcessBackend{},
		durations: controllerDurations{
			pollInterval:       time.Millisecond,
			startStabilization: 20 * time.Millisecond,
			pauseResume:        250 * time.Millisecond,
			terminateGrace:     250 * time.Millisecond,
			killConfirmation:   250 * time.Millisecond,
		},
	})

	ctx, cancel := context.WithCancel(context.Background())
	snapshot, err := controller.Start(ctx, StartRequest{URL: "helper://audio", Title: "Helper"})
	if err != nil {
		cancel()
		t.Fatalf("Start() error = %v", err)
	}
	cancel()
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), time.Second)
		defer cleanupCancel()
		_, _ = controller.Stop(cleanupCtx)
	})

	afterReturn, err := controller.Snapshot(context.Background())
	if err != nil || afterReturn.Status != StatusPlaying {
		t.Fatalf("Snapshot() after canceled caller = %+v, %v", afterReturn, err)
	}
	paused, err := controller.Pause(context.Background())
	if err != nil || paused.Status != StatusPaused {
		t.Fatalf("Pause() = %+v, %v", paused, err)
	}
	resumed, err := controller.Resume(context.Background())
	if err != nil || resumed.Status != StatusPlaying {
		t.Fatalf("Resume() = %+v, %v", resumed, err)
	}
	stopped, err := controller.Stop(context.Background())
	if err != nil || stopped.Status != StatusStopped {
		t.Fatalf("Stop() = %+v, %v", stopped, err)
	}

	loaded, err := (fileStateStore{path: statePath}).Load()
	if err != nil || loaded.kind != loadMissing {
		t.Fatalf("state after Stop() = %+v, %v; want missing", loaded, err)
	}
	if snapshot.Player != "mpv" {
		t.Fatalf("Start() player = %q, want helper's mpv marker", snapshot.Player)
	}
}

type terminationRecordingBackend struct {
	helperProcessBackend
	child   processIdentity
	signals []processSignal
}

func (b *terminationRecordingBackend) Launch(prepared preparedPlayback) (processIdentity, error) {
	id, err := b.helperProcessBackend.Launch(prepared)
	b.child = id
	return id, err
}

func (b *terminationRecordingBackend) sendSignal(auth signalAuthorization) error {
	if auth.identity != b.child {
		return errors.New("signal targets a different process than the test helper")
	}
	if err := b.helperProcessBackend.sendSignal(auth); err != nil {
		return err
	}
	b.signals = append(b.signals, auth.signal)
	return nil
}

func TestControllerForcesTerminationOfUnresponsiveDarwinHelper(t *testing.T) {
	t.Setenv(playbackHelperEnv, "1")
	dir := t.TempDir()
	statePath := filepath.Join(dir, "state.json")
	backend := &terminationRecordingBackend{
		helperProcessBackend: helperProcessBackend{ignoreTermReady: filepath.Join(dir, "ready")},
	}
	t.Cleanup(func() {
		if backend.child.valid() {
			if _, err := dispatchSignal(backend.helperProcessBackend, backend.child, signalKill); err != nil {
				t.Errorf("clean up test helper: %v", err)
			}
		}
	})
	controller := newController(Options{CacheDir: t.TempDir()}, controllerDependencies{
		store:     fileStateStore{path: statePath},
		lock:      defaultLifecycleLock(statePath + ".lock"),
		processes: backend,
		durations: controllerDurations{
			pollInterval:       time.Millisecond,
			startStabilization: 20 * time.Millisecond,
			pauseResume:        100 * time.Millisecond,
			terminateGrace:     20 * time.Millisecond,
			killConfirmation:   250 * time.Millisecond,
		},
	})

	if _, err := controller.Start(context.Background(), StartRequest{URL: "helper://audio"}); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	if err := waitForTestPath(backend.ignoreTermReady, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	stopped, err := controller.Stop(ctx)
	if err != nil || stopped.Status != StatusStopped {
		t.Fatalf("Stop() = %+v, %v", stopped, err)
	}
	if !slices.Equal(backend.signals, []processSignal{signalTerminate, signalKill}) {
		t.Errorf("signals = %v, want SIGTERM then SIGKILL", backend.signals)
	}
	if _, err := os.Stat(statePath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("state still exists after forced stop: %v", err)
	}
}

func TestDarwinProcessIdentityDetectsBirthMismatch(t *testing.T) {
	backend := darwinProcessBackend{}
	identity, err := inspectDarwinPID(os.Getpid())
	if err != nil {
		t.Fatalf("inspectDarwinPID() error = %v", err)
	}
	observation, err := backend.Inspect(identity)
	if err != nil || !observation.matches() {
		t.Fatalf("Inspect(valid) = %+v, %v", observation, err)
	}
	identity.BirthUnixMicros++
	observation, err = backend.Inspect(identity)
	if err != nil || observation != processReused {
		t.Fatalf("Inspect(reused PID) = %+v, %v", observation, err)
	}
	if dispatch, err := dispatchSignal(backend, identity, signalPause); err != nil || dispatch != dispatchReused {
		t.Fatalf("signal reused PID: dispatch=%v error=%v", dispatch, err)
	}
}

func TestDownloadAudioUsesPrivateOwnedFilesAndUserAgent(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if got := request.Header.Get("User-Agent"); got != "pocketcastsctl-test" {
			t.Errorf("User-Agent = %q, want pocketcastsctl-test", got)
		}
		writer.Header().Set("Content-Type", "audio/x-m4a")
		_, _ = writer.Write([]byte("audio"))
	}))
	defer server.Close()

	path, err := downloadAudio(context.Background(), server.URL, t.TempDir(), "pocketcastsctl-test")
	if err != nil {
		t.Fatalf("downloadAudio() error = %v", err)
	}
	if !strings.HasPrefix(filepath.Base(path), "pocketcastsctl-") || filepath.Ext(path) != ".m4a" {
		t.Fatalf("download path = %q", path)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "audio" {
		t.Fatalf("download data = %q, %v", data, err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("download mode = %v, want 0600", info.Mode())
	}
}

func TestDownloadAudioHidesPrivateURLs(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	server.Close()
	for _, url := range []string{server.URL + "/audio?token=DEMO_MARKER", "http://[invalid/audio?token=DEMO_MARKER"} {
		if _, err := downloadAudio(t.Context(), url, t.TempDir(), ""); err == nil || strings.Contains(err.Error(), "DEMO_MARKER") {
			t.Error("expected a download error without the private query")
		}
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := downloadAudio(ctx, server.URL, t.TempDir(), ""); !errors.Is(err, context.Canceled) {
		t.Error("expected cancellation to remain detectable")
	}
}

func TestDownloadAudioRejectsHTTPFailureWithoutLeavingCacheFile(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		http.Error(writer, "denied", http.StatusUnauthorized)
	}))
	defer server.Close()
	cacheDir := t.TempDir()

	_, err := downloadAudio(context.Background(), server.URL, cacheDir, "")
	if err == nil || !strings.Contains(err.Error(), "http 401") {
		t.Fatalf("downloadAudio() error = %v, want HTTP 401", err)
	}
	entries, readErr := os.ReadDir(cacheDir)
	if readErr != nil || len(entries) != 0 {
		t.Fatalf("cache entries = %v, %v", entries, readErr)
	}
}

func TestDownloadAudioRejectsSymlinkedCacheDirectory(t *testing.T) {
	realCacheDir := t.TempDir()
	cacheDir := filepath.Join(t.TempDir(), "cache")
	if err := os.Symlink(realCacheDir, cacheDir); err != nil {
		t.Fatal(err)
	}
	requested := false
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		requested = true
		_, _ = writer.Write([]byte("audio"))
	}))
	defer server.Close()

	_, err := downloadAudio(context.Background(), server.URL, cacheDir, "")
	if err == nil || !strings.Contains(err.Error(), "not a real directory") {
		t.Fatalf("downloadAudio() error = %v, want symlink rejection", err)
	}
	if requested {
		t.Fatal("downloadAudio() made an HTTP request before validating its cache directory")
	}
	entries, readErr := os.ReadDir(realCacheDir)
	if readErr != nil || len(entries) != 0 {
		t.Fatalf("real cache entries = %v, %v; want empty", entries, readErr)
	}
}

func BenchmarkSnapshotDarwinStopped(benchmark *testing.B) {
	statePath := filepath.Join(benchmark.TempDir(), "state.json")
	controller, err := New(Options{StatePath: statePath, CacheDir: benchmark.TempDir()})
	if err != nil {
		benchmark.Fatal(err)
	}
	benchmark.ReportAllocs()
	benchmark.ResetTimer()
	for range benchmark.N {
		if _, err := controller.Snapshot(context.Background()); err != nil {
			benchmark.Fatal(err)
		}
	}
}

func BenchmarkSnapshotDarwinActive(benchmark *testing.B) {
	statePath := filepath.Join(benchmark.TempDir(), "state.json")
	cacheDir := benchmark.TempDir()
	identity, err := inspectDarwinPID(os.Getpid())
	if err != nil {
		benchmark.Fatal(err)
	}
	if err := (fileStateStore{path: statePath}).Save(testStateRecord(identity)); err != nil {
		benchmark.Fatal(err)
	}
	controller, err := New(Options{StatePath: statePath, CacheDir: cacheDir})
	if err != nil {
		benchmark.Fatal(err)
	}
	benchmark.ReportAllocs()
	benchmark.ResetTimer()
	for range benchmark.N {
		if _, err := controller.Snapshot(context.Background()); err != nil {
			benchmark.Fatal(err)
		}
	}
}

// Exercise Darwin's stopped-process semantics without requiring an audio device.
// Leave the child unreaped until after Stop so PID reuse cannot mask a failure.
func TestStopSuspendedNativeWorker(t *testing.T) {
	if os.Getenv("POCKETCASTSCTL_TEST_SUSPENDED_WORKER") == "1" {
		// A Go signal handler cannot run while the worker is suspended.
		term := make(chan os.Signal, 1)
		signal.Notify(term, syscall.SIGTERM)
		var state *os.File
		for {
			f, err := openStreamState(os.Getenv("PAUSED_TEST_STATE"))
			if err == nil {
				state = f
				break
			}
			if !os.IsNotExist(err) {
				os.Exit(3)
			}
			time.Sleep(time.Millisecond)
		}
		defer state.Close()
		if err := setStreamLock(state, pausedByte, true); err != nil {
			os.Exit(4)
		}
		if err := syscall.Kill(os.Getpid(), syscall.SIGSTOP); err != nil {
			os.Exit(2)
		}
		<-term
		os.Exit(0)
	}
	childCtx, stopChild := context.WithTimeout(context.Background(), 15*time.Second)
	defer stopChild()
	child := exec.CommandContext(childCtx, os.Args[0], "-test.run=^TestStopSuspendedNativeWorker$")
	path := filepath.Join(t.TempDir(), "state.json")
	child.Env = append(os.Environ(), "POCKETCASTSCTL_TEST_SUSPENDED_WORKER=1", "PAUSED_TEST_STATE="+path)
	id := startTerminationChild(t, child)
	record := testStateRecord(id)
	record.Version, record.Player = streamStateVersion, "audioqueue"
	if err := (fileStateStore{path: path}).Save(record); err != nil {
		t.Fatal(err)
	}
	c, err := New(Options{StatePath: path, CacheDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if obs, err := c.waitForStatus(context.Background(), id, StatusPaused, 5*time.Second); err != nil || obs != processPaused {
		t.Fatalf("pause: %+v %v", obs, err)
	}
	foreign := id
	foreign.PID = os.Getpid()
	if held, err := (darwinProcessBackend{}).streamPaused(path, foreign); err != nil || held {
		t.Fatalf("accepted foreign lock: %v %v", held, err)
	}
	stale := id
	stale.BirthUnixMicros++
	if dispatch, err := dispatchSignal(c.processes, stale, signalTerminateStream); err != nil || dispatch != dispatchReused {
		t.Fatalf("signal with stale birth time: dispatch=%v error=%v", dispatch, err)
	}
	if obs, err := c.processes.Inspect(id); err != nil || obs != processPaused {
		t.Fatalf("stale signal affected child: %+v %v", obs, err)
	}
	// Require completion before the normal two-second grace period.
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	stopped, err := c.Stop(ctx)
	if err != nil || stopped.Status != StatusStopped {
		t.Fatalf("stop: %+v %v", stopped, err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("state after stop: %v", err)
	}
	if err := child.Wait(); err == nil || child.ProcessState.Sys().(syscall.WaitStatus).Signal() != syscall.SIGKILL {
		t.Fatalf("exit: %v", err)
	}
}

func TestRunningNativeWorkerGetsGracefulTermination(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	child := exec.CommandContext(ctx, "/bin/sleep", "30")
	id := startTerminationChild(t, child)
	if dispatch, err := dispatchSignal(darwinProcessBackend{}, id, signalTerminateStream); err != nil || dispatch != dispatchSent {
		t.Fatalf("signal running worker: dispatch=%v error=%v", dispatch, err)
	}
	if err := child.Wait(); err == nil || child.ProcessState.Sys().(syscall.WaitStatus).Signal() != syscall.SIGTERM {
		t.Fatalf("exit: %v", err)
	}
}

func startTerminationChild(t *testing.T, child *exec.Cmd) processIdentity {
	t.Helper()
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if child.ProcessState == nil {
			_ = child.Process.Kill()
			_ = child.Wait()
		}
	})
	id, err := inspectDarwinPID(child.Process.Pid)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestContinueRequiresSeekingBeforeFallback(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	request := StartRequest{URL: "https://example.invalid/audio", StartAt: 4250}
	prepare := func() (preparedPlayback, error) {
		return (darwinProcessBackend{}).Prepare(context.Background(), request, Options{})
	}
	if _, err := prepare(); !errors.Is(err, ErrResumeRequiresMPV) {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "afplay"), []byte("#!/bin/sh\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := prepare(); err == nil || !strings.Contains(err.Error(), "requires mpv") {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "mpv"), []byte("#!/bin/sh\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	p, err := prepare()
	if err != nil || !p.startOffsetApplied || p.player != "mpv" || !strings.Contains(strings.Join(p.args, " "), "--start=4250 -- https://example.invalid/audio") {
		t.Fatal(p, err)
	}
}

func TestPrepareUsesPerControllerPlayerLookup(t *testing.T) {
	newPlayer := func(lookup func(string) (string, error)) *Controller {
		t.Helper()
		dir := t.TempDir()
		c, err := New(Options{StatePath: filepath.Join(dir, "state.json"), CacheDir: dir, LookPath: lookup})
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	withMPV := newPlayer(func(name string) (string, error) {
		if name != "mpv" {
			t.Fatalf("unexpected lookup %q with mpv available", name)
		}
		return "/fixture/bin/mpv", nil
	})
	var missing []string
	withoutPlayers := newPlayer(func(name string) (string, error) {
		missing = append(missing, name)
		return "", exec.ErrNotFound
	})

	// Prepare both after construction to catch shared lookup state. A fixture
	// scheme cannot reach a media server even if a fallback is selected.
	request := StartRequest{URL: "fixture://audio"}
	prepared, err := withMPV.processes.Prepare(t.Context(), request, withMPV.runtime)
	if err != nil || prepared.player != "mpv" || prepared.executable != "/fixture/bin/mpv" {
		t.Errorf("mpv preparation: player=%q executable=%q err=%v", prepared.player, prepared.executable, err)
	}
	_, err = withoutPlayers.processes.Prepare(t.Context(), request, withoutPlayers.runtime)
	if err == nil || !strings.Contains(err.Error(), "no supported player") || strings.Join(missing, ",") != "mpv,afplay" {
		t.Errorf("missing players: lookups=%v err=%v", missing, err)
	}
}
