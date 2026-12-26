package config

import (
	"context"
	"path/filepath"
	"time"
)

// Publication records the last completed filesystem step. A caller may
// discard a new credential only before rename, and may delete a previous
// credential only after directory sync.
type Publication uint8

const (
	NotPublished Publication = iota
	PublishedUnconfirmed
	PublishedDurable
)

// SessionWriter publishes metadata without reacquiring the directory lock.
// Use it synchronously within WithSessionWrite. Do not call the standalone
// writers from a session callback.
type SessionWriter interface {
	UpdateAuth(apiBaseURL string, auth AuthConfig) (Config, Publication, error)
	ClearAuth() (Config, Publication, error)
}

// WithSessionWrite reloads under the same lock as Init and browser updates.
// The callback may check and persist credentials and metadata together, but
// must perform network exchanges outside the lock. The two stores are not
// atomic. Once credentials change, finish metadata publication even if the
// caller cancels. An error acquiring or loading leaves fallback untouched.
func WithSessionWrite(ctx context.Context, fallback Config, write func(Config, SessionWriter) (Config, error)) (Config, error) {
	return filesystemWriter().withLock(ctx, fallback, func(w *lockedWriter) (Config, error) {
		current, err := load(w.path)
		if err != nil {
			return fallback, err
		}
		if err := ctx.Err(); err != nil {
			return fallback, err
		}
		return write(current, w)
	})
}

// Standalone config commands have no caller context. Bound contention with
// another process (which may be waiting for a Keychain prompt).
func (w documentWriter) standalone(write func(*lockedWriter) (Config, Publication, error)) (Config, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return w.withLock(ctx, Config{}, func(locked *lockedWriter) (Config, error) {
		updated, _, err := write(locked)
		return updated, err
	})
}

type lockedWriter struct {
	path   string
	writer *documentWriter
}

func (w documentWriter) withLock(ctx context.Context, fallback Config, write func(*lockedWriter) (Config, error)) (Config, error) {
	// Pin the document and its directory for the lifetime of the lock.
	path, err := filepath.Abs(Path())
	if err != nil {
		return fallback, err
	}
	release, err := acquirePersistenceLock(ctx, filepath.Dir(path))
	if err != nil {
		return fallback, err
	}
	defer release()
	if err := ctx.Err(); err != nil {
		return fallback, err
	}
	locked := &lockedWriter{writer: &w, path: path}
	defer func() { locked.writer = nil }()
	return write(locked)
}
