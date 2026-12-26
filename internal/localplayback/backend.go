package localplayback

import (
	"context"
	"errors"
	"syscall"
	"time"

	"pocketcastsctl/internal/playerentry"
)

type processIdentity struct {
	PID             int   `json:"pid"`
	BirthUnixMicros int64 `json:"birth_unix_micros"`
}

func (id processIdentity) valid() bool {
	return id.PID > 0 && id.BirthUnixMicros > 0
}

// Only matching observations describe the recorded player. A reused PID
// permits cleanup of the old record but never a signal to the new process.
type processObservation uint8

const (
	processUnknown processObservation = iota
	processGone
	processReused
	processRunning
	processPaused
)

func (obs processObservation) matches() bool {
	return obs == processRunning || obs == processPaused
}

func (obs processObservation) status() Status {
	switch obs {
	case processRunning:
		return StatusPlaying
	case processPaused:
		return StatusPaused
	case processGone, processReused:
		return StatusStopped
	default:
		return StatusUnknown
	}
}

type processSignal uint8

const (
	signalPause processSignal = iota + 1
	signalResume
	signalTerminate
	signalKill
	signalPauseStream
	signalTerminateStream
)

// A signalAuthorization is for one immediate dispatch. A snapshot or a
// previously matching observation cannot authorize a later signal.
type signalAuthorization struct {
	identity processIdentity
	signal   processSignal
}

type signalDispatch uint8

const (
	dispatchBlocked  signalDispatch = iota // final check could not verify the process
	dispatchGone                           // already gone at inspection
	dispatchReused                         // PID now belongs to another process
	dispatchVanished                       // kernel returned ESRCH after inspection
	dispatchFailed                         // kernel rejected the signal
	dispatchSent                           // accepted, postcondition still unconfirmed
)

func (d signalDispatch) targetLost() bool {
	return d == dispatchGone || d == dispatchReused || d == dispatchVanished
}

func dispatchSignal(backend processBackend, identity processIdentity, signal processSignal) (signalDispatch, error) {
	if !identity.valid() {
		return dispatchBlocked, ErrPostcondition
	}
	observation, err := backend.Inspect(identity)
	if err != nil {
		return dispatchBlocked, err
	}
	switch observation {
	case processGone:
		return dispatchGone, nil
	case processReused:
		return dispatchReused, nil
	case processRunning:
		// A paused worker may have resumed since the pause-lock probe.
		if signal == signalTerminateStream {
			signal = signalTerminate
		}
	case processPaused:
		// Only the acknowledged stream stop can bypass the grace period.
	default:
		return dispatchBlocked, ErrPostcondition
	}

	// The lifecycle lock serializes controllers, but Darwin's PID-directed
	// kill is not atomic with the preceding birth check (ADR 0003). Consume
	// the authorization immediately. Any escalation needs a fresh check.
	err = backend.sendSignal(signalAuthorization{identity: identity, signal: signal})
	if errors.Is(err, syscall.ESRCH) {
		return dispatchVanished, nil
	}
	if err != nil {
		return dispatchFailed, err
	}
	return dispatchSent, nil
}

// A stream stages a silent child. It must either be transferred to
// durable state or disposed before Start returns.
type stagedPlayer interface {
	validate() error
	begin() (launchedPlayback, error)
	commit() error
	abort() error
}

type preparedPlayback struct {
	staged             stagedPlayer
	executable         string
	args               []string
	player             string
	cacheFile          string
	startOffsetApplied bool
}

type launchedPlayback struct {
	identity processIdentity
}

type processBackend interface {
	Prepare(context.Context, StartRequest, runtimeOptions) (preparedPlayback, error)
	Launch(preparedPlayback) (launchedPlayback, error)
	Inspect(processIdentity) (processObservation, error)
	sendSignal(signalAuthorization) error
}

type lifecycleLock interface {
	Acquire(context.Context) (func() error, error)
}

type runtimeOptions struct {
	lookPath  func(string) (string, error)
	worker    playerentry.Worker
	statePath string
	cacheDir  string
	userAgent string
}

// Allow the worker to finish its running-property checks before the
// controller times out, including time for scheduling and signalling.
const (
	nativeStartTimeout = 1200 * time.Millisecond
	nativeAckTimeout   = 3 * time.Second
)

type controllerDurations struct {
	nativeAck          time.Duration
	lockWait           time.Duration
	pollInterval       time.Duration
	startStabilization time.Duration
	pauseResume        time.Duration
	terminateGrace     time.Duration
	killConfirmation   time.Duration
}

func defaultDurations() controllerDurations {
	return controllerDurations{
		nativeAck:          nativeAckTimeout,
		lockWait:           5 * time.Second,
		pollInterval:       10 * time.Millisecond,
		startStabilization: 100 * time.Millisecond,
		pauseResume:        250 * time.Millisecond,
		terminateGrace:     2 * time.Second,
		killConfirmation:   500 * time.Millisecond,
	}
}
