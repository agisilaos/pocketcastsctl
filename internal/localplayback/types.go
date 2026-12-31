package localplayback

import (
	"errors"

	"pocketcastsctl/internal/playerentry"
)

// Stable errors let CLI and App callers map lifecycle outcomes without parsing text.
var (
	ErrResumeRequiresMPV   = errors.New("continuing from saved progress requires mpv (brew install mpv)")
	ErrNoPlayback          = errors.New("no managed local playback")
	ErrUnsupportedPlatform = errors.New("local playback is unsupported on this platform")
	ErrIncompatibleState   = errors.New("incompatible local playback state")
	ErrLockTimeout         = errors.New("local playback lock timeout")
	ErrPostcondition       = errors.New("local playback postcondition was not reached")
)

// Status is the observed state of managed local playback.
type Status string

const (
	// StatusUnknown accompanies an inspection error. It never authorizes a signal.
	StatusUnknown Status = "unknown"
	StatusPlaying Status = "playing"
	StatusPaused  Status = "paused"
	StatusStopped Status = "stopped"
)

// Snapshot is a point-in-time observation of managed local playback.
type Snapshot struct {
	Status             Status
	Title              string
	Player             string
	StartOffsetApplied bool
	Warnings           []string
}

// StartRequest describes the episode audio to prepare and launch.
type StartRequest struct {
	URL         string
	EpisodeUUID string
	Title       string
	Bookmark    Bookmark // Optional private mpv checkpoint, rechecked before replacing playback.
	FromStart   bool     // Ignore an earlier checkpoint for this launch.
	RequireIdle bool     // A prompt must not authorize replacing a newly active player.
	StartAt     int      // Positive offsets require a player that supports seeking.
}

// Options supplies player discovery, the worker capability and storage locations.
type Options struct {
	LookPath  func(string) (string, error) // Defaults to exec.LookPath.
	Worker    playerentry.Worker
	StatePath string
	CacheDir  string
	UserAgent string
}
