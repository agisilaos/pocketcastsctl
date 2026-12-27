//go:build !darwin && !linux && !freebsd && !openbsd && !netbsd && !dragonfly

package config

import (
	"context"
	"errors"
	"os"
)

func acquirePersistenceLock(context.Context, string, *os.File) (*os.File, error) {
	return nil, errors.New("config persistence locking is unsupported on this platform")
}
