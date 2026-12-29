//go:build darwin || linux

package upnextcache

import (
	"context"
	"crypto/cipher"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/unix"

	"pocketcastsctl/internal/authutil"
)

const nameSlot = "podcast-names"

type podcastName struct {
	Title string
	Saved time.Time
}

// NameCache binds encrypted show titles to the same credential, profile and
// request headers as the batch. Queue changes do not expire show titles.
type NameCache struct {
	policy  policy
	box     cipher.AEAD
	started time.Time
	ctx     context.Context
}

func NewNameCache(client *http.Client, req *http.Request) NameCache {
	return systemPolicy().newNameCache(client, req)
}

func (p policy) newNameCache(client *http.Client, req *http.Request) NameCache {
	if !p.allowsClient(client) {
		return NameCache{}
	}
	now := p.now()
	token := authutil.NormalizeToken(req.Header.Get("Authorization"))
	if token == "" || !allowsReuse(req.Header, now, nameLifetime) {
		return NameCache{}
	}
	box, err := newBox(token, scope{profile: p.profile}, req, nameSlot)
	if err != nil {
		return NameCache{}
	}
	return NameCache{policy: p, box: box, started: now, ctx: req.Context()}
}

func (c NameCache) read(dir *os.File) (map[string]podcastName, error) {
	plain, err := readSlot(dir, nameSlot, func(data []byte) []byte {
		decoded, _ := c.box.Open(nil, nil, data, nil)
		return decoded
	})
	if errors.Is(err, unix.ENOENT) {
		return make(map[string]podcastName), nil
	}
	if err != nil {
		return nil, err
	}
	var entries map[string]podcastName
	if json.Unmarshal(plain, &entries) != nil || entries == nil {
		return make(map[string]podcastName), nil
	}
	return entries, nil
}

func (c NameCache) Lookup() map[string]string {
	names := make(map[string]string)
	if c.box == nil || c.ctx.Err() != nil {
		return names
	}
	dir := c.policy.root.directory(false)
	if dir == nil {
		return names
	}
	defer dir.Close()
	entries, err := c.read(dir)
	if err != nil {
		return names
	}
	for id, entry := range entries {
		if fresh(entry.Saved, c.started, nameLifetime) {
			names[id] = entry.Title
		}
	}
	return names
}

// Merge rereads under the writer lock, never holding it over a network call.
// A delayed response cannot overwrite a more recent title.
// Merge reports whether it published the file.
func (c NameCache) Merge(found map[string]string, h http.Header) bool {
	if c.box == nil || len(found) == 0 || c.ctx.Err() != nil || !allowsReuse(h, c.started, nameLifetime) {
		return false
	}
	dir := c.policy.root.lockNameDirectory(c.ctx)
	if dir == nil {
		return false
	}
	defer dir.Close()
	entries, err := c.read(dir)
	if err != nil {
		return false
	}
	// A newer writer may have finished during the request. Only timestamps
	// beyond the merge time indicate a clock correction.
	mergedAt := c.policy.now()
	for id, entry := range entries {
		if entry.Saved.After(mergedAt) || c.started.Sub(entry.Saved) >= nameLifetime {
			delete(entries, id)
		}
	}
	for id, title := range found {
		if title != "" && !entries[id].Saved.After(c.started) {
			entries[id] = podcastName{title, c.started}
		}
	}
	plain, err := json.Marshal(entries)
	if err != nil || len(plain) > maxBody || c.ctx.Err() != nil {
		return false
	}
	return publishNames(dir, c.box.Seal(nil, nil, plain, nil))
}

// Bound contention to about 50 ms even if the caller has no deadline.
// Closing the directory releases the lock.
func (root cacheRoot) lockNameDirectory(ctx context.Context) *os.File {
	dir := root.directory(true)
	if dir == nil {
		return nil
	}
	fd := int(dir.Fd())
	for attempt := 0; ; attempt++ {
		err := unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB)
		if err == nil {
			return dir
		}
		if !errors.Is(err, unix.EWOULDBLOCK) || attempt >= 10 {
			dir.Close()
			return nil
		}
		select {
		case <-ctx.Done():
			dir.Close()
			return nil
		case <-time.After(5 * time.Millisecond):
		}
	}
}

func publishNames(dir *os.File, data []byte) bool {
	fd := int(dir.Fd())
	tmp := nameSlot + "-" + rand.Text()
	n, err := unix.Openat(fd, tmp, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_CLOEXEC, 0600)
	if err != nil {
		return false
	}
	defer unix.Unlinkat(fd, tmp, 0)
	f := os.NewFile(uintptr(n), filepath.Join(dir.Name(), tmp))
	_, err = f.Write(data)
	ok := err == nil && currentReservation(f) && sameDirectory(dir)
	return f.Close() == nil && ok && unix.Renameat(fd, tmp, fd, nameSlot) == nil
}
