package config

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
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
	AcquireInstallLock(context.Context) (func(), error)
	UpdateAuth(apiBaseURL string, auth AuthConfig) (Config, Publication, error)
	ClearAuth() (Config, Publication, error)
}

// AcquireInstallLock serializes candidate checks, writes and rollback across
// profiles in different directories. The profile lock stays held by withLock.
func (w *lockedWriter) AcquireInstallLock(ctx context.Context) (func(), error) {
	if w.writer == nil {
		return nil, errors.New("config write outside session lock")
	}
	root, err := os.UserCacheDir()
	if err != nil {
		return nil, err
	}
	wait, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	lock, err := acquirePersistenceLock(wait, filepath.Join(root, "pocketcastsctl-install"), w.lock)
	if err != nil {
		return nil, err
	}
	if lock == w.lock {
		return func() {}, nil
	}
	return func() { _ = lock.Close() }, nil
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
	lock   *os.File
	dir    string
	path   string
	writer *documentWriter
}

func (w documentWriter) withLock(ctx context.Context, fallback Config, write func(*lockedWriter) (Config, error)) (Config, error) {
	// Preserve the kernel's path traversal used by Load. Abs and Join would
	// collapse link/.. before following a symlink and could select another file.
	path := Path()
	if !filepath.IsAbs(path) {
		wd, err := os.Getwd()
		if err != nil {
			return fallback, err
		}
		sep := string(os.PathSeparator)
		path = strings.TrimSuffix(wd, sep) + sep + path
	}
	dir, name := filepath.Split(path)
	if name == "" || name == "." || name == ".." {
		return fallback, errors.New("config path must name a file")
	}
	lock, err := acquirePersistenceLock(ctx, dir, nil)
	if err != nil {
		return fallback, err
	}
	defer lock.Close()
	if err := ctx.Err(); err != nil {
		return fallback, err
	}
	locked := &lockedWriter{lock: lock, writer: &w, dir: dir, path: path}
	defer func() { locked.writer = nil }()
	return write(locked)
}
