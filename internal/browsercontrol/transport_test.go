package browsercontrol

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestScriptBrowserRoutes(t *testing.T) {
	dir := t.TempDir()
	const script = `#!/bin/sh
set -eu
[ "$1" = -e ] && [ "$3" = "$APP" ] || exit 1
case "$2" in *"using terms from application \"$DICTIONARY\""*) ;; *) exit 2;; esac
if [ "$#" = 3 ]; then echo '["https://example.test/"]'; exit; fi
[ "$4" = example.test ] || exit 3
case "$5" in
  *"const snapshot ="*) echo '{"state":"paused"}' ;;
  *clickedLabel*) echo '{"clicked":true,"clickedLabel":"Next"}' ;;
  *querySelectorAll*) echo '[{"title":"Test","href":"https://example.test/episode"}]' ;;
  'https://example.test/?q="two words"') echo ok ;;
  *) exit 4 ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "osascript"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	for _, tc := range []struct{ name, override, app, dictionary string }{
		{"chrome", "", "Google Chrome", "Google Chrome"},
		{"brave", "", "Brave Browser", "Google Chrome"},
		{"edge", "", "Microsoft Edge", "Google Chrome"},
		{"arc", "", "Arc", "Google Chrome"},
		{"chromium", "My Browser", "My Browser", "Google Chrome"},
		{"chrome", "Other App", "Other App", "Google Chrome"},
		{"safari", "", "Safari", "Safari"},
		{"dia", "", "Dia", "Dia"},
	} {
		t.Run(tc.app, func(t *testing.T) {
			t.Setenv("APP", tc.app)
			t.Setenv("DICTIONARY", tc.dictionary)
			c, err := New(Options{Browser: tc.name, BrowserApp: tc.override, URLContains: "example.test"})
			if err != nil {
				t.Fatal(err)
			}
			ctx := context.Background()
			if st, err := c.Status(ctx); err != nil || st.State != PlaybackStatePaused {
				t.Fatalf("status %+v %v", st, err)
			}
			if got, err := c.Do(ctx, ActionNext); err != nil || got.Label != "Next" {
				t.Fatalf("action %+v %v", got, err)
			}
			if got, err := c.QueueList(ctx); err != nil || len(got) != 1 || got[0].Title != "Test" {
				t.Fatalf("queue %+v %v", got, err)
			}
			if _, err := c.NavigateForPlayback(ctx, `https://example.test/?q="two words"`); err != nil {
				t.Fatal(err)
			}
			if got, err := c.TabURLs(ctx); err != nil || len(got) != 1 || got[0] != "https://example.test/" {
				t.Fatalf("tabs %+v %v", got, err)
			}
		})
	}
}
