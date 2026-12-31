package browsercontrol

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestChromeScriptsCompile(t *testing.T) {
	if _, err := os.Stat("/Applications/Google Chrome.app"); err != nil {
		t.Skip("Chrome not installed")
	}
	testAppleScriptsCompile(t, "Google Chrome", []appleScriptCompileCase{
		{"page JavaScript", appleScriptChromium}, {"set URL", appleScriptChromiumSetURL}, {"list URLs", appleScriptChromiumListURLs},
	})
}

// Use the system descriptor encoder/decoder without sending anything to a browser.
func TestChromeEvents(t *testing.T) {
	loaded := loadEvents()
	if loaded == nil {
		t.Fatal("Apple Event Manager unavailable")
	}
	const catalog = `'----':[[{'URL ':TEXT("https://other"),'ID  ':TEXT("3")}],[{'URL ':TEXT("https://Example/test"),'ID  ':TEXT("7")},{'URL ':TEXT("https://example/second"),'ID  ':TEXT("8")}]]`
	const payload = "unicode π ' @ : {} \""
	for _, tc := range []struct {
		name   string
		op     operation
		needle string
		fail   bool
		sends  int
		want   string
	}{
		{"ordered URLs", listTabs, "", false, 1, `["https://other","https://Example/test","https://example/second"]`},
		{"evaluate", evaluate, "example", false, 4, "ok"},
		{"navigate", navigate, "example", false, 3, "7"},
		{"single tab", evaluate, "other", false, 2, "ok"},
		{"no match", evaluate, "absent", false, 1, "No tab found"},
		{"no replay on timeout", evaluate, "other", true, 2, "-1712"},
		{"click timeout", click, "other", true, 2, "-1712"},
		{"navigation timeout", navigate, "other", true, 2, "-1712"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := *loaded
			calls := 0
			a.send = func(event, reply *descriptor, mode int32, ticks int64) int32 {
				calls++
				format := catalog
				if calls > 1 {
					format = `'----':TEXT("ok")`
					if calls == tc.sends {
						key := "JvSc"
						if tc.op == navigate {
							key = "data"
						}
						want := payload
						if tc.op == click {
							want = guardClick(payload, "https://other")
						}
						if got, ok := a.text(event, key); !ok || got != want {
							t.Fatalf("payload %q", got)
						}
						if tc.fail {
							return -1712
						}
					}
				}
				return a.build(fourCC("aevt"), fourCC("ansr"), fourCC("bund"), "test", 4, -1, 0, reply, 0, format)
			}
			result := a.chrome(context.Background(), browserRequest{op: tc.op, needle: tc.needle, payload: payload})
			if !result.handled || calls != tc.sends {
				t.Fatalf("handled=%v sends=%d err=%v", result.handled, calls, result.err)
			}
			if tc.fail || tc.needle == "absent" {
				if result.err == nil || !strings.Contains(result.err.Error(), tc.want) {
					t.Fatalf("error %v", result.err)
				}
			} else if result.err != nil || result.value != tc.want {
				t.Fatalf("result %+v", result)
			}
		})
	}
}

func TestChromeReusesExactPlaybackURL(t *testing.T) {
	a := *loadEvents()
	const url = "https://pocketcasts.com/podcast/show/id/test/episode"
	calls := 0
	a.send = func(event, reply *descriptor, mode int32, ticks int64) int32 {
		calls++
		if calls > 1 {
			t.Fatal("reloaded the selected episode")
		}
		return a.build(fourCC("aevt"), fourCC("ansr"), fourCC("bund"), "test", 4, -1, 0, reply, 0, `'----':[[{'URL ':TEXT("`+url+`"),'ID  ':TEXT("7")}]]`)
	}
	result := a.chrome(t.Context(), browserRequest{op: navigate, needle: "pocketcasts.com", payload: url})
	if !result.handled || result.err != nil || result.value != "7" || calls != 1 {
		t.Fatalf("unexpected result %+v", result)
	}
}

func TestChromeCancellationBeforeSend(t *testing.T) {
	a := *loadEvents()
	a.send = func(*descriptor, *descriptor, int32, int64) int32 { t.Fatal("sent after cancellation"); return 0 }
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if out := a.chrome(ctx, browserRequest{op: evaluate}); out.err != context.Canceled || !out.handled {
		t.Fatal("unexpected success")
	}
}

// Chrome exposes the new tab URL before the old document has been replaced.
func TestChromePendingNavigationDoesNotClickPreviousEpisode(t *testing.T) {
	a := *loadEvents()
	a.send = func(event, reply *descriptor, mode int32, ticks int64) int32 {
		format := `'----':[[{'URL ':TEXT("https://player/new"),'ID  ':TEXT("7")}]]`
		if js, exists := a.text(event, "JvSc"); exists {
			const page = `var location={href:"https://player/old"};
  var document={querySelector:function(){return {click:function(){throw Error("clicked old episode")}}}};`
			out, err := exec.Command("/usr/bin/osascript", "-l", "JavaScript", "-e", page, "-e", js).CombinedOutput()
			if err != nil || !strings.Contains(string(out), `"clicked":false`) {
				t.Fatalf("old page: %v %s", err, out)
			}
			format = `'----':TEXT("ok")`
		}
		return a.build(fourCC("aevt"), fourCC("ansr"), fourCC("bund"), "test", 4, -1, 0, reply, 0, format)
	}
	result := a.chrome(context.Background(), browserRequest{op: click, needle: "player", payload: jsClickByAriaLabels(actionLabels(ActionPlay))})
	if result.value != "ok" {
		t.Fatalf("result %+v", result)
	}
}

func TestPlayStaysOnNavigatedTab(t *testing.T) {
	tabs := []chromeTab{{1, 1, 17, "https://player/episode/old"}, {2, 1, 42, "https://player/episode/new"}}
	dest := &playDestination{url: "https://player/episode/new", chromeTabID: new(42)}
	if tab, _, ok := matchTab(tabs, "player", dest); !ok || tab.id != 42 {
		t.Fatalf("selected %+v", tab)
	}
	if _, _, ok := matchTab(tabs[:1], "player", dest); ok {
		t.Fatal("retargeted after tab closed")
	}
	if _, _, ok := matchTab(tabs, "other", dest); ok {
		t.Fatal("ignored original URL filter")
	}
}

func TestOnlySettledChromeMissesCanBeConfirmed(t *testing.T) {
	a := *loadEvents()
	const record = `{'URL ':TEXT("https://other"),'ID  ':TEXT("3"),'ldng':TEXT("false")}`
	lookup := func(row string) error {
		a.send = func(event, reply *descriptor, mode int32, ticks int64) int32 {
			return a.build(fourCC("aevt"), fourCC("ansr"), fourCC("bund"), "test", 4, -1, 0, reply, 0, `'----':[[`+row+`]]`)
		}
		return a.chrome(context.Background(), browserRequest{op: evaluate, needle: "absent"}).err
	}
	first, ok := lookup(record).(interface{ SameSettledTabs(error) bool })
	if !ok || !first.SameSettledTabs(lookup(record)) {
		t.Fatal("stable inventory not recognized")
	}
	newTab := strings.Replace(record, "https://other", "chrome://newtab/", 1)
	idle, ok := lookup(newTab).(*settledTabMiss)
	if !ok || !idle.SameSettledTabs(lookup(newTab)) || idle.SameSettledTabs(lookup(strings.Replace(newTab, "false", "true", 1))) || idle.SameSettledTabs(lookup(record)) {
		t.Fatal("only unchanged, loaded New Tab pages should confirm absence")
	}
	if strings.Contains(fmt.Sprintf("%#v", first), "other") {
		t.Fatal("unrelated URL in diagnostics")
	}
	for _, row := range []string{
		"",
		`{'URL ':TEXT("https://other"),'ID  ':TEXT("3")}`,
		strings.Replace(record, "false", "true", 1),
		strings.Replace(record, "false", "unknown", 1),
		strings.Replace(record, "https://other", "about:blank", 1),
		record + "," + strings.Replace(record, "false", "true", 1),
		record + "],[",
		record + "," + record,
		strings.Replace(record, "https://other", "invalid", 1),
		strings.Replace(record, "https://other", "about:blank#initial", 1),
	} {
		err := lookup(row)
		if miss, ok := err.(interface{ TabMissing() bool }); !ok || !miss.TabMissing() {
			t.Fatalf("untyped tab miss: %v", err)
		}
		if _, stable := err.(*settledTabMiss); err == nil || stable {
			t.Errorf("accepted uncertain inventory %q", row)
		}
	}
	for _, row := range []string{strings.Replace(record, `"3"`, `"4"`, 1), strings.Replace(record, "other", "different", 1)} {
		if first.SameSettledTabs(lookup(row)) {
			t.Errorf("accepted changed inventory %q", row)
		}
	}
}

func TestChromeInventoryFailurePolicy(t *testing.T) {
	for _, tc := range []struct {
		name     string
		status   int32
		reply    string
		terminal bool
	}{
		{"timeout", -1712, "", true},
		{"user canceled", -128, "", true},
		{"wait canceled", -1711, "", true},
		{"permission", -1743, "", true},
		{"consent", -1744, "", true},
		{"reply timeout", 0, `'errn':-1712,'errs':TEXT("late")`, true},
		{"reply permission", 0, `'errn':-1743`, true},
		{"reply consent", 0, `'errn':-1744`, true},
		{"reply canceled", 0, `'errn':-128`, true},
		{"unrelated reply", 0, `'errn':-1708,'errs':TEXT("unsupported")`, false},
		{"not running", -600, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, op := range []operation{listTabs, evaluate, click, navigate} {
				a := *loadEvents()
				calls := 0
				a.send = func(e, r *descriptor, _ int32, _ int64) int32 {
					calls++
					if tc.status != 0 {
						return tc.status
					}
					return a.build(fourCC("aevt"), fourCC("ansr"), fourCC("bund"), "test", 4, -1, 0, r, 0, tc.reply)
				}
				out := a.chrome(context.Background(), browserRequest{op: op})
				if calls != 1 || out.handled != tc.terminal || (out.err != nil) != tc.terminal {
					t.Fatalf("op %d calls %d result %+v", op, calls, out)
				}
			}
		})
	}
}

func TestChromeInventoryCanceledDuringSend(t *testing.T) {
	for _, op := range []operation{listTabs, click, navigate} {
		ctx, cancel := context.WithCancel(context.Background())
		a := *loadEvents()
		a.send = func(e, r *descriptor, _ int32, _ int64) int32 { cancel(); return -600 }
		out := a.chrome(ctx, browserRequest{op: op})
		cancel()
		if !out.handled || out.err != context.Canceled {
			t.Fatalf("op %d result %+v", op, out)
		}
	}
}

// Simulate the deadline passing before the context timer runs.
type expiredChromeDeadline struct{ context.Context }

func (expiredChromeDeadline) Deadline() (time.Time, bool) { return time.Unix(1, 0), true }

func TestChromeExpiredDeadlineDoesNotSend(t *testing.T) {
	a := *loadEvents()
	a.send = func(*descriptor, *descriptor, int32, int64) int32 { t.Fatal("expired request dispatched"); return 0 }
	out := a.chrome(expiredChromeDeadline{context.Background()}, browserRequest{op: click})
	if !out.handled || out.err != context.DeadlineExceeded {
		t.Fatalf("result %+v", out)
	}
}
