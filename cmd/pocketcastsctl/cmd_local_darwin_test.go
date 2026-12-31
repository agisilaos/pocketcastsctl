package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"pocketcastsctl/internal/config"
	"pocketcastsctl/internal/localplayback"
	"pocketcastsctl/internal/pocketcasts"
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
	for _, args := range [][]string{{"play", "1"}, {"play"}} {
		code, out, errOut := newInvocation("pc").withPickerTerminal().runForTest(t, args, "1\n")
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
	for i, args := range [][]string{{"play", "--from-start", "1"}, {"play", "--from-start"}} {
		code, _, errOut := newInvocation("pc").withPickerTerminal().runForTest(t, args, "1\n")
		if code != 1 || !strings.Contains(errOut, "404") || mediaRequests.Load() != int32(i+1) {
			t.Errorf("%v: expected fallback media request, got code %d, stderr %q", args, code, errOut)
		}
	}
}

func TestLocalPauseResumeWithoutPlayback(t *testing.T) {
	for _, action := range []string{"pause", "resume"} {
		t.Run(action, func(t *testing.T) {
			t.Setenv(config.EnvConfigPath, filepath.Join(t.TempDir(), "config.json"))
			code, stdout, stderr := runForTest(t, []string{action}, "")
			if code != 1 || stdout != "" || !strings.Contains(stderr, map[string]string{"pause": "No local episode to pause.", "resume": "No paused local episode to resume."}[action]) {
				t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
			}
			if _, err := os.Stat(config.StatePath()); !os.IsNotExist(err) {
				t.Fatalf("expected no playback state, stat error=%v", err)
			}
		})
	}
}

func TestLocalMissingMediaAdvice(t *testing.T) {
	cli := newInvocation("pc")
	var diag strings.Builder
	cli.stderr = &diag
	_, code := cli.launchLocalEpisode(pocketcasts.UpNextEpisode{}, resumePlan{})
	if code != 1 || strings.Contains(diag.String(), "--raw") || !strings.Contains(diag.String(), "Web Player") {
		t.Errorf("exit %d, recovery %q", code, diag.String())
	}
}

func TestLocalTransitionWrite(t *testing.T) {
	for _, op := range []string{"pause", "resume"} {
		cli := newInvocation("pc")
		cli.setupEnvironmentForTest(t, false, false)
		var diag strings.Builder
		cli.stdout, cli.stderr = &shortWriter{limit: 1}, &diag
		calls := 0
		code := cli.runLocalPauseResume(op, op+"d", func(*localplayback.Controller, context.Context) (localplayback.Snapshot, error) {
			calls++
			return localplayback.Snapshot{}, nil
		})
		if code != 1 || calls != 1 || !strings.Contains(diag.String(), "status") {
			t.Errorf("%s exit %d, calls %d, diagnostic %q", op, code, calls, diag.String())
		}
	}
}

func TestLocalConfirmationWrite(t *testing.T) {
	cli := newInvocation("pc")
	cli.continueFixture(t, continueOne)
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	if err := os.WriteFile(filepath.Join(dir, "mpv"), []byte("#!/bin/sh\nexec /bin/sleep 8\n"), 0700); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if code, _, diag := cli.runForTest(t, []string{"stop"}, ""); code != 0 {
			t.Errorf("stop %d %q", code, diag)
		}
	}()
	diag := checkShortWrite(t, cli, []string{"play", "1"}, "p")
	if !strings.Contains(diag, "status") {
		t.Errorf("no state check: %q", diag)
	}
}

func TestContinueConfirmationWrite(t *testing.T) {
	for _, route := range []string{"Local", "Web Player"} {
		var diag strings.Builder
		out := &shortWriter{limit: 1}
		view := continueView{commandHost: commandHost{stdout: out, stderr: &diag}, width: 80, route: route}
		code := view.success(continueCandidate{}, false)
		if code != 1 || out.buf.Len() != 1 || !strings.Contains(diag.String(), io.ErrShortWrite.Error()) {
			t.Errorf("%s output %q, diagnostic %q", route, out.buf.String(), diag.String())
		}
	}
}
