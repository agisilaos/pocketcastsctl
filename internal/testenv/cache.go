// Package testenv isolates fixtures from the caller's files.
package testenv

import (
	"os"
	"testing"
)

// RunWithPrivateCache redirects os.UserCacheDir even when display caching is
// disabled. Rejected requests and mutations still invalidate both cache slots.
func RunWithPrivateCache(m *testing.M) {
	home, err := os.MkdirTemp("", "pocketcastsctl-tests-")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(home)
	for _, key := range []string{"HOME", "XDG_CACHE_HOME", "LocalAppData"} {
		if err := os.Setenv(key, home); err != nil {
			panic(err)
		}
	}
	m.Run()
}
