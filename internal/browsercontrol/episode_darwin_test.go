package browsercontrol

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"pocketcastsctl/internal/pocketcasts"
)

// Run the actual browser payloads in JavaScriptCore against a fake page.
// The page and the persistent player may point at different episodes.
func TestEpisodeSelection(t *testing.T) {
	const id = "11111111-1111-4111-8111-111111111111"
	const other = "22222222-2222-4222-8222-222222222222"
	const show = "33333333-3333-4333-8333-333333333333"
	const short = "https://play.pocketcasts.com/episode/" + id
	const canonical = "https://pocketcasts.com/podcast/show/" + show + "/test/" + id
	const player = "https://pocketcasts.com/podcasts/" + show + "/"
	const script = `#!/bin/sh
case "$5" in
 https://*) echo ok; exit;;
esac
if [ "$6" = click ]; then
 printf C >> "$LOG"
 page="$PAGE"
else
 printf V >> "$LOG"
 page="$AFTER"
fi
exec /usr/bin/osascript -l JavaScript -e "$page" -e "$5"
`
	installFakeOsa(t, script)
	c, err := New(Options{Browser: "chrome", URLContains: "pocketcasts.com"})
	if err != nil {
		t.Fatal(err)
	}
	page := func(url, active, doc string) string {
		return `var location={href:"` + url + `"}, navigation={currentEntry:{id:"` + doc + `"}};
const media = {paused:false, readyState:4, currentTime:12, duration:90};
const play = {
  getAttribute: name => name === "aria-label" ? "Play episode" : null,
  click() { if (this.clicked) throw Error("double click"); this.clicked = true; },
  closest: () => null, getClientRects: () => [1]
};
const link = {href:"` + player + active + `"};
const controls = {querySelectorAll: q => q === "a[href]" ? [link] : []};
const breadcrumb = {href:location.href, closest: () => null};
const buttons = [play];
const panel = {querySelectorAll(q) {
  if (q === "a[href]") return [breadcrumb];
  if (q === 'button[aria-label="Play episode"]') return buttons;
  return [];
}};
const heading = {parentElement:panel};
const document = {
  querySelector(q) {
    if (q === "audio.audio") return media;
    if (q === ".player-controls") return controls;
    if (q.startsWith(".player-controls button")) throw Error("used stale player");
    return null;
  },
  querySelectorAll: q => q.startsWith("h1") ? [heading] : []
};
`
	}
	for _, tc := range []struct {
		name, url, setup, after string
		wantCalls               string
	}{
		{"redirect", canonical, "", "", "CV"},
		{"short", short, "", "", "CV"},
		{"wrong episode", strings.Replace(canonical, id, other, 1), "", "", "C"},
		{"unrelated origin", strings.Replace(canonical, "pocketcasts.com", "example.org", 1), "", "", "C"},
		{"ID in query", canonical + "?episode=" + other, "", "", "C"},
		{"stale page content", canonical, "breadcrumb.href=link.href;", "", "C"},
		{"hidden", canonical, "play.getClientRects=()=>[];", "", "C"},
		{"persistent control only", canonical, "play.closest=()=>controls;", "", "C"},
		{"no episode link", canonical, "breadcrumb.href='https://pocketcasts.com/discover';", "", "C"},
		{"disabled", canonical, "play.disabled=true;", "", "C"},
		{"ambiguous buttons", canonical, "buttons.push(play);", "", "C"},
		{"wrong player after click", canonical, "", "link.href='" + player + other + "';", "CVV"},
		{"paused", canonical, "", "media.paused=true;", "CVV"},
		{"changed document", canonical, "", "navigation.currentEntry.id='second';", "CV"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			log := t.TempDir() + "/calls"
			t.Setenv("LOG", log)
			t.Setenv("PAGE", page(tc.url, other, "first")+tc.setup)
			t.Setenv("AFTER", page(tc.url, id, "first")+tc.after)
			target, err := c.NavigateForEpisode(t.Context(), pocketcasts.UpNextEpisode{UUID: id}, shareReply(func(*http.Request) (*http.Response, error) { return redirect(canonical), nil }))
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()
			_, err = target.Play(ctx)
			data, _ := os.ReadFile(log)
			calls := string(data)
			t.Logf("calls=%s err=%v", calls, err)
			if !strings.HasPrefix(calls, tc.wantCalls) || strings.Count(calls, "C") != 1 {
				t.Fatalf("calls=%s want prefix %s", calls, tc.wantCalls)
			}
			switch {
			case tc.wantCalls == "C":
				var miss interface{ ControlMissing() bool }
				if calls != "C" || !errors.As(err, &miss) || !miss.ControlMissing() {
					t.Fatalf("expected a safe miss, got %v", err)
				}
			case tc.after != "":
				if !errors.Is(err, ErrEpisodeUnconfirmed) {
					t.Fatalf("unverified click: %v", err)
				}
			case err != nil:
				t.Fatal(err)
			}
		})
	}
}
