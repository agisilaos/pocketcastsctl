package localplayback

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPrivateBookmark(t *testing.T) {
	state := filepath.Join(t.TempDir(), "state.json")
	b := BookmarkFor(state, "listener", "show", "episode")
	if strings.Contains(filepath.Base(b.dir), "listener") {
		t.Fatal("listener leaked")
	}
	if got, err := b.Read(); err != nil || got != b {
		t.Fatal(got, err)
	}
	if _, err := os.Stat(b.dir); !os.IsNotExist(err) {
		t.Fatal("preview created a directory")
	}
	script, err := b.script()
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(script) != b.dir {
		t.Fatal("script outside private directory")
	}
	path := filepath.Join(b.dir, "position")
	for _, data := range []string{"0 5000\n", "1200 1000\n", "5000 5000\n", "1234 3000\nextra", "junk"} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := b.Read(); err == nil {
			t.Fatal("accepted", data)
		}
	}
	if err := os.WriteFile(path, []byte("1234 5000\n"), 0600); err != nil {
		t.Fatal(err)
	}
	saved, err := b.Read()
	if err != nil || saved.Seconds() != 1 {
		t.Fatal(saved, err)
	}
	for _, other := range []Bookmark{BookmarkFor(state, "other", "show", "episode"), BookmarkFor(state, "listener", "other", "episode"), BookmarkFor(state, "listener", "show", "other"), BookmarkFor(state+"2", "listener", "show", "episode"), {}} {
		if got, err := other.Read(); err != nil || got.Seconds() != 0 {
			t.Fatal(got, err)
		}
	}
	backend := newFakeProcessBackend()
	controller := newTestController(t, &fakeStateStore{result: loadResult{kind: loadMissing}}, backend, &fakeLock{})
	if _, err := controller.Start(t.Context(), StartRequest{Bookmark: b}); err == nil || backend.launchCalls != 0 {
		t.Fatal("stale launch")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(script, path); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Read(); err == nil {
		t.Fatal("followed symlink")
	}
	if err := os.Chmod(b.dir, 0755); err != nil {
		t.Fatal(err)
	}
	if _, err := b.script(); err == nil {
		t.Fatal("public directory")
	}
}
