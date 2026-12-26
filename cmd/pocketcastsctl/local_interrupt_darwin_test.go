package main

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestLocalPlayInterruptWorker(t *testing.T) {
	if os.Getenv("POCKETCASTS_TEST_INTERRUPT_PLAY") != "1" {
		t.Skip("subprocess helper")
	}
	t.Setenv("PLAY_CLI_PID", strconv.Itoa(os.Getpid()))
	os.Exit(newInvocation(os.Args[0]).run([]string{"local", "play", "1"}))
}

func localPlayCommand(t *testing.T) *exec.Cmd {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestLocalPlayInterruptWorker$")
	cmd.Env = append(os.Environ(), "POCKETCASTS_TEST_INTERRUPT_PLAY=1")
	return cmd
}

func TestLocalPlayInterruptAfterLaunchKeepsPlayerControllable(t *testing.T) {
	cli := newInvocation("pocketcastsctl")
	cli.continueFixture(t, continueOne)
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	marker := filepath.Join(dir, "player.pid")
	t.Setenv("PLAYER_MARKER", marker)
	// Interrupt only the launching CLI, from inside the newly started player.
	// The short lifetime also bounds cleanup if the CLI loses the player.
	mpv := filepath.Join(dir, "mpv")
	if err := os.WriteFile(mpv, []byte(`#!/bin/sh
[ "$1" = warmup ] && exit 0
[ "$PPID" = "$PLAY_CLI_PID" ] || exit 1
kill -INT "$PPID" || exit 1
echo $$ > "$PLAYER_MARKER"
exec /bin/sleep 5
`), 0700); err != nil {
		t.Fatal(err)
	}
	// Avoid first-execution checks delaying the script past startup on macOS.
	if err := exec.Command(mpv, "warmup").Run(); err != nil {
		t.Fatal(err)
	}
	cmd := localPlayCommand(t)
	output, playErr := cmd.CombinedOutput()
	code, status, stderr := cli.runForTest(t, []string{"local", "status", "--plain"}, "")
	stopCode, _, stopErr := cli.runForTest(t, []string{"local", "stop"}, "")
	raw, err := os.ReadFile(marker)
	if err != nil {
		t.Fatalf("player did not interrupt CLI: %v (play: %v %s)", err, playErr, output)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil || pid <= 1 {
		t.Fatalf("invalid player PID %q", raw)
	}
	// A stopped player can briefly remain as a zombie until it is reaped.
	for deadline := time.Now().Add(500 * time.Millisecond); time.Now().Before(deadline); {
		if errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
		t.Fatalf("player %d survived local stop (exit %d, %s) after interrupted play (%v), status: %s", pid, stopCode, stopErr, playErr, status)
	}
	if playErr != nil || code != 0 || !strings.Contains(status, "status\tplaying\n") || stopCode != 0 {
		t.Fatalf("play: %v %s, status: %d %q %s, stop: %d %s", playErr, output, code, status, stderr, stopCode, stopErr)
	}
}

func TestLocalPlayInterruptDuringDownloadExitsQuietly(t *testing.T) {
	started := make(chan struct{})
	media := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
	}))
	defer media.Close()
	// Exercise download cancellation with an unplayed episode. Saved
	// progress requires mpv and would stop before the first media request.
	cli := newInvocation("pocketcastsctl")
	cli.continueFixture(t, `{"episodes":[{"uuid":"`+continueA+`","title":"One","url":"`+media.URL+`/private.mp3"}]}`)
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	if err := os.WriteFile(filepath.Join(dir, "afplay"), []byte("#!/bin/sh\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	cmd := localPlayCommand(t)
	var output bytes.Buffer
	cmd.Stdout, cmd.Stderr = &output, &output
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
		if err := cmd.Process.Signal(os.Interrupt); err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("download did not start")
	}
	err := cmd.Wait()
	if cmd.ProcessState.ExitCode() != 130 || strings.Contains(output.String(), "private.mp3") {
		t.Fatalf("interrupted download: %v, output %q", err, output.String())
	}
}
