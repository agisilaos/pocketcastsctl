package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"pocketcastsctl/internal/config"
)

func TestLocalSavedProgressRequiresMPV(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	if err := os.WriteFile(filepath.Join(dir, "afplay"), []byte("#!/bin/sh\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	var mediaRequests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/up_next/list" {
			mediaRequests.Add(1)
			http.NotFound(w, r)
			return
		}
		fmt.Fprintf(w, `{"episodes":[{"uuid":"%s","title":"Local Smoke","url":"http://%s/audio.mp3","playedUpTo":4250}]}`, smokeEpisodeUUID, r.Host)
	}))
	defer srv.Close()
	writeSmokeConfig(t, srv.URL)
	state := config.StatePath()
	if err := os.MkdirAll(filepath.Dir(state), 0700); err != nil {
		t.Fatal(err)
	}
	const existing = `{"pid":1234}`
	if err := os.WriteFile(state, []byte(existing), 0600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"local", "play", "1"}, {"local", "pick"}} {
		code, out, errOut := runForTest(t, args, "1\n")
		if code != 1 || strings.Contains(out, "playing (local)") || !strings.Contains(errOut, "1:10:50") || !strings.Contains(errOut, "mpv") || !strings.Contains(errOut, "--from-start") {
			t.Errorf("%v: code %d, stdout %q, stderr %q", args, code, out, errOut)
		}
		if mediaRequests.Load() != 0 {
			t.Fatal("attempted to fetch media without consent to restart")
		}
		if data, err := os.ReadFile(state); err != nil || string(data) != existing {
			t.Fatalf("existing playback state changed: %q, %v", data, err)
		}
	}

	// A 404 proves that the explicit restart reached fallback preparation
	// without actually launching audio.
	for i, args := range [][]string{{"local", "play", "--from-start", "1"}, {"local", "pick", "--from-start"}} {
		code, _, errOut := runForTest(t, args, "1\n")
		if code != 1 || !strings.Contains(errOut, "404") || mediaRequests.Load() != int32(i+1) {
			t.Errorf("%v: expected fallback media request, got code %d, stderr %q", args, code, errOut)
		}
	}
}

func TestLocalPauseResumeWithoutPlayback(t *testing.T) {
	for _, action := range []string{"pause", "resume"} {
		t.Run(action, func(t *testing.T) {
			t.Setenv(config.EnvConfigPath, filepath.Join(t.TempDir(), "config.json"))
			code, stdout, stderr := runForTest(t, []string{"local", action}, "")
			if code != 1 || stdout != "" || stderr != "local "+action+": nothing playing\n" {
				t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
			}
			if _, err := os.Stat(config.StatePath()); !os.IsNotExist(err) {
				t.Fatalf("expected no playback state, stat error=%v", err)
			}
		})
	}
}
