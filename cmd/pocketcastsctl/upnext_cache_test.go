//go:build darwin || linux

package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"pocketcastsctl/internal/config"
)

func TestUpNextDisplayCacheBoundaries(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", home)
	t.Setenv("PATH", home)
	t.Setenv(config.EnvConfigPath, filepath.Join(home, "config.json"))
	t.Setenv(config.EnvAccessToken, "fixture-a")
	var calls, revision atomic.Int32
	var denied atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if denied.Load() {
			w.WriteHeader(401)
			return
		}
		if r.URL.Path != "/up_next/list" {
			if r.URL.Path != "/up_next/remove" && r.URL.Path != "/up_next/play_next" {
				t.Errorf("unexpected path %s", r.URL.Path)
			}
			revision.Add(1)
			fmt.Fprint(w, "{}")
			return
		}
		name := "Alpha"
		if r.Header.Get("Authorization") == "Bearer fixture-b" {
			name = "Beta"
		}
		fmt.Fprintf(w, `{"episodes":[{"uuid":"11111111-1111-4111-8111-111111111111","title":"%s%d","url":"https://example.invalid"},{"uuid":"22222222-2222-4222-8222-222222222222","title":"Other"}]}`, name, revision.Load())
	}))
	defer srv.Close()
	t.Setenv(config.EnvAPIBaseURL, srv.URL)
	check := func(command string, requests int32, contains string) {
		t.Helper()
		before := calls.Load()
		code, out, stderr := runForTest(t, strings.Fields(command), "\n")
		if code != 0 || !strings.Contains(out, contains) || calls.Load()-before != requests {
			t.Fatalf("%s: code=%d requests=%d output=%q err=%q", command, code, calls.Load()-before, out, stderr)
		}
	}
	const flag = "POCKETCASTS_UP_NEXT_CACHE"
	const ls = "queue api ls"
	t.Setenv(flag, "")
	check(ls, 1, "Alpha0")
	t.Setenv(flag, "true")
	check(ls, 1, "Alpha0")
	t.Setenv(flag, "1")
	check(ls, 1, "Alpha0")
	check(ls+" --json --search Alpha", 0, "Alpha0")
	check(ls+" --plain --limit 1", 0, "Alpha0")
	check("queue api shows --search Alpha --columns total", 0, "1\n")
	check("queue api stats --search Alpha --plain", 0, "total\t1\n")
	check("now --json", 1, "Alpha0")
	check("now --plain", 0, "Alpha0")
	revision.Add(1)
	check(ls+" --raw", 1, "Alpha1")
	check("now --verify-auth --json", 1, "verified")
	check("now --watch --max-updates 1", 1, "Alpha1")
	check("now --interactive", 1, "Alpha1")
	check("auth verify", 1, "")
	check("local play 1 --dry-run", 1, "Alpha1")
	check("queue api play 1 --dry-run", 1, "Alpha1")
	check("queue api move --dry-run 1 2", 1, "")
	t.Setenv(config.EnvAccessToken, "fixture-c")
	check("queue api stats --search Alpha --json", 1, `"total": 1`)
	check(ls, 0, "Alpha1")
	t.Setenv(config.EnvAccessToken, "fixture-b")
	check(ls, 1, "Beta1")
	check(ls, 0, "Beta1")
	check("now --json", 1, "Beta1")
	t.Setenv(flag, "")
	check("queue api add --uuid test", 1, "")
	t.Setenv(flag, "1")
	check(ls, 1, "Beta2")
	check("now --json", 1, "Beta2")
	check("queue api rm --force test", 1, "")
	check(ls, 1, "Beta3")
	check(ls, 0, "Beta3")
	denied.Store(true)
	code, _, _ := runForTest(t, []string{"auth", "verify"}, "")
	if code == 0 {
		t.Fatal("cached verification")
	}
	before := calls.Load()
	code, _, _ = runForTest(t, strings.Fields(ls), "")
	if code == 0 || calls.Load() == before {
		t.Fatal("reused a rejected credential")
	}
}

func TestInteractiveListingStaysLive(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", home)
	t.Setenv("PATH", home)
	t.Setenv(config.EnvConfigPath, filepath.Join(home, "config.json"))
	t.Setenv(config.EnvAccessToken, "fixture")
	t.Setenv("POCKETCASTS_UP_NEXT_CACHE", "1")
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			fmt.Fprint(w, `{"episodes":[{"uuid":"11111111-1111-4111-8111-111111111111","title":"obsolete"}]}`)
			return
		}
		fmt.Fprint(w, `{"episodes":[]}`)
	}))
	defer server.Close()
	t.Setenv(config.EnvAPIBaseURL, server.URL)
	if code, out, _ := runForTest(t, []string{"queue", "api", "ls"}, ""); code != 0 || !strings.Contains(out, "obsolete") {
		t.Fatal("listing failed")
	}
	code, out, err := runForTest(t, []string{"now", "--interactive"}, "1\n")
	if code != 0 || calls.Load() != 3 || strings.Contains(out, "obsolete") {
		t.Fatalf("interactive used stale data: %s %s", out, err)
	}
}
