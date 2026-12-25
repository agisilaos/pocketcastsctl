package localplayback

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

type fakeStateStore struct {
	mu       sync.Mutex
	result   loadResult
	loadErr  error
	saveErr  error
	clearErr error
	loads    int
	saves    int
	clears   int
}

func (store *fakeStateStore) Load() (loadResult, error) {
	store.mu.Lock()
	defer store.mu.Unlock()
	store.loads++
	return store.result, store.loadErr
}

func (store *fakeStateStore) Save(record stateRecord) error {
	store.mu.Lock()
	defer store.mu.Unlock()
	store.saves++
	if store.saveErr != nil {
		return store.saveErr
	}
	store.result = loadResult{kind: loadCurrent, record: record}
	return nil
}

func (store *fakeStateStore) Clear() error {
	store.mu.Lock()
	defer store.mu.Unlock()
	store.clears++
	if store.clearErr != nil {
		return store.clearErr
	}
	store.result = loadResult{kind: loadMissing}
	return nil
}

type fakeLock struct {
	mu       sync.Mutex
	acquires int
}

func (lock *fakeLock) Acquire(ctx context.Context) (func() error, error) {
	select {
	case <-ctx.Done():
		return nil, errors.Join(ErrLockTimeout, ctx.Err())
	default:
	}
	lock.mu.Lock()
	lock.acquires++
	lock.mu.Unlock()
	return func() error { return nil }, nil
}

type fakeProcessBackend struct {
	mu           sync.Mutex
	nextPID      int
	observations map[processIdentity]processObservation
	prepareErr   error
	launchErr    error
	inspectErr   error
	signalErrs   map[processSignal]error
	launchHook   func()
	signalHook   func(processSignal)
	cacheFile    string
	inspectCalls int
	launchCalls  int
	signals      []processSignal
}

func newFakeProcessBackend() *fakeProcessBackend {
	return &fakeProcessBackend{
		nextPID:      100,
		observations: make(map[processIdentity]processObservation),
	}
}

func (backend *fakeProcessBackend) Prepare(context.Context, StartRequest, runtimeOptions) (preparedPlayback, error) {
	if backend.prepareErr != nil {
		return preparedPlayback{}, backend.prepareErr
	}
	return preparedPlayback{
		executable:         "/fake/player",
		player:             "mpv",
		cacheFile:          backend.cacheFile,
		startOffsetApplied: true,
	}, nil
}

func (backend *fakeProcessBackend) Launch(preparedPlayback) (launchedPlayback, error) {
	backend.mu.Lock()
	defer backend.mu.Unlock()
	backend.launchCalls++
	if backend.launchErr != nil {
		return launchedPlayback{}, backend.launchErr
	}
	backend.nextPID++
	identity := processIdentity{PID: backend.nextPID, BirthUnixMicros: int64(backend.nextPID) * 1000}
	backend.observations[identity] = processObservation{Exists: true, Matches: true}
	if backend.launchHook != nil {
		backend.launchHook()
	}
	return launchedPlayback{identity: identity}, nil
}

func (backend *fakeProcessBackend) Inspect(identity processIdentity) (processObservation, error) {
	backend.mu.Lock()
	defer backend.mu.Unlock()
	backend.inspectCalls++
	if backend.inspectErr != nil {
		return processObservation{}, backend.inspectErr
	}
	return backend.observations[identity], nil
}

func (backend *fakeProcessBackend) streamPaused(_ string, id processIdentity) (bool, error) {
	obs, err := backend.Inspect(id)
	return obs.Paused, err
}

func (backend *fakeProcessBackend) Signal(identity processIdentity, signal processSignal) error {
	backend.mu.Lock()
	defer backend.mu.Unlock()
	observation := backend.observations[identity]
	if !observation.Exists {
		return errProcessGone
	}
	if !observation.Matches {
		return errIdentityMismatch
	}
	if err := backend.signalErrs[signal]; err != nil {
		return err
	}
	backend.signals = append(backend.signals, signal)
	switch signal {
	case signalPause:
		observation.Paused = true
	case signalResume:
		observation.Paused = false
	case signalTerminate, signalTerminateStream, signalKill:
		observation.Exists = false
		observation.Matches = false
	}
	backend.observations[identity] = observation
	if backend.signalHook != nil {
		backend.signalHook(signal)
	}
	return nil
}

func testStateRecord(identity processIdentity) stateRecord {
	return stateRecord{
		Version:     stateSchemaVersion,
		Process:     identity,
		Player:      "mpv",
		EpisodeUUID: "episode-1",
		Title:       "Episode One",
		LaunchedAt:  time.Unix(1_735_689_600, 0).UTC(),
	}
}

func newTestController(t *testing.T, store stateStore, processes processBackend, lock lifecycleLock) *Controller {
	t.Helper()
	return newController(Options{UserAgent: "test"}, controllerDependencies{
		store:     store,
		lock:      lock,
		processes: processes,
		now:       func() time.Time { return time.Unix(1_735_689_700, 0).UTC() },
		durations: controllerDurations{
			pollInterval:       100 * time.Microsecond,
			startStabilization: time.Millisecond,
			pauseResume:        5 * time.Millisecond,
			terminateGrace:     5 * time.Millisecond,
			killConfirmation:   5 * time.Millisecond,
		},
	}, t.TempDir())
}

func TestStartCommitsAfterCallerCancellationAndRollsBackSaveFailure(t *testing.T) {
	t.Run("commits after launch despite caller cancellation", func(t *testing.T) {
		store := &fakeStateStore{result: loadResult{kind: loadMissing}}
		processes := newFakeProcessBackend()
		ctx, cancel := context.WithCancel(context.Background())
		processes.launchHook = cancel
		controller := newTestController(t, store, processes, &fakeLock{})

		snapshot, err := controller.Start(ctx, StartRequest{URL: "https://example.test/audio", StartAt: 10})
		if err != nil {
			t.Fatalf("Start() error = %v", err)
		}
		if snapshot.Status != StatusPlaying || !snapshot.StartOffsetApplied {
			t.Fatalf("snapshot = %+v, want committed playing state", snapshot)
		}
		if store.saves != 1 {
			t.Fatalf("Save calls = %d, want 1", store.saves)
		}
	})

	t.Run("save failure stops launched process and removes cache", func(t *testing.T) {
		cacheDir := t.TempDir()
		cacheFile := filepath.Join(cacheDir, "pocketcastsctl-test.mp3")
		if err := os.WriteFile(cacheFile, []byte("audio"), 0o600); err != nil {
			t.Fatal(err)
		}
		store := &fakeStateStore{result: loadResult{kind: loadMissing}, saveErr: errors.New("disk full")}
		processes := newFakeProcessBackend()
		processes.cacheFile = cacheFile
		controller := newController(Options{}, controllerDependencies{
			store:     store,
			lock:      &fakeLock{},
			processes: processes,
			now:       time.Now,
			durations: controllerDurations{
				pollInterval:       100 * time.Microsecond,
				startStabilization: time.Millisecond,
				pauseResume:        time.Millisecond,
				terminateGrace:     time.Millisecond,
				killConfirmation:   time.Millisecond,
			},
		}, cacheDir)

		_, err := controller.Start(context.Background(), StartRequest{URL: "https://example.test/audio"})
		if err == nil || !errors.Is(err, store.saveErr) {
			t.Fatalf("Start() error = %v, want save error", err)
		}
		if len(processes.signals) == 0 || processes.signals[0] != signalTerminate {
			t.Fatalf("signals = %v, want rollback termination", processes.signals)
		}
		if _, err := os.Stat(cacheFile); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("cache file still exists, stat error = %v", err)
		}
	})

	t.Run("save and rollback failures are both reported", func(t *testing.T) {
		saveErr := errors.New("disk full")
		rollbackErr := errors.New("signal denied")
		store := &fakeStateStore{result: loadResult{kind: loadMissing}, saveErr: saveErr}
		processes := newFakeProcessBackend()
		processes.signalErrs = map[processSignal]error{signalTerminate: rollbackErr}
		controller := newTestController(t, store, processes, &fakeLock{})

		_, err := controller.Start(context.Background(), StartRequest{URL: "https://example.test/audio"})
		if !errors.Is(err, saveErr) || !errors.Is(err, rollbackErr) {
			t.Fatalf("Start() error = %v, want save and rollback failures", err)
		}
	})
}

func TestStartDoesNotLaunchAfterCancellationDuringReplacement(t *testing.T) {
	identity := processIdentity{PID: 42, BirthUnixMicros: 1000}
	store := &fakeStateStore{result: loadResult{kind: loadCurrent, record: testStateRecord(identity)}}
	processes := newFakeProcessBackend()
	processes.observations[identity] = processObservation{Exists: true, Matches: true}
	ctx, cancel := context.WithCancel(context.Background())
	processes.signalHook = func(signal processSignal) {
		if signal == signalTerminate {
			cancel()
		}
	}
	controller := newTestController(t, store, processes, &fakeLock{})

	_, err := controller.Start(ctx, StartRequest{URL: "https://example.test/replacement"})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Start() error = %v, want canceled", err)
	}
	if processes.launchCalls != 0 {
		t.Fatalf("Launch calls = %d, want 0", processes.launchCalls)
	}
	if store.saves != 0 {
		t.Fatalf("Save calls = %d, want 0", store.saves)
	}
}

type waitingLock struct{}

func (waitingLock) Acquire(ctx context.Context) (func() error, error) {
	<-ctx.Done()
	return nil, errors.Join(ErrLockTimeout, ctx.Err())
}

func TestStartUsesSeparateLockBudgetAfterPreparation(t *testing.T) {
	store := &fakeStateStore{result: loadResult{kind: loadMissing}}
	processes := newFakeProcessBackend()
	controller := newController(Options{}, controllerDependencies{
		store:     store,
		lock:      waitingLock{},
		processes: processes,
		now:       time.Now,
		durations: controllerDurations{
			lockWait:           10 * time.Millisecond,
			pollInterval:       time.Millisecond,
			startStabilization: time.Millisecond,
			pauseResume:        time.Millisecond,
			terminateGrace:     time.Millisecond,
			killConfirmation:   time.Millisecond,
		},
	}, t.TempDir())
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	started := time.Now()
	_, err := controller.Start(ctx, StartRequest{URL: "https://example.test/audio"})
	if !errors.Is(err, ErrLockTimeout) || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Start() error = %v, want lock deadline", err)
	}
	if elapsed := time.Since(started); elapsed > 250*time.Millisecond {
		t.Fatalf("Start() lock wait = %v, want independently bounded wait", elapsed)
	}
}

func TestSnapshotReconcilesStaleAndReusedPIDWithoutSignaling(t *testing.T) {
	identity := processIdentity{PID: 42, BirthUnixMicros: 1000}
	for _, test := range []struct {
		name        string
		observation processObservation
	}{
		{name: "dead", observation: processObservation{}},
		{name: "reused PID", observation: processObservation{Exists: true, Matches: false}},
	} {
		t.Run(test.name, func(t *testing.T) {
			store := &fakeStateStore{result: loadResult{kind: loadCurrent, record: testStateRecord(identity)}}
			processes := newFakeProcessBackend()
			processes.observations[identity] = test.observation
			controller := newTestController(t, store, processes, &fakeLock{})

			snapshot, err := controller.Snapshot(context.Background())
			if err != nil {
				t.Fatalf("Snapshot() error = %v", err)
			}
			if snapshot.Status != StatusStopped || store.clears != 1 {
				t.Fatalf("snapshot = %+v clears = %d, want stopped and cleared", snapshot, store.clears)
			}
			if len(processes.signals) != 0 {
				t.Fatalf("signals = %v, want none", processes.signals)
			}
		})
	}
}

func TestPauseResumeAndIdempotentStopUseObservedState(t *testing.T) {
	identity := processIdentity{PID: 42, BirthUnixMicros: 1000}
	store := &fakeStateStore{result: loadResult{kind: loadCurrent, record: testStateRecord(identity)}}
	processes := newFakeProcessBackend()
	processes.observations[identity] = processObservation{Exists: true, Matches: true}
	controller := newTestController(t, store, processes, &fakeLock{})

	paused, err := controller.Pause(context.Background())
	if err != nil || paused.Status != StatusPaused {
		t.Fatalf("Pause() = %+v, %v; want paused", paused, err)
	}
	pausedAgain, err := controller.Pause(context.Background())
	if err != nil || pausedAgain.Status != StatusPaused {
		t.Fatalf("second Pause() = %+v, %v; want paused", pausedAgain, err)
	}
	resumed, err := controller.Resume(context.Background())
	if err != nil || resumed.Status != StatusPlaying {
		t.Fatalf("Resume() = %+v, %v; want playing", resumed, err)
	}
	stopped, err := controller.Stop(context.Background())
	if err != nil || stopped.Status != StatusStopped {
		t.Fatalf("Stop() = %+v, %v; want stopped", stopped, err)
	}
	stoppedAgain, err := controller.Stop(context.Background())
	if err != nil || stoppedAgain.Status != StatusStopped {
		t.Fatalf("second Stop() = %+v, %v; want stopped", stoppedAgain, err)
	}
	if store.saves != 0 {
		t.Fatalf("pause/resume saved state %d times, want 0", store.saves)
	}
}

func TestLegacyAndMalformedStateAreInvalidatedWithWarnings(t *testing.T) {
	for _, test := range []struct {
		name        string
		kind        loadKind
		wantWarning string
	}{
		{name: "legacy", kind: loadLegacy, wantWarning: legacyStateWarning},
		{name: "malformed", kind: loadMalformed, wantWarning: malformedStateWarning},
	} {
		t.Run(test.name, func(t *testing.T) {
			store := &fakeStateStore{result: loadResult{kind: test.kind}}
			controller := newTestController(t, store, newFakeProcessBackend(), &fakeLock{})
			snapshot, err := controller.Snapshot(context.Background())
			if err != nil {
				t.Fatalf("Snapshot() error = %v", err)
			}
			if snapshot.Status != StatusStopped || len(snapshot.Warnings) != 1 || snapshot.Warnings[0] != test.wantWarning {
				t.Fatalf("snapshot = %+v", snapshot)
			}
			if store.clears != 1 {
				t.Fatalf("Clear calls = %d, want 1", store.clears)
			}
		})
	}
}

func TestDeadPlaybackRetriesSafeCacheCleanupWithoutDeletingForeignPath(t *testing.T) {
	identity := processIdentity{PID: 42, BirthUnixMicros: 1000}
	cacheDir := t.TempDir()
	foreignDir := t.TempDir()
	foreignPath := filepath.Join(foreignDir, "pocketcastsctl-foreign.mp3")
	if err := os.WriteFile(foreignPath, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	record := testStateRecord(identity)
	record.CacheFile = foreignPath
	store := &fakeStateStore{result: loadResult{kind: loadCurrent, record: record}}
	processes := newFakeProcessBackend()
	controller := newController(Options{}, controllerDependencies{
		store:     store,
		lock:      &fakeLock{},
		processes: processes,
		now:       time.Now,
		durations: defaultDurations(),
	}, cacheDir)

	snapshot, err := controller.Snapshot(context.Background())
	if err != nil || snapshot.Status != StatusStopped {
		t.Fatalf("Snapshot() = %+v, %v", snapshot, err)
	}
	if len(snapshot.Warnings) != 1 || store.clears != 0 {
		t.Fatalf("warnings=%v clears=%d, want retained cleanup warning", snapshot.Warnings, store.clears)
	}
	if _, err := os.Stat(foreignPath); err != nil {
		t.Fatalf("foreign cache path was removed: %v", err)
	}
}

func TestCacheCleanupRejectsSymlinkedCacheDirectory(t *testing.T) {
	realCache := t.TempDir()
	cacheLink := filepath.Join(t.TempDir(), "cache-link")
	if err := os.Symlink(realCache, cacheLink); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(cacheLink, "pocketcastsctl-owned.mp3")
	if err := os.WriteFile(path, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	controller := newController(Options{}, controllerDependencies{
		store:     &fakeStateStore{},
		lock:      &fakeLock{},
		processes: newFakeProcessBackend(),
		now:       time.Now,
		durations: defaultDurations(),
	}, cacheLink)

	if err := controller.removeOwnedCacheFile(path); err == nil {
		t.Fatal("removeOwnedCacheFile() accepted symlinked cache directory")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("file through symlink was removed: %v", err)
	}
}

func TestDeadPlaybackRetainsStateUntilCleanupCanFinish(t *testing.T) {
	identity := processIdentity{PID: 42, BirthUnixMicros: 1000}
	cacheDir := t.TempDir()
	cachePath := filepath.Join(cacheDir, "pocketcastsctl-owned.mp3")
	if err := os.WriteFile(cachePath, []byte("audio"), 0o600); err != nil {
		t.Fatal(err)
	}
	record := testStateRecord(identity)
	record.CacheFile = cachePath
	clearErr := errors.New("state directory is read-only")
	store := &fakeStateStore{result: loadResult{kind: loadCurrent, record: record}, clearErr: clearErr}
	controller := newController(Options{}, controllerDependencies{
		store:     store,
		lock:      &fakeLock{},
		processes: newFakeProcessBackend(),
		now:       time.Now,
		durations: defaultDurations(),
	}, cacheDir)

	first, err := controller.Snapshot(context.Background())
	if err != nil || first.Status != StatusStopped || len(first.Warnings) != 1 {
		t.Fatalf("first Snapshot() = %+v, %v", first, err)
	}
	store.mu.Lock()
	store.clearErr = nil
	store.mu.Unlock()
	second, err := controller.Snapshot(context.Background())
	if err != nil || second.Status != StatusStopped || len(second.Warnings) != 0 {
		t.Fatalf("second Snapshot() = %+v, %v", second, err)
	}
	if store.clears != 2 {
		t.Fatalf("Clear calls = %d, want cleanup retry", store.clears)
	}
	if _, err := os.Stat(cachePath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("owned cache file still exists: %v", err)
	}
}

func TestFutureStateErrorIsRetained(t *testing.T) {
	incompatible := errors.Join(ErrIncompatibleState, errors.New("schema version 2"))
	store := &fakeStateStore{loadErr: incompatible}
	controller := newTestController(t, store, newFakeProcessBackend(), &fakeLock{})
	snapshot, err := controller.Snapshot(context.Background())
	if snapshot.Status != StatusStopped || !errors.Is(err, ErrIncompatibleState) {
		t.Fatalf("Snapshot() = %+v, %v", snapshot, err)
	}
	if store.clears != 0 {
		t.Fatalf("Clear calls = %d, want future state retained", store.clears)
	}
}

func TestSnapshotHotPathLoadsAndInspectsOnceWithoutMutation(t *testing.T) {
	identity := processIdentity{PID: 42, BirthUnixMicros: 1000}
	store := &fakeStateStore{result: loadResult{kind: loadCurrent, record: testStateRecord(identity)}}
	processes := newFakeProcessBackend()
	processes.observations[identity] = processObservation{Exists: true, Matches: true}
	lock := &fakeLock{}
	controller := newTestController(t, store, processes, lock)

	snapshot, err := controller.Snapshot(context.Background())
	if err != nil || snapshot.Status != StatusPlaying {
		t.Fatalf("Snapshot() = %+v, %v", snapshot, err)
	}
	if store.loads != 1 || store.saves != 0 || store.clears != 0 || processes.inspectCalls != 1 || lock.acquires != 1 {
		t.Fatalf("loads=%d saves=%d clears=%d inspections=%d locks=%d", store.loads, store.saves, store.clears, processes.inspectCalls, lock.acquires)
	}
}

func TestSnapshotHotPathAllocationBudget(t *testing.T) {
	stoppedStore := &fakeStateStore{result: loadResult{kind: loadMissing}}
	stopped := newTestControllerForBenchmark(stoppedStore, newFakeProcessBackend())
	if allocations := testing.AllocsPerRun(100, func() {
		if _, err := stopped.Snapshot(context.Background()); err != nil {
			t.Fatal(err)
		}
	}); allocations > 0 {
		t.Fatalf("stopped Snapshot allocations = %.0f, want 0", allocations)
	}

	identity := processIdentity{PID: 42, BirthUnixMicros: 1000}
	activeStore := &fakeStateStore{result: loadResult{kind: loadCurrent, record: testStateRecord(identity)}}
	processes := newFakeProcessBackend()
	processes.observations[identity] = processObservation{Exists: true, Matches: true}
	active := newTestControllerForBenchmark(activeStore, processes)
	if allocations := testing.AllocsPerRun(100, func() {
		if _, err := active.Snapshot(context.Background()); err != nil {
			t.Fatal(err)
		}
	}); allocations > 1 {
		t.Fatalf("active Snapshot allocations = %.0f, want at most 1", allocations)
	}
}

func BenchmarkSnapshotStopped(benchmark *testing.B) {
	store := &fakeStateStore{result: loadResult{kind: loadMissing}}
	controller := newTestControllerForBenchmark(store, newFakeProcessBackend())
	benchmark.ReportAllocs()
	for range benchmark.N {
		if _, err := controller.Snapshot(context.Background()); err != nil {
			benchmark.Fatal(err)
		}
	}
}

func BenchmarkSnapshotActive(benchmark *testing.B) {
	identity := processIdentity{PID: 42, BirthUnixMicros: 1000}
	store := &fakeStateStore{result: loadResult{kind: loadCurrent, record: testStateRecord(identity)}}
	processes := newFakeProcessBackend()
	processes.observations[identity] = processObservation{Exists: true, Matches: true}
	controller := newTestControllerForBenchmark(store, processes)
	benchmark.ReportAllocs()
	for range benchmark.N {
		if _, err := controller.Snapshot(context.Background()); err != nil {
			benchmark.Fatal(err)
		}
	}
}

func newTestControllerForBenchmark(store stateStore, processes processBackend) *Controller {
	return newController(Options{}, controllerDependencies{
		store:     store,
		lock:      &fakeLock{},
		processes: processes,
		now:       time.Now,
		durations: defaultDurations(),
	}, os.TempDir())
}

type stagedFixture struct {
	*fakeProcessBackend
	commitErr       error
	validateErr     error
	commits, aborts int
}

func (s *stagedFixture) Prepare(context.Context, StartRequest, runtimeOptions) (preparedPlayback, error) {
	return preparedPlayback{player: "audioqueue", staged: s}, nil
}

func (s *stagedFixture) begin() (launchedPlayback, error) {
	return s.fakeProcessBackend.Launch(preparedPlayback{})
}
func (s *stagedFixture) Launch(p preparedPlayback) (launchedPlayback, error) { return p.staged.begin() }
func (s *stagedFixture) commit() error                                       { s.commits++; return s.commitErr }
func (s *stagedFixture) abort() error                                        { s.aborts++; return nil }

func TestStagedPlayerLifetime(t *testing.T) {
	for _, tc := range []struct {
		name            string
		commits, aborts int
	}{
		{"lock timeout", 0, 1}, {"save failure", 0, 1}, {"failed confirmation", 1, 1}, {"cancel after launch", 1, 0}, {"identity lost", 0, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := &fakeStateStore{result: loadResult{kind: loadMissing}}
			player := &stagedFixture{fakeProcessBackend: newFakeProcessBackend()}
			c := newTestController(t, store, player, &fakeLock{})
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			switch tc.name {
			case "lock timeout":
				c.lock = waitingLock{}
				c.durations.lockWait = time.Millisecond
			case "save failure":
				store.saveErr = errors.New("disk full")
			case "failed confirmation":
				player.commitErr = errors.New("broken pipe")
			case "cancel after launch":
				player.launchHook = cancel
			case "identity lost":
				player.launchHook = func() { clear(player.observations) }
			}
			_, err := c.Start(ctx, StartRequest{URL: "fixture"})
			if (err == nil) != (tc.aborts == 0) || player.commits != tc.commits || player.aborts != tc.aborts {
				t.Fatalf("commit=%d abort=%d err=%v", player.commits, player.aborts, err)
			}
			if (store.result.kind == loadCurrent) != (tc.aborts == 0) {
				t.Fatal("ownership disagrees with persisted state")
			}
		})
	}
}

func (s *stagedFixture) validate() error { return s.validateErr }

func TestLostStagedWorkerPreservesExistingPlayback(t *testing.T) {
	id := processIdentity{PID: 42, BirthUnixMicros: 100}
	store := &fakeStateStore{result: loadResult{kind: loadCurrent, record: testStateRecord(id)}}
	player := &stagedFixture{fakeProcessBackend: newFakeProcessBackend(), validateErr: ErrPostcondition}
	player.observations[id] = processObservation{Exists: true, Matches: true}
	c := newTestController(t, store, player, &fakeLock{})
	snap, err := c.Start(context.Background(), StartRequest{URL: "fixture"})
	if !errors.Is(err, ErrPostcondition) || len(player.signals) != 0 || player.aborts != 1 || snap.Status != StatusPlaying || store.result.record.Process != id {
		t.Fatalf("lost previous player: %+v %v signals=%v", snap, err, player.signals)
	}
}

type resumeFixture struct {
	*fakeProcessBackend
	probes, readyAt int
}

func (f *resumeFixture) streamRunning(string, processIdentity) (bool, error) {
	f.probes++
	return f.probes == f.readyAt, nil
}

func TestResumeRequiresAudioConfirmation(t *testing.T) {
	for _, ready := range []int{0, 3} {
		id := processIdentity{PID: 42, BirthUnixMicros: 100}
		r := testStateRecord(id)
		r.Version, r.Player = streamStateVersion, "audioqueue"
		store := &fakeStateStore{result: loadResult{kind: loadCurrent, record: r}}
		player := &resumeFixture{fakeProcessBackend: newFakeProcessBackend(), readyAt: ready}
		player.observations[id] = processObservation{Exists: true, Matches: true, Paused: true}
		c := newTestController(t, store, player, &fakeLock{})
		// Even a successful restart can exceed the process signal budget.
		c.durations.nativeAck = 100 * time.Millisecond
		c.durations.pauseResume = time.Nanosecond
		snap, err := c.Resume(context.Background())
		if ready == 0 {
			if !errors.Is(err, ErrPostcondition) || snap.Status == StatusPlaying {
				t.Fatal("unconfirmed resume succeeded")
			}
		} else if err != nil || snap.Status != StatusPlaying || player.probes != ready {
			t.Fatalf("resume: %v %v probes=%d", snap, err, player.probes)
		}
	}
}

func TestPausedStopRoutesByPlayer(t *testing.T) {
	for _, player := range []string{"mpv", "afplay", "audioqueue"} {
		t.Run(player, func(t *testing.T) {
			id := processIdentity{PID: 42, BirthUnixMicros: 100}
			r := testStateRecord(id)
			r.Player = player
			want := signalTerminate
			if player == "audioqueue" {
				r.Version = streamStateVersion
				want = signalTerminateStream
			}
			store := &fakeStateStore{result: loadResult{kind: loadCurrent, record: r}}
			processes := newFakeProcessBackend()
			processes.observations[id] = processObservation{Exists: true, Matches: true, Paused: true}
			c := newTestController(t, store, processes, &fakeLock{})
			for range 2 {
				if stopped, err := c.Stop(context.Background()); err != nil || stopped.Status != StatusStopped {
					t.Fatalf("stop: %+v %v", stopped, err)
				}
			}
			if len(processes.signals) != 1 || processes.signals[0] != want || store.clears != 1 {
				t.Fatalf("signals %v clears %d", processes.signals, store.clears)
			}
		})
	}
}

func TestPausedStreamReplacementRequiresConfirmedExit(t *testing.T) {
	id := processIdentity{PID: 42, BirthUnixMicros: 100}
	r := testStateRecord(id)
	r.Version, r.Player = streamStateVersion, "audioqueue"
	store := &fakeStateStore{result: loadResult{kind: loadCurrent, record: r}}
	processes := newFakeProcessBackend()
	paused := processObservation{Exists: true, Matches: true, Paused: true}
	processes.observations[id] = paused
	// Simulate signal delivery succeeding while the process remains live.
	processes.signalHook = func(processSignal) { processes.observations[id] = paused }
	c := newTestController(t, store, processes, &fakeLock{})
	if _, err := c.Start(context.Background(), StartRequest{URL: "fixture"}); !errors.Is(err, ErrPostcondition) {
		t.Fatalf("Start: %v", err)
	}
	if processes.launchCalls != 0 || store.clears != 0 || store.saves != 0 || store.result.record.Process != id {
		t.Fatal("unconfirmed exit allowed replacement or state cleanup")
	}
	if got := processes.signals; len(got) != 2 || got[0] != signalTerminateStream || got[1] != signalKill {
		t.Fatalf("signals: %v", got)
	}
}

func TestFailedStopPreservesPausedSnapshot(t *testing.T) {
	id := processIdentity{PID: 42, BirthUnixMicros: 100}
	r := testStateRecord(id)
	r.Version, r.Player = streamStateVersion, "audioqueue"
	store := &fakeStateStore{result: loadResult{kind: loadCurrent, record: r}}
	processes := newFakeProcessBackend()
	processes.observations[id] = processObservation{Exists: true, Matches: true, Paused: true}
	processes.signalErrs = map[processSignal]error{signalTerminateStream: os.ErrPermission, signalTerminate: os.ErrPermission}
	c := newTestController(t, store, processes, &fakeLock{})
	if snap, err := c.Stop(context.Background()); !errors.Is(err, os.ErrPermission) || snap.Status != StatusPaused || store.clears != 0 {
		t.Fatalf("stop: %+v %v, clears=%d", snap, err, store.clears)
	}
}

type pauseProbeBackend struct {
	*fakeProcessBackend
	probe func() (bool, error)
}

func (b pauseProbeBackend) streamPaused(string, processIdentity) (bool, error) { return b.probe() }

func TestStopChecksPauseAcknowledgement(t *testing.T) {
	for _, tc := range []struct {
		name              string
		probeErr, wantErr error
		cancel            bool
	}{
		{"older worker", nil, nil, false},
		{"inspection failed", os.ErrPermission, os.ErrPermission, false},
		{"canceled after inspection", nil, context.Canceled, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id := processIdentity{PID: 42, BirthUnixMicros: 100}
			record := testStateRecord(id)
			record.Version, record.Player = streamStateVersion, "audioqueue"
			store := &fakeStateStore{result: loadResult{kind: loadCurrent, record: record}}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			backend := pauseProbeBackend{newFakeProcessBackend(), func() (bool, error) {
				if tc.cancel {
					cancel()
					return true, nil
				}
				return false, tc.probeErr
			}}
			backend.observations[id] = processObservation{Exists: true, Matches: true, Paused: true}
			c := newTestController(t, store, backend, &fakeLock{})
			snap, err := c.Stop(ctx)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("stop: %v", err)
			}
			if tc.wantErr != nil {
				if len(backend.signals) != 0 || store.clears != 0 || snap.Status != StatusPaused {
					t.Fatalf("failed check: %+v signals=%v clears=%d", snap, backend.signals, store.clears)
				}
			} else if len(backend.signals) != 1 || backend.signals[0] != signalTerminate || snap.Status != StatusStopped {
				t.Fatalf("legacy stop: %+v signals=%v", snap, backend.signals)
			}
		})
	}
}
