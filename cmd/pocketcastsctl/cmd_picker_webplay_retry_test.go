package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"pocketcastsctl/internal/browsercontrol"
	"pocketcastsctl/internal/pocketcasts"
)

func TestWebPlayerStartupRetriesOnlyMissingControls(t *testing.T) {
	for _, tc := range []struct {
		name, reply          string
		wantCode, wantClicks int
	}{
		{"not ready", `{"clicked":false,"clickedLabel":""}`, 0, 2},
		{"conflicting flags", `{"clicked":true,"clicked":false,"clickedLabel":""}`, 1, 1},
		{"case alias", `{"clicked":true,"Clicked":false,"clickedLabel":""}`, 1, 1},
		{"absent label", `{"clicked":false}`, 1, 1},
		{"null label", `{"clicked":false,"clickedLabel":null}`, 1, 1},
		{"uncertain click", `{"clicked":true}`, 1, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setupWebActionFakeOsa(t, tc.reply)
			dir := t.TempDir()
			t.Setenv("CALLS", filepath.Join(dir, "calls"))
			t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
			const script = `#!/bin/sh
case "$5" in
 *clickedLabel*)
  if [ -f "$CALLS" ]; then echo '{"clicked":true,"clickedLabel":"Play"}'; else echo "$OSASCRIPT_OUT"; fi
  printf x >> "$CALLS";;
 *) echo ok;;
esac
`
			if err := os.WriteFile(filepath.Join(dir, "osascript"), []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			code := playEpisodeInWebPlayer(ctx, "chrome", "", "example.org", "https://example.org", pocketcasts.UpNextEpisode{UUID: "episode", Title: "Test"})
			calls, err := os.ReadFile(os.Getenv("CALLS"))
			if err != nil || len(calls) != tc.wantClicks || code != tc.wantCode {
				t.Fatalf("code=%d attempts=%d err=%v", code, len(calls), err)
			}
		})
	}
}

func TestDiaPlaybackCannotReplayAfterDispatch(t *testing.T) {
	for _, tc := range []struct{ name, reply string }{
		{"another matching tab", `{"state":"playing","documentID":"other"}`},
		{"missing identity", `{"state":"playing"}`},
		{"rolled back", `{"state":"paused","documentID":"original"}`},
		{"status resembling a miss", `{"clicked":false,"clickedLabel":""}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("PATH", dir)
			t.Setenv("CALLS", filepath.Join(dir, "calls"))
			t.Setenv("STATUS_REPLY", tc.reply)
			const script = `#!/bin/sh
case "$5" in
 *clickedLabel*)
   printf x >> "$CALLS"
   echo '{"clicked":true,"clickedLabel":"Play","before":"paused","after":"playing","documentID":"original"}';;
 *'const snapshot = '*) echo "$STATUS_REPLY";;
 *) echo ok;;
esac
`
			if err := os.WriteFile(filepath.Join(dir, "osascript"), []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			c, err := browsercontrol.New(browsercontrol.Options{Browser: "dia", URLContains: "example.org"})
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			if err := c.SetTabURL(ctx, "https://example.org/episode"); err != nil {
				t.Fatal(err)
			}
			if err := startPlayback(ctx, c); err == nil || ctx.Err() != nil {
				t.Fatalf("unexpected result %v (%v)", err, ctx.Err())
			}
			if calls, err := os.ReadFile(os.Getenv("CALLS")); err != nil || string(calls) != "x" {
				t.Fatalf("clicked %q: %v", calls, err)
			}
		})
	}
}
