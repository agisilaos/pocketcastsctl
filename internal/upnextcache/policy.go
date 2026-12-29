package upnextcache

import (
	"net/http"
	"os"
	"path/filepath"
	"time"

	"pocketcastsctl/internal/config"
)

// These are ceilings, never sliding timeouts. Neither a hit nor a late
// response starts a new window.
const (
	queueLifetime = 5 * time.Second
	nameLifetime  = 24 * time.Hour
)

type cacheRoot string

// Capture the location, profile and clock once per operation. The opt-in applies
// only to queue displays. Podcast titles have a separate lifetime and slot.
type policy struct {
	root          cacheRoot
	profile       string
	now           func() time.Time
	reuseDisplays bool
}

const EnvUpNextCache = "POCKETCASTS_UP_NEXT_CACHE"

// DisplayOptIn reports the user's preference, independent of cache eligibility.
func DisplayOptIn() bool { return os.Getenv(EnvUpNextCache) == "1" }

func systemPolicy() policy {
	profile, err := filepath.Abs(config.Path())
	if err != nil {
		return policy{}
	}
	return policy{
		profile:       profile,
		root:          currentRoot(),
		now:           time.Now,
		reuseDisplays: DisplayOptIn(),
	}
}

// A jar or custom transport may change account headers after lookup.
func (p policy) allowsClient(client *http.Client) bool {
	return p.root != "" && client != nil && client.Jar == nil && client.Transport == nil
}

func fresh(started, now time.Time, window time.Duration) bool {
	age := now.Sub(started)
	return age >= 0 && age < window
}

// Invalidate fences off completed and pending queue fills in the current
// user's cache, even when the mutating process opted out. Titles survive.
func Invalidate() {
	currentRoot().invalidateQueue()
}
