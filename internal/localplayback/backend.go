package localplayback

import (
	"context"
	"errors"
	"time"
)

type processIdentity struct {
	PID             int   `json:"pid"`
	BirthUnixMicros int64 `json:"birth_unix_micros"`
}

func (id processIdentity) valid() bool {
	return id.PID > 0 && id.BirthUnixMicros > 0
}

type processObservation struct {
	Exists  bool
	Matches bool
	Paused  bool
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

var (
	errProcessGone      = errors.New("managed process is gone")
	errIdentityMismatch = errors.New("managed process identity changed")
)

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
	Signal(processIdentity, processSignal) error
}

type lifecycleLock interface {
	Acquire(context.Context) (func() error, error)
}

type runtimeOptions struct {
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
