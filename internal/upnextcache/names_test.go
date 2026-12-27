//go:build darwin || linux

package upnextcache

import (
	"crypto/cipher"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

func namesAt(req *http.Request, now time.Time) NameCache {
	p := systemPolicy()
	p.now = func() time.Time { return now }
	return p.newNameCache(&http.Client{}, req)
}

func TestPodcastNameLifetime(t *testing.T) {
	req, _ := fixture(t)
	req.Header.Set("Authorization", "Bearer fixture")
	start := time.Now()
	save := func(at time.Time, id string) {
		store := namesAt(req, at)
		store.Merge(map[string]string{id: "Acquired"}, http.Header{})
	}
	save(start, "a")
	save(start.Add(time.Hour), "b")
	for _, check := range []struct {
		age  time.Duration
		want int
	}{{24*time.Hour - time.Second, 2}, {24 * time.Hour, 1}, {25 * time.Hour, 0}} {
		names := namesAt(req, start.Add(check.age)).Lookup()
		if len(names) != check.want {
			t.Fatalf("age %v: %v", check.age, names)
		}
	}
}

func TestPodcastNamesOverlappingListings(t *testing.T) {
	req, _ := fixture(t)
	now := time.Now()
	p := systemPolicy()
	p.now = func() time.Time { return now }
	first := p.newNameCache(&http.Client{}, req)
	now = now.Add(time.Second)
	second := p.newNameCache(&http.Client{}, req)
	first.Lookup()
	second.Lookup()
	second.Merge(map[string]string{"b": "Beta", "shared": "Current"}, nil)
	first.Merge(map[string]string{"a": "Alpha", "shared": "Old"}, nil)
	got := namesAt(req, now.Add(2*time.Second)).Lookup()
	if got["a"] != "Alpha" || got["b"] != "Beta" || got["shared"] != "Current" {
		t.Fatalf("after delayed first response: %v", got)
	}
}

func TestPodcastNamesFreshness(t *testing.T) {
	for _, directive := range []string{"private, max-age=0, must-revalidate", "no-cache", "no-store", "max-age=300", "private, max-age=86400"} {
		t.Run(directive, func(t *testing.T) {
			req, _ := fixture(t)
			now := time.Now()
			save := namesAt(req, now)
			save.Merge(map[string]string{"a": "Alpha"}, http.Header{"Cache-Control": {directive}})
			got := namesAt(req, now.Add(time.Hour)).Lookup()
			if (got["a"] != "") != (directive == "private, max-age=86400") {
				t.Fatalf("at one hour: %v", got)
			}
		})
	}
}

type replacingBox struct {
	cipher.AEAD
	replace func()
}

func (b replacingBox) Open(dst, nonce, data, additional []byte) ([]byte, error) {
	plain, err := b.AEAD.Open(dst, nonce, data, additional)
	if err == nil {
		b.replace()
	}
	return plain, err
}

func TestPodcastNamesRejectReplacedFile(t *testing.T) {
	req, path := fixture(t)
	path = filepath.Join(filepath.Dir(path), nameSlot)
	now := time.Now()
	save := namesAt(req, now)
	save.Merge(map[string]string{"a": "Obsolete"}, nil)
	replaced := false
	save.box = replacingBox{save.box, func() {
		if err := os.Rename(path, path+".old"); err != nil {
			t.Fatal(err)
		}
		replaced = true
	}}
	got := save.Lookup()
	if !replaced || len(got) != 0 {
		t.Fatalf("replaced=%t, returned %v", replaced, got)
	}
}

func TestPodcastNamesConcurrentWriters(t *testing.T) {
	req, _ := fixture(t)
	// Keep a slow filesystem from consuming the other writer's lock budget.
	synctest.Test(t, func(t *testing.T) {
		cache := NewNameCache(&http.Client{}, req)
		var wg sync.WaitGroup
		start := make(chan struct{})
		for _, id := range []string{"a", "b"} {
			wg.Go(func() {
				<-start
				if !cache.Merge(map[string]string{id: id}, nil) {
					t.Errorf("writer %s did not publish", id)
				}
			})
		}
		close(start)
		wg.Wait()
		if t.Failed() {
			return
		}
		if got := cache.Lookup(); got["a"] != "a" || got["b"] != "b" {
			t.Fatalf("lost published name: %v", got)
		}
	})
}

func TestPodcastNamesBusyLockSkipsWrite(t *testing.T) {
	req, _ := fixture(t)
	synctest.Test(t, func(t *testing.T) {
		cache := NewNameCache(&http.Client{}, req)
		dir := cache.policy.root.lockNameDirectory(cache.ctx)
		if dir == nil {
			t.Fatal("could not hold writer lock")
		}
		defer dir.Close()
		start := time.Now()
		if cache.Merge(map[string]string{"a": "Alpha"}, nil) || len(cache.Lookup()) != 0 {
			t.Fatal("published while writer lock was held")
		}
		if elapsed := time.Since(start); elapsed != 50*time.Millisecond {
			t.Fatalf("lock wait = %v, want 50ms", elapsed)
		}
	})
}

func TestPodcastNamesRepairAfterClockCorrection(t *testing.T) {
	req, _ := fixture(t)
	now := time.Now()
	namesAt(req, now.Add(time.Hour)).Merge(map[string]string{"a": "Future"}, nil)
	current := namesAt(req, now)
	if got := current.Lookup(); len(got) != 0 {
		t.Fatalf("used future entry: %v", got)
	}
	current.Merge(map[string]string{"a": "Corrected"}, nil)
	if got := namesAt(req, now.Add(time.Second)).Lookup(); got["a"] != "Corrected" {
		t.Fatalf("failed to repair future entry: %v", got)
	}
}
