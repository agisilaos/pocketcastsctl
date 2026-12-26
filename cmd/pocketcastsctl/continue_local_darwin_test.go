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
	t.Setenv("MPV_ARGS", filepath.Join(dir, "args"))
	if err := os.WriteFile(filepath.Join(dir, "mpv"), []byte(`#!/bin/sh
printf '%s\n' "$@" > "$MPV_ARGS"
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
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); {
		args, _ = os.ReadFile(os.Getenv("MPV_ARGS"))
		if strings.HasSuffix(string(args), "\n") {
			break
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
