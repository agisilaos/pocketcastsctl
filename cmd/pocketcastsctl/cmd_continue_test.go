package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"pocketcastsctl/internal/config"
	"pocketcastsctl/internal/pocketcasts"
)

const continueA = "aaaa1111-1111-1111-1111-111111111111"
const continueB = "bbbb2222-2222-2222-2222-222222222222"
const continueOne = `{"episodes":[{"uuid":"` + continueA + `","title":"One","url":"https://example.invalid/a"}],"episodeSync":[{"uuid":"` + continueA + `","playedUpTo":95,"duration":600}]}`
const continueMany = `{"episodes":[
 {"uuid":"cccc3333-3333-3333-3333-333333333333","title":"New"},
 {"uuid":"` + continueA + `","title":"First","published":"2020-01-01"},
 {"uuid":"` + continueA + `","title":"Duplicate"},
 {"uuid":"` + continueB + `","title":"Second\nline","published":"2026-02-02"}],
 "episodeSync":[{"uuid":"` + continueB + `","playedUpTo":4250},{"uuid":"AAAA1111-1111-1111-1111-111111111111","playedUpTo":95}]}`

func (cli *invocation) continueFixture(t *testing.T, responses ...string) *atomic.Int32 {
	t.Helper()
	return cli.continueQueueFixture(t, func(w http.ResponseWriter, call int) {
		fmt.Fprint(w, responses[min(call, len(responses))-1])
	})
}

func (cli *invocation) continueQueueFixture(t *testing.T, respond func(http.ResponseWriter, int)) *atomic.Int32 {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", home)
	t.Setenv("POCKETCASTS_UP_NEXT_CACHE", "")
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/up_next/list" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(404)
			return
		}
		call := int(calls.Add(1))
		respond(w, call)
	}))
	t.Cleanup(srv.Close)
	t.Setenv(config.EnvConfigPath, filepath.Join(home, "config.json"))
	t.Setenv(config.EnvAccessToken, "fixture")
	t.Setenv(config.EnvAPIBaseURL, srv.URL)
	t.Setenv("PATH", t.TempDir())
	previous := cli.applicationAvailable
	cli.applicationAvailable = func(string) bool { return false }
	t.Cleanup(func() { cli.applicationAvailable = previous })
	return &calls
}

func TestContinueMultipleNeedsChoice(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	calls := cli.continueFixture(t, continueMany)
	for _, args := range [][]string{{"web", "continue"}, {"continue"}} {
		code, out, stderr := cli.runForTest(t, args, "2\n")
		hint := "pc " + strings.Join(args, " ") + " in a terminal"
		if code != 2 || out != "" || !strings.Contains(stderr, "multiple unfinished") || !strings.Contains(stderr, hint) {
			t.Fatalf("%v: %d %q %q", args, code, out, stderr)
		}
		code, out, stderr = cli.runForTest(t, append(args, "--dry-run"), "")
		if code != 0 || stderr != "" || !strings.HasSuffix(out, " 2. \"First\"  [saved 1:35]\n 4. \"Second\\nline\"  [saved 1:10:50]\n") {
			t.Fatalf("%d %q %q", code, out, stderr)
		}
	}
	if calls.Load() != 4 {
		t.Fatalf("calls=%d", calls.Load())
	}
}

func TestContinueRoutesAndCompatibility(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	calls := cli.continueFixture(t, continueOne)
	for _, tc := range []struct{ args, want string }{
		{"web continue --dry-run", "Web Player"},
		{"web continue --browser safari --dry-run", "Web Player"},
		{"continue --dry-run", "local audio (requires mpv)"},
		{"web play 1 --dry-run", "in web player: One"},
		{"play 1 --dry-run", "[from 1:35]"},
	} {
		code, out, stderr := cli.runForTest(t, strings.Fields(tc.args), "")
		if code != 0 || stderr != "" || !strings.Contains(out, tc.want) || !strings.Contains(out, "One") {
			t.Fatalf("%s: %d %q %q", tc.args, code, out, stderr)
		}
	}
	if calls.Load() != 5 {
		t.Fatal(calls.Load())
	}
	var seen string
	cli.applicationAvailable = func(app string) bool { seen = app; return false }
	code, _, stderr := cli.runForTest(t, []string{"web", "continue", "--browser", "safari"}, "")
	if code != 1 || !strings.Contains(stderr, "Safari") {
		t.Fatalf("browser %q: %d %q", seen, code, stderr)
	}
	seen = ""
	code, _, stderr = cli.runForTest(t, []string{"continue"}, "")
	if code != 1 || seen != "" || !strings.Contains(stderr, "mpv") {
		t.Fatalf("local %q: %d %q", seen, code, stderr)
	}
	if _, err := os.Stat(config.StatePath()); !os.IsNotExist(err) {
		t.Fatal("unexpected playback state", err)
	}
}

func TestContinueValidatesBeforeFetching(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	calls := cli.continueFixture(t, continueOne)
	for _, args := range []string{"web continue 1", "continue --browser chrome", "web continue --web-base=x --local"} {
		if code, _, _ := cli.runForTest(t, strings.Fields(args), ""); code != 2 {
			t.Fatalf("%s: %d", args, code)
		}
	}
	code, out, stderr := cli.runForTest(t, []string{"web", "continue", "--from-start"}, "")
	if code != 2 || out != "" || !strings.HasPrefix(stderr, "flag provided but not defined: -from-start\nUsage of web continue:\n") {
		t.Errorf("unknown flag: exit %d, stdout %q, stderr %q", code, out, stderr)
	}
	for _, args := range []string{"help continue", "web continue --help", "continue --help"} {
		code, out, stderr := cli.runForTestWithRunner(t, strings.Fields(args), "", func(cli invocation, a []string) int {
			return cli.runWithConfigLoader(a, func() (config.Config, error) { t.Fatal("loaded config"); return config.Config{}, nil })
		})
		if code != 0 || !strings.Contains(out+stderr, "dry-run") {
			t.Fatalf("%s: %d %q %q", args, code, out, stderr)
		}
	}
	if calls.Load() != 0 {
		t.Fatal(calls.Load())
	}
}

func TestContinueNoProgress(t *testing.T) {
	for _, tc := range []struct{ offset, want string }{
		{"600", "no unfinished"},
		{"0", "no unfinished"},
		{"-1", "invalid saved position"},
	} {
		t.Run(tc.offset, func(t *testing.T) {
			cli := newInvocation("pocketcastsctl")
			cli.continueFixture(t, strings.Replace(continueOne, "95", tc.offset, 1))
			for _, args := range [][]string{{"web", "continue"}, {"continue"}} {
				code, out, stderr := cli.runForTest(t, args, "")
				if code != 1 || out != "" || !strings.Contains(stderr, tc.want) {
					t.Fatalf("%v: %d %q %q", args, code, out, stderr)
				}
			}
		})
	}
}

func TestContinueRejectsPartialResponses(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
	}{
		{"200 with Content-Range", http.StatusOK},
		{"206 Partial Content", http.StatusPartialContent},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cli := newInvocation("pocketcastsctl")
			calls := cli.continueQueueFixture(t, func(w http.ResponseWriter, _ int) {
				if tc.status == http.StatusOK {
					w.Header().Set("Content-Range", "bytes 0-249/500")
				}
				w.WriteHeader(tc.status)
				fmt.Fprint(w, continueOne)
			})
			for _, args := range [][]string{{"web", "continue", "--dry-run"}, {"continue", "--dry-run"}} {
				before := calls.Load()
				code, out, stderr := cli.runForTest(t, args, "")
				if code != 1 || out != "" || !strings.Contains(stderr, "complete response") {
					t.Errorf("%v: %d %q %q", args, code, out, stderr)
				}
				if got := calls.Load() - before; got != 1 {
					t.Errorf("%v: got %d requests, want 1", args, got)
				}
			}
		})
	}
}

func TestContinueRefreshSelection(t *testing.T) {
	for _, tc := range []struct {
		name, body, want string
	}{
		{"still active", strings.Replace(continueMany, "95", "180", 1), continueA},
		{"reset redraws alternatives", strings.Replace(continueMany, "95", "0", 1), continueB},
		{"invalid unrelated progress", strings.Replace(continueMany, "4250", `"bad"`, 1), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cli := newInvocation("pc")
			calls := cli.continueFixture(t, tc.body)
			reader := playbackReader{client: pocketcasts.New(pocketcasts.Options{BaseURL: os.Getenv(config.EnvAPIBaseURL)})}
			rows, err := refreshContinueCandidates(reader, continueA)
			if calls.Load() != 1 {
				t.Fatalf("refresh made %d requests", calls.Load())
			}
			if tc.want == "" {
				if err == nil {
					t.Fatal("invalid progress accepted")
				}
				return
			}
			if err != nil || len(rows) != 1 || rows[0].Episode.UUID != tc.want {
				t.Fatalf("got %d rows, err %v, want only %s", len(rows), err, tc.want)
			}
			if tc.want == continueA && (rows[0].QueueIndex != 1 || rows[0].plan.start != 180) {
				t.Fatal(rows[0])
			}
		})
	}
}

func TestContinueRefreshLocalProgress(t *testing.T) {
	const first = `{"uuid":"` + continueA + `","podcast":"` + continueB + `","title":"First"}`
	const other = `{"uuid":"` + continueB + `","playedUpTo":62,"title":"Other"}`
	const body = `{"episodes":[` + first + `,` + other + `]}`
	duplicate := `{"uuid":"` + strings.ToUpper(continueA) + `","podcast":"` + continueA + `","title":"Duplicate"}`
	cli, path := savedQueueFixture(t, body, body, strings.Replace(body, other, duplicate, 1), body)
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	reader := cli.playbackReader(cfg, true)
	rows, err := loadContinueCandidates(reader)
	if err != nil || len(rows) != 2 || rows[0].plan.start != 975 {
		t.Fatal(rows, err)
	}
	for _, tc := range []struct {
		position, blocked string
		start             int
	}{
		{"120000 1800000\n", "", 120},
		{"120000 1800000\n", "inconsistent episode identity", 0},
		{"broken", "cannot read progress", 0},
	} {
		if err := os.WriteFile(path, []byte(tc.position), 0600); err != nil {
			t.Fatal(err)
		}
		fresh, err := refreshContinueCandidates(reader, continueA)
		if err != nil || len(fresh) != 1 || fresh[0].Episode.UUID != continueA || fresh[0].plan.start != tc.start || !strings.Contains(fresh[0].plan.blocked, tc.blocked) {
			t.Fatal(fresh, err)
		}
	}
}

func TestContinueRefreshChangedQueue(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		want       int
	}{
		{"moved and advanced", strings.Replace(continueOne, "95", "180", 1), 180},
		{"rewound", strings.Replace(continueOne, "95", "12", 1), 12},
		{"reset", strings.Replace(continueOne, "95", "0", 1), 0},
		{"completed", strings.Replace(continueOne, "95", "600", 1), 0},
		{"replaced", strings.ReplaceAll(continueOne, continueA, continueB), 0},
		{"conflicting", strings.Replace(continueOne, `"title"`, `"playedUpTo":2,"title"`, 1), 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cli := newInvocation("pocketcastsctl")
			calls := cli.continueFixture(t, continueMany, tc.body)
			client := pocketcasts.New(pocketcasts.Options{BaseURL: os.Getenv(config.EnvAPIBaseURL)})
			rows, err := loadContinueCandidates(playbackReader{client: client})
			if err != nil || len(rows) != 2 || rows[0].QueueIndex != 1 {
				t.Fatal(rows, err)
			}
			fresh, err := refreshContinueCandidates(playbackReader{client: client}, rows[0].Episode.UUID)
			row, found := continueByID(fresh, rows[0].Episode.UUID)
			if tc.want == 0 {
				if found || row.Episode.UUID != "" || (tc.name == "conflicting") != (err != nil) {
					t.Fatal("stale choice accepted", row)
				}
			} else if err != nil || !found || row.QueueIndex != 0 || row.Episode.UUID != continueA || row.Episode.URL != "https://example.invalid/a" || row.Episode.Title != "One" || row.progress.Offset != float64(tc.want) {
				t.Fatal(row, err)
			}
			if calls.Load() != 2 {
				t.Fatal(calls.Load())
			}
		})
	}
}

func TestContinueMissingURLKeepsLocalState(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	cli.continueFixture(t, strings.Replace(continueOne, `,"url":"https://example.invalid/a"`, "", 1))
	if err := os.MkdirAll(filepath.Dir(config.StatePath()), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config.StatePath(), []byte("existing"), 0600); err != nil {
		t.Fatal(err)
	}
	code, out, stderr := cli.runForTest(t, []string{"continue"}, "")
	if code != 1 || out != "" || !strings.Contains(stderr, "missing audio URL") || strings.Contains(stderr, "--raw") {
		t.Fatal(code, out, stderr)
	}
	if b, err := os.ReadFile(config.StatePath()); err != nil || string(b) != "existing" {
		t.Fatal("state changed", err)
	}
	code, _, stderr = cli.runForTest(t, []string{"web", "continue", "--browser", "safari"}, "")
	if code != 1 || !strings.Contains(stderr, "Safari") {
		t.Fatal("web player unexpectedly required an audio URL", stderr)
	}
}

func TestPlaybackDryRunOutputFailure(t *testing.T) {
	for _, tc := range []struct{ command, queue, prefix string }{
		{"play 1 --dry-run", continueOne, "dry-run: would play local audio: One (" + continueA + ") [from 1:"},
		{"play 1 --from-start --dry-run", continueOne, "dry-run: would play local audio: One (" + continueA[:8]},
		{"web play 1 --dry-run", continueOne, "dry-run: would play in web player: One (" + continueA[:8]},
		{"web continue --dry-run", continueMany, "dry-run: continue with Web Player\n 2. \"First\"  [saved 1:"},
		{"continue --dry-run", continueMany, "dry-run: continue with local audio (requires mpv)\n 2. \"First"},
	} {
		t.Run(tc.command, func(t *testing.T) {
			cli := newInvocation("pc")
			calls := cli.continueFixture(t, tc.queue)
			web := cli.installWebRuntimeProbe(t)
			args := strings.Fields(tc.command)
			checkWriteFailure(t, cli, args, 1)
			checkShortWrite(t, cli, args, tc.prefix)
			if calls.Load() != 2 || len(web.applicationNames) != 0 || len(web.controllerOptions) != 0 {
				t.Errorf("expected only one list per preview, calls=%d web=%+v", calls.Load(), web)
			}
			if _, err := os.Stat(config.StatePath()); !os.IsNotExist(err) {
				t.Errorf("unexpected local playback state after preview: %v", err)
			}
		})
	}
}
