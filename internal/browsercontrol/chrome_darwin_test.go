package browsercontrol

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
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
						if got, ok := a.text(event, key); !ok || got != payload {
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

func TestChromeCancellationBeforeSend(t *testing.T) {
	a := *loadEvents()
	a.send = func(*descriptor, *descriptor, int32, int64) int32 { t.Fatal("sent after cancellation"); return 0 }
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, ok := a.tabs(ctx, true); ok {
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

func TestAppleEventTimeoutABI(t *testing.T) {
	// AEMach.h declares timeOutInTicks as a signed C long.
	if _, ok := any(loadEvents().send).(func(*descriptor, *descriptor, int32, int64) int32); !ok {
		t.Fatal("AESendMessage timeout must be a Darwin long")
	}
}

func TestPlayStaysOnNavigatedTab(t *testing.T) {
	tabs := []chromeTab{{1, 1, 17, "https://player/episode/old"}, {2, 1, 42, "https://player/episode/new"}}
	dest := &playDestination{"https://player/episode/new", 42}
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
