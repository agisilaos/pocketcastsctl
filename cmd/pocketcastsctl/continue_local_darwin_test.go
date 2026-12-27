package main

import (
	"os"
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
		if code, _, stderr := cli.runForTest(t, []string{"local", "stop"}, ""); code != 0 {
			t.Errorf("stop %d %q", code, stderr)
		}
	}()
	code, out := cli.terminalCommand(t, 80, "2\n", "continue", "--local")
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
