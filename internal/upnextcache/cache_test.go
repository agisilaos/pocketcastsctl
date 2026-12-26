//go:build darwin || linux

package upnextcache

import (
	"bytes"
	"context"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"pocketcastsctl/internal/config"
)

func fixture(t *testing.T) (*http.Request, string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", home)
	t.Setenv(config.EnvConfigPath, filepath.Join(home, "config"))
	t.Setenv(config.EnvAccessToken, "")
	t.Setenv("POCKETCASTS_UP_NEXT_CACHE", "1")
	req, err := http.NewRequestWithContext(ReadOnly(context.Background(), config.Config{}, Listing), "POST", "https://example.invalid/up_next/list", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer private-token")
	root, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	return req, filepath.Join(root, "pocketcastsctl-upnext-v1", listing)
}

func reserve(t *testing.T, req *http.Request) *Fill {
	t.Helper()
	r := Lookup(&http.Client{}, req, "123")
	f := r.Fill
	if r.State != Reserved || r.Body != nil || f == nil {
		t.Fatal("expected miss with new reservation")
	}
	t.Cleanup(f.Close)
	return f
}
func response(req *http.Request) *http.Response {
	return &http.Response{StatusCode: 200, Header: make(http.Header), Request: req, ContentLength: -1}
}
func TestCredentialAndRequestIsolation(t *testing.T) {
	for _, change := range []string{"credential", "issuer", "header", "profile", "session", "source", "variant"} {
		t.Run(change, func(t *testing.T) {
			req, path := fixture(t)
			f := reserve(t, req)
			body := []byte("private-media-url")
			f.Save(response(req), body)
			f.Close()
			sealed, err := os.ReadFile(path)
			if err != nil || len(sealed) == 0 || bytes.Contains(sealed, body) || bytes.Contains(sealed, []byte("private-token")) {
				t.Fatal("missing or plaintext snapshot")
			}
			if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0600 {
				t.Fatal("unsafe cache file")
			}
			hit := Lookup(&http.Client{}, req, "456")
			if hit.State != Hit || hit.Fill != nil || !bytes.Equal(hit.Body, body) {
				t.Fatal("same credential did not hit")
			}
			modified := "456"
			switch change {
			case "credential":
				req.Header.Set("Authorization", "Bearer rotated")
			case "issuer":
				req.URL.Host = "other.invalid"
			case "header":
				req.Header.Set("Cookie", "other")
			case "profile":
				t.Setenv(config.EnvConfigPath, filepath.Join(t.TempDir(), "other"))
				req = req.WithContext(ReadOnly(context.Background(), config.Config{}, Listing))
			case "session":
				req = req.WithContext(ReadOnly(context.Background(), config.Config{Auth: config.AuthConfig{SessionKey: "key"}}, Listing))
			case "source":
				t.Setenv(config.EnvAccessToken, "private-token")
				req = req.WithContext(ReadOnly(context.Background(), config.Config{}, Listing))
			case "variant":
				modified = "0"
			}
			result := Lookup(&http.Client{}, req, modified)
			got, fill := result.Body, result.Fill
			if fill != nil {
				fill.Close()
			}
			if got != nil {
				t.Fatal("crossed request boundary")
			}
		})
	}
}

func TestSnapshotLifetimeAndIntegrity(t *testing.T) {
	req, path := fixture(t)
	f := reserve(t, req)
	f.Save(response(req), []byte("episode"))
	sealed, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if openSnapshot(f.box, sealed, f.started.Add(queueLifetime-time.Nanosecond), 0) == nil {
		t.Fatal("expired early")
	}
	for _, delta := range []time.Duration{-1, queueLifetime, queueLifetime + time.Second} {
		if openSnapshot(f.box, sealed, f.started.Add(delta), 0) != nil {
			t.Fatal("accepted out-of-window snapshot")
		}
	}
	if openSnapshot(f.box, sealed, f.started, f.started.Unix()) != nil {
		t.Fatal("used expired credentials")
	}
	sealed[len(sealed)-1] ^= 1
	if err := os.WriteFile(path, sealed, 0600); err != nil {
		t.Fatal(err)
	}
	reserve(t, req)
}

func TestDisabledDisplayCannotInheritPermission(t *testing.T) {
	req, _ := fixture(t)
	t.Setenv("POCKETCASTS_UP_NEXT_CACHE", "")
	req = req.WithContext(ReadOnly(req.Context(), config.Config{}, Listing))
	r := Lookup(&http.Client{}, req, "123")
	body, fill := r.Body, r.Fill
	if fill != nil {
		fill.Close()
	}
	if r.State != Bypass || body != nil || fill != nil {
		t.Fatal("disabled display inherited a cache grant")
	}
}

func TestSupersededFillCannotResurrectSnapshot(t *testing.T) {
	req, _ := fixture(t)
	old := reserve(t, req)
	current := reserve(t, req)
	current.Save(response(req), []byte("new"))
	old.Save(response(req), []byte("old"))
	if got := Lookup(&http.Client{}, req, "1"); got.State != Hit || string(got.Body) != "new" {
		t.Fatal("old response won")
	}
	Invalidate()
	pending := reserve(t, req)
	Invalidate()
	pending.Save(response(req), []byte("late"))
	reserve(t, req)
}

func TestUncacheableResponses(t *testing.T) {
	for _, tc := range []string{"partial", "range", "short", "redirect", "rotation", "cancel", "slow", "no-store", "no-cache", "max-age=1", "large"} {
		t.Run(tc, func(t *testing.T) {
			req, _ := fixture(t)
			ctx, cancel := context.WithCancel(req.Context())
			defer cancel()
			f := reserve(t, req.WithContext(ctx))
			resp := response(req.Clone(ctx))
			body := []byte("episode")
			switch tc {
			case "partial":
				resp.StatusCode = 206
			case "range":
				resp.Header.Set("Content-Range", "bytes 0-6/11")
			case "short":
				resp.ContentLength = 100
			case "redirect":
				resp.Request.Response = &http.Response{}
			case "rotation":
				resp.Request.Header.Set("Authorization", "Bearer changed")
			case "cancel":
				cancel()
			case "slow":
				f.started = f.started.Add(-queueLifetime)
			case "large":
				body = make([]byte, maxBody+1)
			default:
				resp.Header.Add("Cache-Control", "private, "+tc)
			}
			f.Save(resp, body)
			reserve(t, req)
		})
	}
}

func TestUnsafeFilesBypassCache(t *testing.T) {
	for _, kind := range []string{"directory symlink", "leaf symlink", "permissions", "hardlink"} {
		t.Run(kind, func(t *testing.T) {
			req, path := fixture(t)
			dir := filepath.Dir(path)
			target := t.TempDir()
			if err := os.MkdirAll(filepath.Dir(dir), 0700); err != nil {
				t.Fatal(err)
			}
			if kind == "directory symlink" {
				if err := os.Symlink(target, dir); err != nil {
					t.Fatal(err)
				}
			} else if err := os.Mkdir(dir, 0700); err != nil {
				t.Fatal(err)
			}
			original := filepath.Join(target, "other")
			if err := os.WriteFile(original, []byte("keep"), 0600); err != nil {
				t.Fatal(err)
			}
			var err error
			switch kind {
			case "leaf symlink":
				err = os.Symlink(original, path)
			case "permissions":
				err = os.Chmod(dir, 0755)
			case "hardlink":
				err = os.Link(original, path)
			}
			if err != nil {
				t.Fatal(err)
			}
			if got := Lookup(&http.Client{}, req, "1"); got.State != Bypass || got.Body != nil || got.Fill != nil {
				t.Fatal("unsafe cache accepted")
			}
			Invalidate()
			if data, err := os.ReadFile(original); err != nil || string(data) != "keep" {
				t.Fatal("foreign file changed")
			}
		})
	}
}

func TestReplacedFileDuringDecode(t *testing.T) {
	for _, hit := range []bool{false, true} {
		req, path := fixture(t)
		f := reserve(t, req)
		f.Close()
		got, fill := currentRoot().lookupFile(listing, func([]byte) []byte {
			if err := os.Rename(path, path+".old"); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte("replacement"), 0600); err != nil {
				t.Fatal(err)
			}
			if hit {
				return []byte("obsolete")
			}
			return nil
		})
		if fill != nil {
			fill.Close()
		}
		if data, err := os.ReadFile(path); err != nil || string(data) != "replacement" || got != nil || fill != nil {
			t.Errorf("used or removed a replaced file (hit=%v)", hit)
		}
	}
}

func TestHTTPFreshness(t *testing.T) {
	for _, tc := range []string{"stale", "trailer", "changed header", "invalid age", "duplicate age"} {
		t.Run(tc, func(t *testing.T) {
			req, _ := fixture(t)
			f := reserve(t, req)
			resp := response(req.Clone(req.Context()))
			switch tc {
			case "stale":
				resp.Header.Set("Date", time.Now().Add(-time.Minute).UTC().Format(http.TimeFormat))
				resp.Header.Set("Cache-Control", "max-age=5")
			case "trailer":
				resp.Trailer = http.Header{"Cache-Control": {"no-store"}}
			case "changed header":
				resp.Request.Header.Set("Cookie", "other")
			case "invalid age":
				resp.Header.Set("Cache-Control", `max-age="20`)
			case "duplicate age":
				resp.Header.Set("Cache-Control", "max-age=10,max-age=20")
			}
			f.Save(resp, []byte("episode"))
			reserve(t, req)
		})
	}
}

func TestDirectoryReplacedDuringDecode(t *testing.T) {
	req, path := fixture(t)
	reserve(t, req).Close()
	dir := filepath.Dir(path)
	got, fill := currentRoot().lookupFile(listing, func([]byte) []byte {
		if err := os.Rename(dir, dir+".old"); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
		return []byte("obsolete")
	})
	if got != nil || fill != nil {
		t.Fatal("used a detached cache directory")
	}
}

func TestDetachedReservationIsNeverWritten(t *testing.T) {
	req, path := fixture(t)
	f := reserve(t, req)
	if err := os.Rename(path, path+".old"); err != nil {
		t.Fatal(err)
	}
	f.Save(response(req), []byte("late"))
	if info, err := os.Stat(path + ".old"); err != nil || info.Size() != 0 {
		t.Fatal("wrote to detached file")
	}
}

func TestMutableRequestCannotRebindFill(t *testing.T) {
	req, _ := fixture(t)
	f := reserve(t, req)
	req.Header.Set("Authorization", "Bearer replacement")
	f.Save(response(req), []byte("other account"))
	req.Header.Set("Authorization", "Bearer private-token")
	reserve(t, req)
}

func TestDisplayGrantCannotChangeRequestKind(t *testing.T) {
	req, _ := fixture(t)
	for _, tc := range []struct {
		display  Display
		revision string
	}{
		{Listing, "0"}, {Listing, ""}, {Listing, "bad"}, {Dashboard, "123"}, {LiveOnly, "0"},
	} {
		ctx := ReadOnly(req.Context(), config.Config{}, tc.display)
		got := Lookup(&http.Client{}, req.WithContext(ctx), tc.revision)
		if got.Fill != nil {
			got.Fill.Close()
		}
		if got.State != Bypass {
			t.Errorf("display %d with revision %q: got %d", tc.display, tc.revision, got.State)
		}
	}
}

func TestRequestTokenDoesNotImplyLegacySource(t *testing.T) {
	req, _ := fixture(t)
	fill := reserve(t, req)
	fill.Save(response(req), []byte("request-specific"))
	fill.Close()
	cfg := config.Config{APIHeaders: map[string]string{"Authorization": req.Header.Get("Authorization")}}
	result := Lookup(&http.Client{}, req.WithContext(ReadOnly(req.Context(), cfg, Listing)), "123")
	if result.Fill != nil {
		result.Fill.Close()
	}
	if result.State == Hit {
		t.Fatal("an injected token was mislabeled as a legacy config credential")
	}
}

func TestCacheLocationStaysWithOperation(t *testing.T) {
	req, path := fixture(t)
	names := NewNameCache(&http.Client{}, req)
	other := t.TempDir()
	t.Setenv("HOME", other)
	t.Setenv("XDG_CACHE_HOME", other)

	if got := reserve(t, req).file.Name(); got != path {
		t.Errorf("display reservation moved from %s to %s", path, got)
	}
	names.Merge(map[string]string{"a": "Alpha"}, nil)
	if _, err := os.Stat(filepath.Join(filepath.Dir(path), nameSlot)); err != nil {
		t.Errorf("title cache left its original directory: %v", err)
	}
	if got := NewNameCache(&http.Client{}, req).Lookup(); len(got) != 0 {
		t.Errorf("new root inherited another operation's titles: %v", got)
	}
	Invalidate()
	if _, err := os.Stat(path); err != nil {
		t.Errorf("invalidation crossed cache roots: %v", err)
	}
}

func TestDisplayPolicyExpiry(t *testing.T) {
	for _, tc := range []struct {
		name   string
		window time.Duration
		state  LookupState
	}{
		{"display deadline", 5 * time.Second, Reserved},
		{"credential deadline", 2 * time.Second, Bypass},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req, _ := fixture(t)
			start := time.Unix(1_800_000_000, 0)
			now := start
			p := systemPolicy()
			p.now = func() time.Time { return now }
			var cfg config.Config
			if tc.state == Bypass {
				cfg.Auth = config.AuthConfig{SessionKey: "fixture", ExpiresAt: start.Add(tc.window).Unix()}
			}
			req = req.WithContext(p.readOnly(req.Context(), cfg, Listing))
			fill := reserve(t, req)
			now = now.Add(time.Second)
			fill.Save(response(req), []byte("episode"))
			fill.Close()

			now = start.Add(tc.window - time.Nanosecond)
			if got := Lookup(&http.Client{}, req, "123"); got.State != Hit {
				t.Fatal("snapshot expired before its deadline")
			}
			now = start.Add(tc.window)
			got := Lookup(&http.Client{}, req, "123")
			if got.Fill != nil {
				got.Fill.Close()
			}
			if got.State != tc.state {
				t.Errorf("at the deadline got %v, want %v", got.State, tc.state)
			}
		})
	}
}

func TestInvalidateTargetsOnlyCurrentQueueSlots(t *testing.T) {
	req, path := fixture(t)
	pending := reserve(t, req)
	dash := req.WithContext(ReadOnly(req.Context(), config.Config{}, Dashboard))
	r := Lookup(&http.Client{}, dash, "0")
	if r.State != Reserved {
		t.Fatal("missing dashboard reservation")
	}
	r.Fill.Save(response(dash), []byte("dashboard"))
	r.Fill.Close()

	t.Setenv("POCKETCASTS_UP_NEXT_CACHE", "")
	names := NewNameCache(&http.Client{}, req)
	names.Merge(map[string]string{"a": "Alpha"}, nil)
	Invalidate()
	pending.Save(response(req), []byte("late"))
	for _, name := range []string{listing, dashboard} {
		if _, err := os.Stat(filepath.Join(filepath.Dir(path), name)); !os.IsNotExist(err) {
			t.Errorf("slot %s: %v", name, err)
		}
	}
	if got := NewNameCache(&http.Client{}, req).Lookup(); got["a"] != "Alpha" {
		t.Fatalf("disabling display caching or invalidating the queue lost titles: %v", got)
	}
}

func TestMutableClientsBypassWarmCaches(t *testing.T) {
	req, _ := fixture(t)
	fill := reserve(t, req)
	fill.Save(response(req), []byte("episode"))
	fill.Close()
	names := NewNameCache(&http.Client{}, req)
	names.Merge(map[string]string{"a": "Alpha"}, nil)
	client := &http.Client{Transport: http.DefaultTransport}
	if got := Lookup(client, req, "123"); got.State != Bypass {
		t.Fatal("custom transport reused a display")
	}
	if got := NewNameCache(client, req).Lookup(); len(got) != 0 {
		t.Fatalf("custom transport reused titles: %v", got)
	}
}
