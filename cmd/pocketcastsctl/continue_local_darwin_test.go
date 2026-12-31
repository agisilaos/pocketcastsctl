package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestContinueTerminalLocalStart(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	t.Setenv("NO_COLOR", "1")
	calls := cli.continueFixture(t, continueMany, strings.Replace(continueOne, "95", "180", 1))
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	argsPath := filepath.Join(dir, "args")
	t.Setenv("MPV_ARGS", argsPath)
	if err := os.WriteFile(filepath.Join(dir, "mpv"), []byte(`#!/bin/sh
set -e
printf '%s\n' "$@" > "$MPV_ARGS.tmp"
/bin/mv "$MPV_ARGS.tmp" "$MPV_ARGS"
exec /bin/sleep 8
`), 0700); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if code, _, stderr := cli.runForTest(t, []string{"stop"}, ""); code != 0 {
			t.Errorf("stop %d %q", code, stderr)
		}
	}()
	code, out := cli.terminalCommand(t, 80, "2\n", "continue")
	t.Logf("exit %d %q", code, out)
	var args []byte
	deadline := time.Now().Add(10 * time.Second)
	for {
		var err error
		args, err = os.ReadFile(argsPath)
		if err == nil {
			break
		}
		if !os.IsNotExist(err) || time.Now().After(deadline) {
			t.Fatalf("read fake mpv arguments: %v", err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !strings.Contains(string(args), "--start=180\n--\nhttps://example.invalid/a\n") {
		t.Fatalf("mpv %q", args)
	}
	if code != 0 || calls.Load() != 2 || !strings.HasSuffix(out, "\nContinuing One · Local\n30% played · 7m left\n") || strings.Contains(out, "playing (local)") {
		t.Fatalf("%d %q", code, out)
	}
}

// Exercise the complete command and player lifecycle against generated silence.
// Replace the synthetic queue URL before mpv can see any network address.
func TestMacBookmarkRoundTrip(t *testing.T) {
	if os.Getenv("POCKETCASTS_TEST_MPV") != "1" {
		t.Skip("set POCKETCASTS_TEST_MPV=1 to run the silent mpv fixture")
	}
	player, err := exec.LookPath("mpv")
	if err != nil {
		t.Fatal(err)
	}
	cli, path := savedPositionFixture(t, "")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	audio := filepath.Join(dir, "silent.pcm")
	if err := os.WriteFile(audio, make([]byte, 20*16000), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PLAYER", player)
	t.Setenv("AUDIO", audio)
	t.Setenv("PATH", dir)
	if err := os.WriteFile(filepath.Join(dir, "mpv"), []byte(`#!/bin/bash
set -eu
[[ "${!#}" = https://example.invalid/synthetic ]] || exit 1
exec "$PLAYER" --no-config --load-scripts=no --ao=null --demuxer=rawaudio --demuxer-rawaudio-rate=8000 --demuxer-rawaudio-channels=mono --demuxer-rawaudio-format=s16le "${@:1:$#-1}" "$AUDIO"
`), 0700); err != nil {
		t.Fatal(err)
	}
	run := func(command string) string {
		t.Helper()
		code, out, diag := cli.runForTest(t, strings.Fields(command), "")
		if code != 0 {
			t.Fatal(command, code, out, diag)
		}
		return out
	}
	defer cli.runForTest(t, []string{"stop"}, "")
	run("play 1")
	deadline := time.Now().Add(10 * time.Second)
	for {
		if _, err := os.Stat(path); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no bookmark")
		}
		time.Sleep(50 * time.Millisecond)
	}
	run("pause")
	if got := run("now --offline --json"); !strings.Contains(got, "paused") {
		t.Fatal(got)
	}
	run("resume")
	run("stop")
	if got := run("play 1 --dry-run"); !strings.Contains(got, "[from") {
		t.Fatal(got)
	}
	if got := run("continue"); !strings.Contains(got, "mpv start requested") {
		t.Fatal(got)
	}
	run("stop")
}
