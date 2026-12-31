package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"pocketcastsctl/internal/browsercontrol"
	"pocketcastsctl/internal/pocketcasts"
)

func TestWebPlayerStartupRetriesOnlyMissingControls(t *testing.T) {
	cli := newInvocation("pocketcastsctl")
	cli.shareTransport = fakeShare{}

	for _, tc := range []struct {
		name, reply string
		wantCode    int
		wantCalls   string
	}{
		{"not ready", `{"clicked":false,"clickedLabel":""}`, 0, "NPPV"},
		{"conflicting flags", `{"clicked":true,"clicked":false,"clickedLabel":""}`, 1, "NP"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			previous := cli.applicationAvailable
			t.Cleanup(func() { cli.applicationAvailable = previous })
			cli.applicationAvailable = func(app string) bool { return app == "Google Chrome" }
			t.Setenv("FIRST_REPLY", tc.reply)
			dir := t.TempDir()
			t.Setenv("CALLS", filepath.Join(dir, "calls"))
			t.Setenv("PATH", dir)
			const script = `#!/bin/sh
case "$5" in
 https://pocketcasts.com/podcast/*)
  printf N >> "$CALLS"
  echo ok;;
 *clickedLabel*)
  if [ "$6" != click ]; then printf V >> "$CALLS"; echo '{"playing":true,"documentID":"page"}'; exit; fi
  printf P >> "$CALLS"
  read -r calls < "$CALLS" || :
  if [ "$calls" = NP ]; then printf '%s' "$FIRST_REPLY"; else echo '{"clicked":true,"clickedLabel":"Play episode","documentID":"page"}'; fi;;
 *) exit 1;;
esac
`
			if err := os.WriteFile(filepath.Join(dir, "osascript"), []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
			defer cancel()
			web := webControlFlags{browser: "chrome", urlContains: "pocketcasts.com"}
			code := cli.playEpisodeInWebPlayer(ctx, web, pocketcasts.UpNextEpisode{UUID: continueA, Title: "Test"})
			calls, err := os.ReadFile(os.Getenv("CALLS"))
			if err != nil || string(calls) != tc.wantCalls || code != tc.wantCode || ctx.Err() != nil {
				t.Fatalf("code=%d calls=%q (N=navigate, P=Play, V=verify) err=%v context=%v", code, calls, err, ctx.Err())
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
 *'const snapshot = '*) printf s >> "$CALLS"; echo "$STATUS_REPLY";;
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
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
				defer cancel()
				destination, err := c.NavigateForPlayback(ctx, "https://example.org/episode")
				if err != nil {
					t.Fatal(err)
				}
				if err := startPlayback(ctx, destination); err == nil || ctx.Err() != nil {
					t.Fatalf("unexpected result %v (%v)", err, ctx.Err())
				}
			})
			if calls, err := os.ReadFile(os.Getenv("CALLS")); err != nil || !strings.HasPrefix(string(calls), "xs") || strings.Count(string(calls), "x") != 1 {
				t.Fatalf("calls=%q (x=click, s=status): %v", calls, err)
			}
		})
	}
}
