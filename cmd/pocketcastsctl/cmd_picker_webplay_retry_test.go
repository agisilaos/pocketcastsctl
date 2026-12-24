package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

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
