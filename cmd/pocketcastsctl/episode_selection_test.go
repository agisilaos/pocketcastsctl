package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"pocketcastsctl/internal/config"
	"pocketcastsctl/internal/pocketcasts"
)

func selectionFixture(t *testing.T) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/up_next/list" {
			t.Errorf("unexpected request %s", r.URL.Path)
			w.WriteHeader(404)
			return
		}
		fmt.Fprint(w, `{"episodes":[
 {"uuid":"abcdefab-1111-1111-1111-111111111111","url":"https://example.invalid/audio","title":"Weather"},
 {"uuid":"abcdefab-2222-2222-2222-222222222222","url":"https://example.invalid/audio","title":"Design Engineering","playedUpTo":95},
 {"uuid":"12345678-3333-3333-3333-333333333333","url":"https://example.invalid/audio","title":"Design"},
 {"uuid":"00000001-4444-4444-4444-444444444444","url":"https://example.invalid/audio","title":"1984"},
 {"uuid":"ff123456-5555-5555-5555-555555555555","url":"https://example.invalid/audio","title":"-Intro"},
 {"uuid":"bb123456-6666-6666-6666-666666666666","url":"https://example.invalid/audio","title":"--local"}
 ]}`)
	}))
	t.Cleanup(srv.Close)
	t.Setenv(config.EnvConfigPath, filepath.Join(t.TempDir(), "config.json"))
	t.Setenv(config.EnvAccessToken, "test-token")
	t.Setenv(config.EnvAPIBaseURL, srv.URL)
	t.Setenv("POCKETCASTS_UP_NEXT_CACHE", "")
}

func TestPlayTitleRoutes(t *testing.T) {
	selectionFixture(t)
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"play", "Design ENG", "--dry-run"}, "in web player: Design Engineering (abcdefab-2222"},
		{[]string{"play", "--local", "  engineering  ", "--dry-run"}, "local audio: Design Engineering (abcdefab-2222"},
		{[]string{"local", "play", "Design Engineering", "--dry-run"}, "[from 1:35]"},
		{[]string{"queue", "api", "play", "design", "--dry-run"}, "in web player: Design (12345678"},
		{[]string{"play", "2", "--dry-run"}, "Design Engineering"},
		{[]string{"play", "--local", "12345678", "--dry-run"}, "Design (12345678"},
		{[]string{"play", "id:00000001", "--dry-run"}, "1984"},
		{[]string{"play", "--local", "title:1984", "--dry-run"}, "1984"},
		{[]string{"play", "--dry-run", "--", "-Intro"}, "-Intro"},
		{[]string{"play", "--local", "ABCDEFAB-222", "--dry-run", "--from-start"}, "Design Engineering"},
		{[]string{"play", "1", "--search", "design", "--dry-run"}, "Design Engineering"},
		{[]string{"play", "index:2", "--search", "design", "--dry-run"}, "Design Engineering"},
		{[]string{"play", "--browser", "chrome", "--dry-run", "--", "--local"}, "in web player: --local"},
		{[]string{"play", "--local", "--dry-run", "--", "--local"}, "local audio: --local"},
		{[]string{"play", "id:1234", "--search", "design", "--dry-run"}, "in web player: Design (12345678"},
		{[]string{"play", "abcdefab-2222-2222-2222-222222222222", "--search", "design", "--dry-run"}, "in web player: Design Engineering"},
		{[]string{"play", "index:3", "--search", "design", "--dry-run"}, "in web player: Design (12345678"},
		{[]string{"play", "index:00000002", "--dry-run"}, "in web player: Design Engineering"},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			code, out, errOut := runForTest(t, tc.args, "")
			if code != 0 || errOut != "" || !strings.Contains(out, tc.want) || (strings.Contains(strings.Join(tc.args, " "), "--from-start") && strings.Contains(out, "[from")) {
				t.Fatalf("%d %q %q", code, out, errOut)
			}
		})
	}
}

func TestPlayRejectsAmbiguousSelectors(t *testing.T) {
	selectionFixture(t)
	for _, tc := range []struct{ sel, want string }{
		{"abcdefab", "ambiguous episode ID"}, {"00000001", "ambiguous selector"},
		{"desi", "queue positions 2, 3"}, {"title:", "empty title"}, {"id:", "empty selector"},
		{"index:0", "no matching queue position"}, {"9", "index out of range"}, {"missing", "no episode matches"},
	} {
		for _, route := range [][]string{{"play"}, {"play", "--local"}} {
			args := append(route, tc.sel, "--dry-run")
			code, out, errOut := runForTest(t, args, "2\n")
			if code != 2 || out != "" || !strings.Contains(errOut, tc.want) {
				t.Errorf("%v: %d %q %q", args, code, out, errOut)
			}
		}
	}
	// No dry run and piped stdin: a partial match must not consume input or act.
	for _, route := range [][]string{{"play", "desi"}, {"play", "--local", "desi"}} {
		code, out, errOut := runForTest(t, route, "2\n")
		if code != 2 || out != "" || !strings.Contains(errOut, "ambiguous title") {
			t.Fatalf("%v: %d %q %q", route, code, out, errOut)
		}
	}
}

func TestFilteredQueueNumbersAndHiddenCollision(t *testing.T) {
	selectionFixture(t)
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"queue", "--search", "1984"}, " 4. 1984  (00000001-4444-4444-4444-444444444444)"},
		{[]string{"queue", "--search", "Engineering", "--limit", "1"}, " 2. Design Engineering  (abcdefab-2222-2222-2222-222222222222)"},
		{[]string{"queue", "api", "ls", "--plain", "--search", "design"}, "2\tDesign Engineering\tabcdefab-2222-2222-2222-222222222222\t\n3\tDesign\t12345678\t\n"},
	} {
		code, out, errOut := runForTest(t, tc.args, "")
		if code != 0 || errOut != "" || !strings.HasPrefix(out, tc.want) {
			t.Fatalf("%v: %d %q %q", tc.args, code, out, errOut)
		}
	}
}

func TestPlaybackReferenceSafety(t *testing.T) {
	rows := queueOccurrences([]pocketcasts.UpNextEpisode{
		{UUID: "ab123456-aaaa", Title: "deadbeef"},
		{UUID: "ab123456-aaaa", Title: "Another"},
		{UUID: "b1234567-bbbb", Title: "DEADBEEF reports"},
	})
	for _, sel := range []string{"AB12", "ab123456-aaaa", "1", "index:1"} {
		got, err := selectEpisode(rows, sel)
		if err != nil || got.QueueIndex != 0 {
			t.Fatalf("%s: %+v %v", sel, got, err)
		}
	}
	if _, err := selectEpisode(rows, "Another"); err == nil {
		t.Fatal("title accepted by reorder selector")
	}
	if _, _, err := systemHost().selectPlayback(rows, rows, "deadbeef", true); err == nil {
		t.Fatal("stale ID became a title")
	}
	if got, _, err := systemHost().selectPlayback(rows, rows, "title:deadbeef", true); err != nil || got.QueueIndex != 0 {
		t.Fatal(got, err)
	}
	if _, _, err := systemHost().selectPlayback(rows, rows, "title:AB12", true); err == nil {
		t.Fatal("forced title matched an ID")
	}
}

// Interrupt just the targeted row or prompt. A later write could succeed.
type selectionWriteFailure struct {
	at  string
	err error
}

func (w selectionWriteFailure) Write(p []byte) (int, error) {
	if strings.Contains(string(p), w.at) {
		return len(p) - 1, w.err
	}
	return len(p), nil
}

func TestTitlePromptRequiresCompleteOutput(t *testing.T) {
	rows := []queueOccurrence{{QueueIndex: 0}, {QueueIndex: 1}}
	for _, tc := range []struct {
		at        string
		err, want error
	}{
		{"2. ", nil, io.ErrShortWrite},
		{"Queue position", io.ErrClosedPipe, io.ErrClosedPipe},
		{"Queue position", nil, io.ErrShortWrite},
	} {
		in := strings.NewReader("1\n")
		_, err := promptTitle(rows, in, selectionWriteFailure{tc.at, tc.err})
		if !errors.Is(err, tc.want) || in.Len() != 2 {
			t.Errorf("error %v, unread %d, want %v at %q", err, in.Len(), tc.want, tc.at)
		}
	}
}

func TestTitlePromptUsesOriginalPositions(t *testing.T) {
	rows := []queueOccurrence{{QueueIndex: 1, Episode: pocketcasts.UpNextEpisode{Title: "One\n\x1b[2J"}}, {QueueIndex: 4, Episode: pocketcasts.UpNextEpisode{Title: "Two"}}}
	for _, input := range []string{"5\n", "1\n", "\n", "5", ""} {
		var out bytes.Buffer
		got, err := promptTitle(rows, strings.NewReader(input), &out)
		if strings.Contains(out.String(), "\x1b") || !strings.Contains(out.String(), "5. ") {
			t.Fatalf("unsafe or missing choices %q", out.String())
		}
		if input == "5\n" {
			if err != nil || got.QueueIndex != 4 {
				t.Fatal(got, err)
			}
		} else if input == "1\n" {
			if err == nil {
				t.Fatal("accepted hidden position")
			}
		} else if !errors.Is(err, errPickerCanceled) {
			t.Fatalf("input %q: %v", input, err)
		}
	}
}

func TestAmbiguousReferencesAndRepeatedTitles(t *testing.T) {
	rows := queueOccurrences([]pocketcasts.UpNextEpisode{
		{UUID: "12345678-aaaa", Title: "Pilot"},
		{UUID: "12345678-bbbb", Title: "PILOT"},
	})
	for _, sel := range []string{"12345678", "id:1234", "id:12345678"} {
		if _, err := selectEpisode(rows, sel); err == nil || !strings.Contains(err.Error(), "ambiguous episode ID") {
			t.Fatalf("%q: %v", sel, err)
		}
	}
	if _, _, err := systemHost().selectPlayback(rows, rows, "pilot", true); err == nil || !strings.Contains(err.Error(), "queue positions 1, 2") {
		t.Fatalf("duplicate exact title: %v", err)
	}
}

func TestFilteredReferencesFailClosed(t *testing.T) {
	selectionFixture(t)
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"play", "00000002"}, "no episode matches ID"},
		{[]string{"local", "play", "00000002"}, "no episode matches ID"},
		{[]string{"play", "abcdefab", "--search", "Engineering"}, "ambiguous episode ID"},
		{[]string{"play", "id:abcdefab", "--search", "Engineering"}, "ambiguous episode ID"},
		{[]string{"play", "00000001", "--search", "design"}, "outside"},
		{[]string{"play", "index:1", "--search", "design"}, "no matching queue position"},
	} {
		code, out, errOut := runForTest(t, append(tc.args, "--dry-run"), "")
		if code != 2 || out != "" || !strings.Contains(errOut, tc.want) {
			t.Errorf("%v: %d %q %q", tc.args, code, out, errOut)
		}
	}
}

func TestExactTitleBeforeSubstringAcrossCaseForms(t *testing.T) {
	rows := queueOccurrences([]pocketcasts.UpNextEpisode{{Title: "ΟΣ"}, {Title: "More ος"}})
	got, _, err := systemHost().selectPlayback(rows, rows, "ος", true)
	if err != nil || got.QueueIndex != 0 {
		t.Fatal(got, err)
	}
}

func TestPartialTitleCaseFormsStayAmbiguous(t *testing.T) {
	rows := queueOccurrences([]pocketcasts.UpNextEpisode{{Title: "ΚΟΣΜΟΣ 1"}, {Title: "Κοσμος 2"}})
	for _, query := range []string{"κοσμος", "ΚΟΣΜΟΣ"} {
		if _, _, err := systemHost().selectPlayback(rows, rows, query, true); err == nil || !strings.Contains(err.Error(), "queue positions 1, 2") {
			t.Fatalf("%s: %v", query, err)
		}
		if got := titleMatches(rows, query, 0); len(got) != 2 {
			t.Fatalf("%s: %+v", query, got)
		}
	}
}

func TestPlaybackFilteredNumber(t *testing.T) {
	selectionFixture(t)
	code, out, stderr := runForTest(t, []string{"queue", "api", "ls", "--search", "Design", "--plain"}, "")
	if code != 0 || !strings.HasPrefix(out, "2\tDesign Engineering\t") {
		t.Fatalf("listing: %d %q %q", code, out, stderr)
	}
	number, _, _ := strings.Cut(out, "\t")
	// The first displayed position is also the rank of a different result.
	play := func(sel string) (int, string, string) {
		return runForTest(t, []string{"queue", "api", "play", "--search", "Design", "--dry-run", sel}, "")
	}
	code, out, stderr = play(number)
	if code != 2 || out != "" || !strings.Contains(stderr, "index:2") || !strings.Contains(stderr, "index:3") {
		t.Errorf("conflicting position: %d %q %q", code, out, stderr)
	}
	for sel, want := range map[string]string{
		"index:" + number: "Design Engineering (",
		"index:3":         "Design (",
		"1":               "Design Engineering (",
	} {
		if code, out, stderr := play(sel); code != 0 || !strings.Contains(out, want) {
			t.Errorf("%s: %d %q %q", sel, code, out, stderr)
		}
	}
}

func TestPlaybackRequiresCompleteQueue(t *testing.T) {
	const rows = `[{"uuid":"abcdefab-2222-2222-2222-222222222222","title":"Design Alpha"}]`
	for _, tc := range []struct {
		name   string
		status int
		key    string
	}{
		{"partial", http.StatusPartialContent, "episodes"},
		{"range", http.StatusOK, "episodes"},
		{"metadata", http.StatusOK, "metadata"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/up_next/list" {
					t.Errorf("unexpected request %s", r.URL.Path)
				}
				if tc.name == "range" {
					w.Header().Set("Content-Range", "bytes 0-99/200")
				}
				w.WriteHeader(tc.status)
				fmt.Fprintf(w, `{"%s":%s}`, tc.key, rows)
			}))
			defer srv.Close()
			t.Setenv(config.EnvConfigPath, filepath.Join(t.TempDir(), "config.json"))
			t.Setenv(config.EnvAccessToken, "test-token")
			t.Setenv(config.EnvAPIBaseURL, srv.URL)
			want := "expected a complete response"
			if tc.key == "metadata" {
				want = "unknown Up Next response shape"
			}
			// Avoid opening a picker even if a regression accepts the response.
			for _, args := range [][]string{{"queue", "api", "pick", "--no-play", "--search", "absent"}, {"local", "pick", "--search", "absent"}} {
				code, out, stderr := runForTest(t, args, "")
				if code != 1 || out != "" || !strings.Contains(stderr, want) {
					t.Errorf("%v: %d %q %q", args, code, out, stderr)
				}
			}
			for _, route := range [][]string{{"play"}, {"play", "--local"}} {
				for _, sel := range []string{"Design", "abcdefab", "1"} {
					args := append(route, "--dry-run", sel)
					code, out, stderr := runForTest(t, args, "")
					if code != 1 || out != "" || !strings.Contains(stderr, want) {
						t.Errorf("%v: %d %q %q", args, code, out, stderr)
					}
				}
			}
		})
	}
}

func TestPlaybackStaleShortID(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	cli.continueFixture(t, `{"episodes":[{"uuid":"abcdefab-1111-1111-1111-111111111111","url":"https://example.invalid/audio","title":"Cafe Society"},{"uuid":"98765432-1111-1111-1111-111111111111","url":"https://example.invalid/audio","title":"A-B"}]}`)
	for _, route := range [][]string{{"play"}, {"local", "play"}} {
		for _, sel := range []string{"cafe", "CAFE"} {
			code, out, stderr := cli.runForTest(t, append(route, "--dry-run", sel), "")
			if code != 2 || out != "" || !strings.Contains(stderr, "title:"+sel) {
				t.Errorf("%v %s: %d %q %q", route, sel, code, out, stderr)
			}
		}
		if code, out, stderr := cli.runForTest(t, append(route, "--dry-run", "A-B"), ""); code != 0 || !strings.Contains(out, "A-B") {
			t.Errorf("%v hyphenated title: %d %q %q", route, code, out, stderr)
		}
		for _, sel := range []string{"title:cafe", "abc", "id:abc", "Society"} {
			code, out, stderr := cli.runForTest(t, append(route, "--dry-run", sel), "")
			if code != 0 || !strings.Contains(out, "Cafe Society") {
				t.Errorf("%v %s: %d %q %q", route, sel, code, out, stderr)
			}
		}
	}
}

func TestFilteredRepeatedPositions(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	const row = `{"uuid":"` + continueA + `","title":"Design"}`
	cli.continueFixture(t, `{"episodes":[{"uuid":"`+continueB+`","title":"Other"},`+row+`,`+row+`]}`)
	code, out, stderr := cli.runForTest(t, strings.Fields("play 2 --search Design --dry-run"), "")
	if code != 2 || out != "" || !strings.Contains(stderr, "queue positions") || !strings.Contains(stderr, "index:2") || !strings.Contains(stderr, "index:3") {
		t.Fatalf("expected ambiguity between queue positions even for one UUID: %d %q %q", code, out, stderr)
	}
	for _, sel := range []string{"index:2", "index:3"} {
		if code, out, stderr := cli.runForTest(t, []string{"play", sel, "--search", "Design", "--dry-run"}, ""); code != 0 || !strings.Contains(out, continueA) {
			t.Errorf("%s: %d %q %q", sel, code, out, stderr)
		}
	}
}

func selectEpisode(rows []queueOccurrence, selector string) (queueOccurrence, error) {
	row, found, err := resolveReference(rows, rows, strings.TrimSpace(selector))
	if err == nil && !found {
		err = fmt.Errorf("no episode matches %q", selector)
	}
	return row, err
}
