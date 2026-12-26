package config

import (
	"errors"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

// Match filename case on the volume that holds the state, including when
// the first playback command still needs to create the profile directory.
func matchesProfileName(dir, name, want string) bool {
	if name == want {
		return true
	}
	if !strings.EqualFold(name, want) {
		return false
	}
	const pcCaseSensitive = 11 // _PC_CASE_SENSITIVE in Darwin sys/unistd.h
	for {
		sensitive, err := unix.Pathconf(dir, pcCaseSensitive)
		if err == nil {
			return sensitive == 0
		}
		if !errors.Is(err, unix.ENOENT) {
			return false
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return false
		}
		dir = parent
	}
}
