//go:build darwin || linux || freebsd || openbsd || netbsd || dragonfly

package config

import (
	"context"
	"errors"
	"os"
	"time"

	"golang.org/x/sys/unix"
)

// Lock the directory rather than config.json: atomic config replacement changes
// the file inode. Holding this lock spans both credential and metadata writes.
func acquirePersistenceLock(ctx context.Context, dir string, held *os.File) (*os.File, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	directory, err := os.Open(dir)
	if err != nil {
		return nil, err
	}
	// A custom profile may already lock this directory through a different path.
	if held != nil {
		profile, profileErr := held.Stat()
		target, targetErr := directory.Stat()
		if err := errors.Join(profileErr, targetErr); err != nil {
			_ = directory.Close()
			return nil, err
		}
		if os.SameFile(profile, target) {
			_ = directory.Close()
			return held, nil
		}
	}
	for {
		if err := ctx.Err(); err != nil {
			_ = directory.Close()
			return nil, err
		}
		err := unix.Flock(int(directory.Fd()), unix.LOCK_EX|unix.LOCK_NB)
		if err == nil {
			return directory, nil
		}
		if !errors.Is(err, unix.EWOULDBLOCK) && !errors.Is(err, unix.EINTR) {
			_ = directory.Close()
			return nil, err
		}
		timer := time.NewTimer(10 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			_ = directory.Close()
			return nil, ctx.Err()
		case <-timer.C:
		}
	}
}
