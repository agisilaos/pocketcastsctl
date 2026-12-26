package localplayback

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	legacyStateWarning    = "discarded legacy local playback state; a previously started player may still be running"
	malformedStateWarning = "discarded malformed local playback state; a previously started player may still be running"
)

// Controller is the sole owner of managed local-playback lifecycle operations.
type Controller struct {
	store     stateStore
	lock      lifecycleLock
	processes processBackend
	runtime   runtimeOptions
	now       func() time.Time
	durations controllerDurations
}

type controllerDependencies struct {
	store     stateStore
	lock      lifecycleLock
	processes processBackend
	now       func() time.Time
	durations controllerDurations
}

// New creates a local-playback lifecycle controller.
func New(options Options) (*Controller, error) {
	statePath := strings.TrimSpace(options.StatePath)
	if statePath == "" {
		return nil, errors.New("missing local playback state path")
	}
	cacheDir := strings.TrimSpace(options.CacheDir)
	if cacheDir == "" {
		var err error
		cacheDir, err = defaultCacheDir()
		if err != nil {
			return nil, err
		}
	}
	return newController(options, controllerDependencies{
		store:     fileStateStore{path: statePath},
		lock:      defaultLifecycleLock(statePath + ".lock"),
		processes: defaultProcessBackend(),
		now:       time.Now,
		durations: defaultDurations(),
	}, cacheDir), nil
}

func newController(options Options, dependencies controllerDependencies, cacheDir string) *Controller {
	durations := dependencies.durations
	if durations.pollInterval <= 0 {
		durations = defaultDurations()
	}
	if durations.nativeAck <= 0 {
		durations.nativeAck = nativeAckTimeout
	}
	if durations.lockWait <= 0 {
		durations.lockWait = defaultDurations().lockWait
	}
	return &Controller{
		store:     dependencies.store,
		lock:      dependencies.lock,
		processes: dependencies.processes,
		runtime: runtimeOptions{
			lookPath:  options.LookPath,
			worker:    options.Worker,
			statePath: strings.TrimSpace(options.StatePath),
			cacheDir:  cacheDir,
			userAgent: strings.TrimSpace(options.UserAgent),
		},
		now:       dependencies.now,
		durations: durations,
	}
}

// Snapshot observes playback and reconciles state that is definitively stale.
func (controller *Controller) Snapshot(ctx context.Context) (Snapshot, error) {
	return controller.withLock(ctx, func() (Snapshot, error) {
		observation, err := controller.observeLocked()
		return observation.snapshot, err
	})
}

// Preparing a worker or cached file gives Start cleanup responsibility.
// A launched worker must be committed or aborted under the lifecycle lock.
type handoffState uint8

const (
	handoffPending handoffState = iota
	handoffCommitted
	handoffAborted
)

// Start prepares audio, replaces existing playback, and commits the new player.
// The caller context applies until launch, with pre-launch lifecycle work capped
// at five seconds after preparation. Once launched, the child is committed or
// rolled back independently of caller cancellation.
func (controller *Controller) Start(ctx context.Context, request StartRequest) (snapshot Snapshot, err error) {
	if err := ctx.Err(); err != nil {
		return Snapshot{Status: StatusStopped}, err
	}
	prepared, err := controller.processes.Prepare(ctx, request, controller.runtime)
	if err != nil {
		return Snapshot{Status: StatusStopped}, err
	}
	handoff := handoffPending
	defer func() {
		if handoff == handoffCommitted {
			return
		}
		// Aborting under the lock disposes only the worker. The prepared
		// cache remains ours until the handoff commits.
		if handoff == handoffPending && prepared.staged != nil {
			err = errors.Join(err, prepared.staged.abort())
		}
		if prepared.cacheFile != "" {
			if cleanupErr := controller.removeOwnedCacheFile(prepared.cacheFile); cleanupErr != nil {
				err = errors.Join(err, fmt.Errorf("clean prepared local playback cache: %w", cleanupErr))
			}
		}
	}()
	if err := ctx.Err(); err != nil {
		return Snapshot{Status: StatusStopped}, err
	}
	lifecycle, cancel := context.WithTimeout(ctx, controller.durations.lockWait)
	defer cancel()
	return controller.withLock(lifecycle, func() (Snapshot, error) {
		previous, err := controller.replaceLocked(lifecycle, prepared.staged)
		if err != nil {
			return previous, err
		}
		if err := lifecycle.Err(); err != nil {
			return previous, err
		}
		started, err := controller.launchLocked(request, prepared, previous.Warnings)
		if err == nil {
			handoff = handoffCommitted
		} else if prepared.staged != nil {
			// Reap under the writer lock so a second start cannot race an
			// unowned worker. Do not retry abort after releasing the lock.
			err = errors.Join(err, prepared.staged.abort())
			handoff = handoffAborted
		}
		return started, err
	})
}

func (controller *Controller) replaceLocked(ctx context.Context, staged stagedPlayer) (Snapshot, error) {
	old, err := controller.observeLocked()
	if err != nil {
		return old.snapshot, err
	}
	if old.disposition != playbackIdle && old.disposition != playbackActive {
		return old.snapshot, fmt.Errorf("prepare existing local playback: %w", ErrPostcondition)
	}
	if staged != nil {
		if err := staged.validate(); err != nil {
			return old.snapshot, fmt.Errorf("validate staged player: %w", err)
		}
	}
	if old.disposition == playbackIdle {
		return old.snapshot, nil
	}
	if err := ctx.Err(); err != nil {
		return old.snapshot, err
	}
	stopped, err := controller.stopActiveLocked(ctx, old)
	if err == nil && stopped.disposition != playbackIdle {
		err = ErrPostcondition
	}
	if err != nil {
		return stopped.snapshot, fmt.Errorf("replace existing local playback: %w", err)
	}
	return stopped.snapshot, nil
}

func (controller *Controller) launchLocked(req StartRequest, prepared preparedPlayback, warnings []string) (Snapshot, error) {
	stopped := Snapshot{Status: StatusStopped, Warnings: warnings}
	launched, err := controller.processes.Launch(prepared)
	if err != nil {
		return stopped, err
	}
	record := stateRecord{
		Version:     stateSchemaVersion,
		Process:     launched.identity,
		Player:      prepared.player,
		EpisodeUUID: strings.TrimSpace(req.EpisodeUUID),
		Title:       strings.TrimSpace(req.Title),
		LaunchedAt:  controller.now(),
		CacheFile:   prepared.cacheFile,
	}
	if prepared.staged != nil {
		// The native player has acknowledged a primed, running queue.
		// Confirm process identity before publishing that acknowledgement.
		record.Version = streamStateVersion
		var obs processObservation
		obs, err = controller.inspect(record.Process)
		if err == nil && obs != processRunning {
			err = ErrPostcondition
		}
	} else {
		err = controller.stabilize(record.Process)
	}
	if err == nil {
		if saveErr := controller.store.Save(record); saveErr != nil {
			err = fmt.Errorf("save local playback state: %w", saveErr)
		}
	}
	if err != nil {
		if prepared.staged == nil {
			err = errors.Join(err, controller.stopUnrecorded(record.Process))
		}
		return stopped, err
	}
	if prepared.staged != nil {
		if err := prepared.staged.commit(); err != nil {
			return stopped, errors.Join(fmt.Errorf("confirm native playback: %w", err), controller.store.Clear())
		}
	}
	snapshot := snapshotFromRecord(record, StatusPlaying, warnings)
	snapshot.StartOffsetApplied = prepared.startOffsetApplied
	return snapshot, nil
}

// Pause moves managed playback to the paused state.
func (controller *Controller) Pause(ctx context.Context) (Snapshot, error) {
	return controller.transitionTo(ctx, StatusPaused)
}

// Resume moves managed playback to the playing state.
func (controller *Controller) Resume(ctx context.Context) (Snapshot, error) {
	return controller.transitionTo(ctx, StatusPlaying)
}

func (controller *Controller) transitionTo(ctx context.Context, target Status) (Snapshot, error) {
	var operation string
	var signal processSignal
	switch target {
	case StatusPaused:
		operation, signal = "pause", signalPause
	case StatusPlaying:
		operation, signal = "resume", signalResume
	default:
		return Snapshot{Status: StatusUnknown}, ErrPostcondition
	}
	return controller.withLock(ctx, func() (Snapshot, error) {
		current, err := controller.observeLocked()
		if err != nil {
			return current.snapshot, err
		}
		if current.disposition != playbackActive {
			return current.snapshot, ErrNoPlayback
		}
		// An earlier resume may have been interrupted after SIGCONT.
		if current.record.Version == streamStateVersion && current.snapshot.Status == StatusPlaying {
			if err := controller.waitForStream(ctx, current.record.Process); err != nil {
				return current.snapshot, err
			}
		}
		if current.snapshot.Status == target {
			return current.snapshot, nil
		}
		if target == StatusPaused && current.record.Version == streamStateVersion {
			signal = signalPauseStream
		}
		dispatch, err := dispatchSignal(controller.processes, current.record.Process, signal)
		if err != nil {
			return current.snapshot, fmt.Errorf("%s local playback: %w", operation, err)
		}
		if dispatch.targetLost() {
			reconciled, reconcileErr := controller.observeLocked()
			return reconciled.snapshot, errors.Join(ErrPostcondition, reconcileErr)
		}
		observation, err := controller.waitForStatus(ctx, current.record.Process, target, controller.durations.pauseResume)
		if err != nil {
			return current.snapshot, fmt.Errorf("%s local playback: %w", operation, err)
		}
		if !observation.matches() {
			reconciled, reconcileErr := controller.observeLocked()
			return reconciled.snapshot, errors.Join(ErrPostcondition, reconcileErr)
		}
		if target == StatusPlaying && current.record.Version == streamStateVersion {
			if err := controller.waitForStream(ctx, current.record.Process); err != nil {
				return current.snapshot, fmt.Errorf("confirm native resume: %w", err)
			}
		}
		return snapshotFromRecord(current.record, observation.status(), current.snapshot.Warnings), nil
	})
}

// Stop confirms that managed playback has terminated. It is idempotent.
func (controller *Controller) Stop(ctx context.Context) (Snapshot, error) {
	return controller.withLock(ctx, func() (Snapshot, error) {
		current, err := controller.observeLocked()
		if err != nil {
			return current.snapshot, err
		}
		if current.disposition != playbackActive {
			return current.snapshot, nil
		}
		stopped, err := controller.stopActiveLocked(ctx, current)
		return stopped.snapshot, err
	})
}

// A stopped snapshot can still have outstanding cleanup. Only idle permits
// a new launch, and only active provides a record that can be signaled.
type playbackDisposition uint8

const (
	playbackUnverified playbackDisposition = iota
	playbackIdle
	playbackActive
	playbackCleanupPending
)

type observedPlayback struct {
	snapshot    Snapshot
	disposition playbackDisposition
	record      stateRecord
}

func idlePlayback(warnings ...string) observedPlayback {
	return observedPlayback{snapshot: Snapshot{Status: StatusStopped, Warnings: warnings}, disposition: playbackIdle}
}

// A zero or unfamiliar observation cannot establish exit or authorize
// cleanup, even if a backend omitted the inspection error.
func (controller *Controller) inspect(id processIdentity) (processObservation, error) {
	obs, err := controller.processes.Inspect(id)
	if err != nil {
		return processUnknown, err
	}
	if obs.status() == StatusUnknown {
		return processUnknown, fmt.Errorf("unrecognized process observation %d: %w", obs, ErrPostcondition)
	}
	return obs, nil
}

func (controller *Controller) observeLocked() (observedPlayback, error) {
	loaded, err := controller.store.Load()
	if err != nil {
		return observedPlayback{snapshot: Snapshot{Status: StatusStopped}}, err
	}
	switch loaded.kind {
	case loadMissing:
		return idlePlayback(), nil
	case loadLegacy:
		if err := controller.store.Clear(); err != nil {
			return observedPlayback{snapshot: Snapshot{Status: StatusStopped}}, fmt.Errorf("invalidate legacy local playback state: %w", err)
		}
		return idlePlayback(legacyStateWarning), nil
	case loadMalformed:
		if err := controller.store.Clear(); err != nil {
			return observedPlayback{snapshot: Snapshot{Status: StatusStopped}}, fmt.Errorf("invalidate malformed local playback state: %w", err)
		}
		return idlePlayback(malformedStateWarning), nil
	case loadCurrent:
	default:
		return observedPlayback{snapshot: Snapshot{Status: StatusStopped}}, errors.New("unknown local playback load result")
	}

	record := loaded.record
	observation, err := controller.inspect(record.Process)
	if err != nil {
		return observedPlayback{snapshot: snapshotFromRecord(record, StatusUnknown, nil), disposition: playbackUnverified}, err
	}
	if !observation.matches() {
		return controller.cleanupRecord(record), nil
	}
	return observedPlayback{
		snapshot:    snapshotFromRecord(record, observation.status(), nil),
		disposition: playbackActive,
		record:      record,
	}, nil
}

// A stopped process alone is not evidence that the worker paused its
// audio. Older workers without a pause acknowledgement keep the grace period.
type pausedStreamReporter interface {
	streamPaused(string, processIdentity) (bool, error)
}

func (controller *Controller) stopActiveLocked(ctx context.Context, current observedPlayback) (observedPlayback, error) {
	record := current.record
	signal := signalTerminate
	reporter, supported := controller.processes.(pausedStreamReporter)
	if record.Version == streamStateVersion && current.snapshot.Status == StatusPaused && supported {
		paused, err := reporter.streamPaused(controller.runtime.statePath, record.Process)
		if err != nil {
			return current, fmt.Errorf("check native pause: %w", err)
		}
		if paused {
			signal = signalTerminateStream
		}
	}
	if err := controller.terminateIdentity(ctx, record.Process, signal); err != nil {
		return current, err
	}

	return controller.cleanupRecord(record), nil
}

func (controller *Controller) stopUnrecorded(identity processIdentity) error {
	rollbackDuration := controller.durations.terminateGrace + controller.durations.killConfirmation + time.Second
	ctx, cancel := context.WithTimeout(context.Background(), rollbackDuration)
	defer cancel()

	stopErr := controller.terminateIdentity(ctx, identity, signalTerminate)

	if stopErr != nil {
		stopErr = fmt.Errorf("rollback launched local playback: %w", stopErr)
	}
	return stopErr
}

func (controller *Controller) terminateIdentity(ctx context.Context, identity processIdentity, signal processSignal) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	dispatch, err := dispatchSignal(controller.processes, identity, signal)
	if err != nil {
		return fmt.Errorf("terminate local playback: %w", err)
	}
	if dispatch.targetLost() {
		return nil
	}
	gone, err := controller.waitUntilGone(ctx, identity, controller.durations.terminateGrace)
	if err != nil {
		return fmt.Errorf("confirm local playback termination: %w", err)
	}
	if gone {
		return nil
	}
	dispatch, err = dispatchSignal(controller.processes, identity, signalKill)
	if err != nil {
		return fmt.Errorf("kill local playback: %w", err)
	}
	if dispatch.targetLost() {
		return nil
	}
	gone, err = controller.waitUntilGone(ctx, identity, controller.durations.killConfirmation)
	if err != nil {
		return fmt.Errorf("confirm forced local playback termination: %w", err)
	}
	if !gone {
		return ErrPostcondition
	}
	return nil
}

func (controller *Controller) stabilize(identity processIdentity) error {
	duration := controller.durations.startStabilization
	last, _, err := controller.pollProcess(context.Background(), identity, duration, nil, func(observation processObservation) (bool, error) {
		if !observation.matches() {
			return false, fmt.Errorf("launched local playback exited during stabilization: %w", ErrPostcondition)
		}
		return false, nil
	})
	if err != nil {
		if errors.Is(err, ErrPostcondition) {
			return err
		}
		return fmt.Errorf("inspect launched local playback: %w", err)
	}
	if last != processRunning {
		return fmt.Errorf("launched local playback did not reach running state: %w", ErrPostcondition)
	}
	return nil
}

func (controller *Controller) waitForStatus(ctx context.Context, identity processIdentity, target Status, duration time.Duration) (processObservation, error) {
	observation, completed, err := controller.pollProcess(ctx, identity, duration, nil, func(observation processObservation) (bool, error) {
		return !observation.matches() || observation.status() == target, nil
	})
	if err != nil {
		return observation, err
	}
	if !completed {
		return observation, ErrPostcondition
	}
	return observation, nil
}

// A kernel notification accelerates normal exits. It is never proof
// that the original process has exited, so all paths share the same
// identity check and bounded fallback.
type exitWatcher interface {
	watchExit(processIdentity) (func(time.Duration), func())
}

func (controller *Controller) waitUntilGone(ctx context.Context, identity processIdentity, duration time.Duration) (bool, error) {
	var wait func(time.Duration)
	if watcher, ok := controller.processes.(exitWatcher); ok {
		var closeWatcher func()
		wait, closeWatcher = watcher.watchExit(identity)
		if closeWatcher != nil {
			defer closeWatcher()
		}
	}
	_, gone, err := controller.pollProcess(ctx, identity, duration, wait, func(obs processObservation) (bool, error) {
		return !obs.matches(), nil
	})
	return gone, err
}

type processPollPredicate func(processObservation) (bool, error)

func (controller *Controller) pollProcess(ctx context.Context, identity processIdentity, duration time.Duration, wait func(time.Duration), predicate processPollPredicate) (processObservation, bool, error) {
	deadline := time.Now().Add(duration)
	for {
		observation, err := controller.inspect(identity)
		if err != nil {
			return processUnknown, false, err
		}
		complete, err := predicate(observation)
		if err != nil || complete {
			return observation, complete, err
		}
		if err := ctx.Err(); err != nil {
			return observation, false, err
		}
		interval := min(time.Until(deadline), controller.durations.pollInterval)
		if interval <= 0 {
			return observation, false, nil
		}
		if wait != nil {
			wait(interval)
			continue
		}
		select {
		case <-ctx.Done():
			return observation, false, ctx.Err()
		case <-time.After(interval):
		}
	}
}

func (controller *Controller) cleanupRecord(record stateRecord) observedPlayback {
	var warning string
	if err := controller.removeOwnedCacheFile(record.CacheFile); err != nil {
		warning = fmt.Sprintf("could not remove local playback cache file: %v", err)
	} else if err := controller.store.Clear(); err != nil {
		warning = fmt.Sprintf("could not clear local playback state: %v", err)
	} else {
		return idlePlayback()
	}
	return observedPlayback{
		snapshot:    Snapshot{Status: StatusStopped, Warnings: []string{warning}},
		disposition: playbackCleanupPending,
	}
}

func (controller *Controller) removeOwnedCacheFile(path string) error {
	return removeOwnedCacheFile(controller.runtime.cacheDir, path)
}

func removeOwnedCacheFile(cacheDir, path string) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil
	}
	root, err := filepath.Abs(cacheDir)
	if err != nil {
		return err
	}
	candidate, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	if filepath.Dir(candidate) != root {
		return errors.New("cache path is outside the local playback cache directory")
	}
	if !strings.HasPrefix(filepath.Base(candidate), "pocketcastsctl-") {
		return errors.New("cache file is not owned by pocketcastsctl")
	}
	rootInfo, err := os.Lstat(root)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			if _, candidateErr := os.Lstat(candidate); errors.Is(candidateErr, os.ErrNotExist) {
				return nil
			}
		}
		return err
	}
	if !rootInfo.IsDir() || rootInfo.Mode()&os.ModeSymlink != 0 {
		return errors.New("local playback cache directory is not a real directory")
	}
	dir, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer dir.Close()
	pinned, err := dir.Stat(".")
	if err != nil {
		return err
	}
	if !os.SameFile(rootInfo, pinned) {
		return errors.New("local playback cache directory changed")
	}
	name := filepath.Base(candidate)
	info, err := dir.Lstat(name)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("cache path is not a regular file")
	}
	return dir.Remove(name)
}

func snapshotFromRecord(record stateRecord, status Status, warnings []string) Snapshot {
	return Snapshot{
		Status:      status,
		EpisodeUUID: record.EpisodeUUID,
		Title:       record.Title,
		Player:      record.Player,
		LaunchedAt:  record.LaunchedAt,
		Warnings:    append([]string(nil), warnings...),
	}
}

func (controller *Controller) withLock(ctx context.Context, operation func() (Snapshot, error)) (snapshot Snapshot, err error) {
	unlock, err := controller.lock.Acquire(ctx)
	if err != nil {
		return Snapshot{Status: StatusStopped}, err
	}
	defer func() {
		if unlockErr := unlock(); unlockErr != nil {
			err = errors.Join(err, fmt.Errorf("unlock local playback lifecycle: %w", unlockErr))
		}
	}()
	return operation()
}

// SIGCONT proves only that the process is runnable. Require the same
// worker to acknowledge a running audio queue before another transition.
type streamReporter interface {
	streamRunning(string, processIdentity) (bool, error)
}

func (controller *Controller) waitForStream(ctx context.Context, id processIdentity) error {
	reporter, ok := controller.processes.(streamReporter)
	if !ok {
		return ErrPostcondition
	}
	_, done, err := controller.pollProcess(ctx, id, controller.durations.nativeAck, nil, func(obs processObservation) (bool, error) {
		if obs != processRunning {
			return false, ErrPostcondition
		}
		return reporter.streamRunning(controller.runtime.statePath, id)
	})
	if err != nil {
		return err
	}
	if !done {
		return ErrPostcondition
	}
	return nil
}
