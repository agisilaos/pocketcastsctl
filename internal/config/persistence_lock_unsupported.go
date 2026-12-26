//go:build !darwin && !linux && !freebsd && !openbsd && !netbsd && !dragonfly

package config

import (
	"context"
	"errors"
)

func acquirePersistenceLock(context.Context, string) (func(), error) {
	return nil, errors.New("config persistence locking is unsupported on this platform")
}
