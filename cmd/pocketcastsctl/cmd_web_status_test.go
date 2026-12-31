package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const richWebPlaybackSnapshotJSON = `{"state":"playing","episode_title":"Episode 7","podcast_title":"The Podcast","position_seconds":754,"duration_seconds":2700,"progress_percent":27.9}`

func setupWebStatusFakeOsa(t *testing.T, output string) string {
	t.Helper()
	t.Setenv("VERIFICATION", "")
	dir := t.TempDir()
	bin := filepath.Join(dir, "osascript")
	// The navigation script acknowledges the URL change separately from the
	// click or status result the fixture is asked to return.
	script := `#!/bin/sh
printf x >> "$0.calls"
case "$2" in
  *'set URL of t to newURL'*) echo ok ;;
  *) if [ "$6" != click ] && [ -n "$VERIFICATION" ]; then
       printf '%s' "$VERIFICATION"
     else
       printf '%s' "$OSASCRIPT_OUT"
     fi ;;
esac
`
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake osascript: %v", err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("OSASCRIPT_OUT", output)
	return bin + ".calls"
}

func TestWebStatusDetailsRendersHumanSnapshot(t *testing.T) {
	cli := newInvocation("pocketcastsctl")
	cli.setupWebActionFakeOsa(t, richWebPlaybackSnapshotJSON)

	code, stdout, stderr := cli.runForTest(t, []string{"web", "status"}, "")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0; stderr=%q", code, stderr)
	}
	want := strings.Join([]string{
		"Playing · Episode 7",
		"The Podcast",
		"12:34 / 45:00 (27.9%)",
		"",
	}, "\n")
	if stdout != want {
		t.Fatalf("unexpected details output\n--- want ---\n%s--- got ---\n%s", want, stdout)
	}
}

func TestWebStatusPlainOutputRemainsStateOnly(t *testing.T) {
	cli := newInvocation("pocketcastsctl")
	cli.setupWebActionFakeOsa(t, richWebPlaybackSnapshotJSON)

	for _, args := range [][]string{
		{"web", "status", "--plain"},
	} {
		code, stdout, stderr := cli.runForTest(t, args, "")
		if code != 0 {
			t.Fatalf("%v exit code = %d, want 0; stderr=%q", args, code, stderr)
		}
		if stdout != "playing\n" {
			t.Fatalf("%v output = %q, want state token only", args, stdout)
		}
	}
}

func TestWebStatusJSONIncludesPlaybackSnapshot(t *testing.T) {
	cli := newInvocation("pocketcastsctl")
	cli.setupWebActionFakeOsa(t, richWebPlaybackSnapshotJSON)

	code, stdout, stderr := cli.runForTest(t, []string{"web", "status", "--json"}, "")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0; stderr=%q", code, stderr)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, stdout)
	}
	want := map[string]any{
		"state":            "playing",
		"episode_title":    "Episode 7",
		"podcast_title":    "The Podcast",
		"position_seconds": float64(754),
		"duration_seconds": float64(2700),
		"progress_percent": float64(27.9),
	}
	for key, value := range want {
		if got[key] != value {
			t.Fatalf("%s = %#v, want %#v; payload=%#v", key, got[key], value, got)
		}
	}
}

func TestWebStatusPartialSnapshotPreservesState(t *testing.T) {
	cli := newInvocation("pocketcastsctl")
	cli.setupWebActionFakeOsa(t, `{"state":"paused"}`)

	code, stdout, stderr := cli.runForTest(t, []string{"web", "status", "--json"}, "")
	if code != 0 {
		t.Fatalf("JSON exit code = %d, want 0; stderr=%q", code, stderr)
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(stdout), &payload); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, stdout)
	}
	if len(payload) != 1 || payload["state"] != "paused" {
		t.Fatalf("partial JSON must omit unavailable details: %#v", payload)
	}

	code, stdout, stderr = cli.runForTest(t, []string{"web", "status"}, "")
	if code != 0 {
		t.Fatalf("details exit code = %d, want 0; stderr=%q", code, stderr)
	}
	for _, want := range []string{
		"Paused\n",
	} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("partial details missing %q:\n%s", want, stdout)
		}
	}

}

func TestWebTextOutputFailure(t *testing.T) {
	for _, tc := range []struct{ command, reply, prefix string }{
		{"web status --plain", richWebPlaybackSnapshotJSON, "play"},
		{"web status", richWebPlaybackSnapshotJSON, "Playing · Episode 7\nThe Podcas"},
	} {
		t.Run(tc.command, func(t *testing.T) {
			cli := newInvocation("pc")
			calls := cli.setupWebActionFakeOsa(t, tc.reply)
			args := strings.Fields(tc.command)
			checkWriteFailure(t, cli, args, 1)
			checkShortWrite(t, cli, args, tc.prefix)
			if got, err := os.ReadFile(calls); err != nil || string(got) != "xx" {
				t.Errorf("want one browser read per invocation, got %q, err=%v", got, err)
			}
		})
	}
}

func TestWebStatusNoEpisode(t *testing.T) {
	cli := newInvocation("pc")
	cli.setupWebActionFakeOsa(t, `{"state":"no_episode"}`)
	for _, tc := range []struct{ command, want string }{
		{"web status", "No episode selected."},
		{"web status --plain", "no_episode"},
		{"web status --json", `{"state":"no_episode"}`},
	} {
		code, out, diag := cli.runForTest(t, strings.Fields(tc.command), "")
		if strings.HasSuffix(tc.command, "--json") {
			var st map[string]any
			if err := json.Unmarshal([]byte(out), &st); err != nil {
				t.Fatal(err)
			}
			b, _ := json.Marshal(st)
			out = string(b)
		}
		if code != 0 || strings.TrimSpace(out) != tc.want || diag != "" {
			t.Errorf("%s: %d %q %q", tc.command, code, out, diag)
		}
	}
}
