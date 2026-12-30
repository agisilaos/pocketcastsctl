package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"pocketcastsctl/internal/config"
)

func TestQueueListSnapshotOutput(t *testing.T) {
	t.Setenv(config.EnvAccessToken, "test-token")
	for _, tt := range []struct {
		name string
		raw  string
		mode string
		want string
	}{
		{name: "empty human", raw: `{"episodes":[]}`, want: "Up Next is empty. Add an episode in Pocket Casts, then run pocketcastsctl queue api ls again.\n"},
		{name: "empty JSON", raw: `{"episodes":[]}`, mode: "--json", want: "[]\n"},
		{name: "empty plain", raw: `{"up_next":{"episodes":[]}}`, mode: "--plain", want: ""},
		{name: "raw empty", raw: " {\"episodes\":[]} ", mode: "--raw", want: " {\"episodes\":[]} \n"},
		{name: "raw unknown", raw: " {\"unexpected\": []} ", mode: "--raw", want: " {\"unexpected\": []} \n"},
		{name: "raw malformed", raw: `{"episodes":`, mode: "--raw", want: "{\"episodes\":\n"},
		{name: "human fallback", raw: `{"unexpected":[]}`, mode: "", want: "{\n  \"unexpected\": []\n}\n"},
		{name: "large number fallback", raw: `{"revision":1e400,"id":9007199254740993}`, mode: "--plain", want: "{\n  \"id\": 9007199254740993,\n  \"revision\": 1e400\n}\n"},
		{name: "raw large number", raw: ` {"revision":1e400} `, mode: "--raw", want: " {\"revision\":1e400} \n"},
		{name: "malformed fallback", raw: `not JSON`, mode: "--plain", want: "not JSON\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			requests := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests++
				if r.URL.Path != "/up_next/list" {
					t.Errorf("unexpected path: %s", r.URL.Path)
				}
				_, _ = w.Write([]byte(tt.raw))
			}))
			defer srv.Close()
			writeSmokeConfig(t, srv.URL)
			args := []string{"queue", "api", "ls"}
			if tt.mode != "" {
				args = append(args, tt.mode)
			}
			code, stdout, stderr := runForTest(t, args, "")
			if code != 0 || stdout != tt.want || stderr != "" {
				t.Fatalf("code=%d stdout=%q stderr=%q, want stdout=%q", code, stdout, stderr, tt.want)
			}
			if requests != 1 {
				t.Fatalf("requests=%d, response parsing should not retry", requests)
			}
		})
	}
}

func TestQueueSearchNoMatches(t *testing.T) {
	queueFixture(t, `{"episodes":[{"uuid":"`+firstID+`","title":"The Lighthouse"}]}`, func(http.ResponseWriter, *http.Request) {
		t.Error("unexpected podcast lookup")
	})
	for _, tt := range []struct{ args, want string }{
		{"queue --search missing", "No episodes matched your search. Run pocketcastsctl queue api ls to see all of Up Next.\n"},
		{"queue api ls --search missing --json", "[]\n"},
		{"queue api ls --search missing --plain", ""},
	} {
		code, stdout, stderr := runForTest(t, strings.Fields(tt.args), "")
		if code != 0 || stdout != tt.want || stderr != "" {
			t.Errorf("%s: exit=%d stdout=%q stderr=%q", tt.args, code, stdout, stderr)
		}
	}
}

func TestQueueJSONRejectsUnreadableSnapshots(t *testing.T) {
	for _, args := range [][]string{{"queue", "--json"}, {"queue", "api", "ls", "--json"}} {
		for _, tt := range []struct{ name, raw string }{
			{"invalid JSON", `not JSON`},
			{"large number", `{"revision":1e400}`},
			{"unknown shape", `{"unexpected":[]}`},
			{"invalid episode", `{"episodes":[{"title":"Missing UUID"}]}`},
		} {
			t.Run(strings.Join(args, " ")+"/"+tt.name, func(t *testing.T) {
				queueFixture(t, tt.raw, func(http.ResponseWriter, *http.Request) {
					t.Error("unexpected podcast lookup")
				})
				code, stdout, stderr := runForTest(t, args, "")
				if code != 1 || stdout != "" || !strings.Contains(stderr, "Could not read the Up Next queue") ||
					!strings.Contains(stderr, "pocketcastsctl queue --raw") {
					t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
				}
			})
		}
	}
}

func TestQueueCommandsDistinguishEmptyAndUnknownSnapshot(t *testing.T) {
	t.Setenv(config.EnvAccessToken, "test-token")
	for _, command := range []struct {
		args         []string
		emptyMessage string
		emptyCode    int
	}{
		{args: []string{"queue", "api", "bump", "--dry-run", "1"}, emptyMessage: "queue is empty", emptyCode: 1},
		{args: []string{"queue", "api", "move", "--dry-run", "1", "2"}, emptyMessage: "queue is empty", emptyCode: 1},
		{args: []string{"queue", "api", "dedupe", "--dry-run"}, emptyMessage: "queue is empty", emptyCode: 1},
		{args: []string{"queue", "api", "play", "--dry-run", "1"}, emptyMessage: "no episodes matched", emptyCode: 1},
		{args: []string{"queue", "api", "pick", "--no-play"}, emptyMessage: "no episodes matched", emptyCode: 1},
		{args: []string{"local", "play", "--dry-run", "1"}, emptyMessage: "Up Next is empty. Add an episode", emptyCode: 2},
		{args: []string{"local", "pick"}, emptyMessage: "no episodes matched", emptyCode: 1},
	} {
		for _, empty := range []bool{true, false} {
			raw := `{"unexpected":[]}`
			wantMessage, wantCode := "failed to parse queue: unknown Up Next response shape", 1
			if empty {
				raw = `{"episodes":[]}`
				wantMessage, wantCode = command.emptyMessage, command.emptyCode
			}
			t.Run(strings.Join(command.args, " ")+"/"+raw, func(t *testing.T) {
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.URL.Path != "/up_next/list" {
						t.Errorf("unexpected mutation: %s", r.URL.Path)
					}
					_, _ = w.Write([]byte(raw))
				}))
				defer srv.Close()
				writeSmokeConfig(t, srv.URL)
				code, stdout, stderr := runForTest(t, command.args, "")
				if code != wantCode || stdout != "" || !strings.Contains(stderr, wantMessage) {
					t.Fatalf("code=%d stdout=%q stderr=%q, want code=%d and %q", code, stdout, stderr, wantCode, wantMessage)
				}
			})
		}
	}
}

func TestQueueRejectsConflictingSources(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	const row = `{"uuid":"` + continueA + `","title":"One"}`
	const other = `{"uuid":"` + continueB + `","title":"Other"}`
	for name, raw := range map[string]string{
		"invalid last array":          `{"episodes":[],"episodes":[{}]}`,
		"escaped duplicate with null": `{"episodes":[` + row + `],"episo\u0064es":null}`,
		"invalid nested queue":        `{"episodes":[` + row + `],"up_next":{"episodes":[{}]}}`,
		"invalid duplicate ID":        `{"episodes":[{"uuid":"` + continueA + `","uuid":"bad","title":"One"}]}`,
		"duplicate array":             `{"episodes":[` + other + `],"episo\u0064es":[` + row + `]}`,
		"two queues":                  `{"episodes":[` + other + `],"up_next":{"episodes":[` + row + `]}}`,
		"conflicting IDs":             `{"episodes":[{"uuid":"` + continueA + `","episodeUuid":"` + continueB + `","title":"One"}]}`,
		"duplicate ID":                `{"episodes":[{"uuid":"` + continueB + `","uuid":"` + continueA + `","title":"One"}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			cli.continueFixture(t, raw)
			for _, cmd := range []string{"play One --dry-run", "play --local One --dry-run", "queue api bump 1 --dry-run", "queue", "queue --plain", "queue --json"} {
				code, out, stderr := cli.runForTest(t, strings.Fields(cmd), "")
				if code != 1 || out != "" || stderr == "" {
					t.Errorf("%s: %d %q %q", cmd, code, out, stderr)
				}
			}
			if code, out, stderr := cli.runForTest(t, []string{"queue", "--raw"}, ""); code != 0 || out != raw+"\n" {
				t.Errorf("raw: %d %q %q", code, out, stderr)
			}
		})
	}
}

func TestQueueListingRequiresCompleteResponse(t *testing.T) {
	t.Setenv(config.EnvAccessToken, "test-token")
	for _, tc := range []struct {
		name   string
		status int
		raw    string
	}{
		{"created", http.StatusCreated, continueOne},
		{"malformed entry", http.StatusOK, `{"episodes":[{}]}`},
		{"partial", http.StatusPartialContent, continueOne},
		{"range", http.StatusOK, continueOne},
		{"metadata", http.StatusOK, strings.Replace(continueOne, "episodes", "related", 1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tc.name == "range" {
					w.Header().Set("Content-Range", "items 1-1/3")
				}
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.raw))
			}))
			defer srv.Close()
			writeSmokeConfig(t, srv.URL)
			for _, cmd := range []string{"queue", "queue api ls --plain", "queue --json", "queue --header", "queue --columns uuid", "queue api shows --header"} {
				code, out, stderr := runForTest(t, strings.Fields(cmd), "")
				if code != 1 || out != "" || !strings.Contains(stderr, "--raw") {
					t.Errorf("%s: %d %q %q", cmd, code, out, stderr)
				}
			}
			if code, out, stderr := runForTest(t, []string{"queue", "--raw"}, ""); code != 0 || out != tc.raw+"\n" {
				t.Errorf("raw: %d %q %q", code, out, stderr)
			}
		})
	}
}

func TestQueueIgnoresAmbiguousProgress(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	const raw = `{"episodes":[{"uuid":"` + continueA + `","url":"https://example.invalid/audio","title":"One"},{"uuid":"` + continueB + `","url":"https://example.invalid/audio","title":"Two"}],
		"episodeSync":[{"uuid":"` + continueA + `","episodeUuid":"` + continueB + `","playedUpTo":75},
		{"episode_uuid":"` + continueB + `","playedUpTo":30}]}`
	cli.continueFixture(t, raw)
	for _, tc := range []struct{ cmd, want string }{
		{"play --local 1 --dry-run", "dry-run: would play local audio: One (" + continueA + ")\n"},
		{"play --local 2 --dry-run", "dry-run: would play local audio: Two (" + continueB + ") [from 0:30] (requires mpv)\n"},
		{"queue api pick --in-progress --no-play", continueB + "\n"},
		{"queue --raw", raw + "\n"},
	} {
		if code, out, stderr := cli.runForTest(t, strings.Fields(tc.cmd), "1\n"); code != 0 || out != tc.want {
			t.Errorf("%s: %d %q %q, want %q", tc.cmd, code, out, stderr, tc.want)
		}
	}
	if code, out, stderr := cli.runForTest(t, []string{"continue", "--dry-run"}, ""); code != 1 || out != "" || !strings.Contains(stderr, "unknown Up Next response shape") {
		t.Errorf("continue: %d %q %q", code, out, stderr)
	}
}

func TestQueueProgressUUIDSpelling(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	upper := strings.ToUpper(continueA)
	for _, tc := range []struct{ name, row, sync string }{
		{"uppercase sync", continueA, `"uuid":"` + upper + `"`},
		{"uppercase queue", upper, `"episode_uuid":" ` + continueA + ` "`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cli.continueFixture(t, `{"episodes":[{"uuid":"`+tc.row+`","url":"https://example.invalid/audio","title":"One"},{"uuid":"`+continueB+`","url":"https://example.invalid/audio","title":"Two"}],"episodeSync":[{`+tc.sync+`,"playedUpTo":75}]}`)
			for _, check := range []struct{ cmd, want string }{
				{"play --local 1 --dry-run", "dry-run: would play local audio: One (" + tc.row + ") [from 1:15] (requires mpv)\n"},
				{"queue api pick --in-progress --no-play", tc.row + "\n"},
				{"queue api pick --unplayed --no-play", continueB + "\n"},
			} {
				if code, out, stderr := cli.runForTest(t, strings.Fields(check.cmd), "1\n"); code != 0 || out != check.want {
					t.Errorf("%s: %d %q %q, want %q", check.cmd, code, out, stderr, check.want)
				}
			}
		})
	}
}

func TestQueuePublishedUTF8(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	cli.continueFixture(t, `{"episodes":[{"uuid":"`+continueA+`","url":"https://example.invalid/audio","title":"One","published":"2026-12-2éx"}]}`)
	for _, tc := range []struct{ cmd, want string }{
		{"queue --plain", "1\tOne\taaaa1111\t2026-12-2é\n"},
		{"queue", " 1. One  (aaaa1111)  2026-12-2é\n"},
	} {
		if code, out, stderr := cli.runForTest(t, strings.Fields(tc.cmd), ""); code != 0 || out != tc.want {
			t.Errorf("%s: %d %q %q, want %q", tc.cmd, code, out, stderr, tc.want)
		}
	}
}

func TestQueueExplicitOffsetBeforePosition(t *testing.T) {
	cli := newInvocation("pocketcastsctl")
	cli.continueFixture(t, `{"episodes":[{"uuid":"`+continueA+`","url":"https://example.invalid/audio","title":"One","position":2,"playedTo":75}]}`)
	code, out, stderr := cli.runForTest(t, strings.Fields("play --local 1 --dry-run"), "")
	if code != 0 || !strings.Contains(out, "[from 1:15]") {
		t.Fatalf("exit=%d out=%q err=%q", code, out, stderr)
	}
}

func TestQueueConflictingOffsets(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	const unplayed = "cccc3333-3333-3333-3333-333333333333"
	const repeat = `,{"uuid":"` + continueA + `","playedUpTo":15}`
	for _, tc := range []struct{ name, offsets, syncRows string }{
		{"uuid", `"playedUpTo":15`, `{"uuid":"` + strings.ToUpper(continueA) + `","playedUpTo":75}` + repeat},
		{"episode_uuid", `"playedUpTo":15`, `{"episode_uuid":"` + strings.ToUpper(continueA) + `","playedUpTo":75}` + repeat},
		{"zero before positive", `"playedUpTo":0,"playedTo":75`, `{"uuid":"` + continueA + `","playedUpTo":45}`},
		{"zero after positive", `"playedUpTo":75,"playedTo":0`, `{"uuid":"` + continueA + `","playedUpTo":45}`},
		{"same episode", `"playedUpTo":12,"played_up_to":75`, ""},
		{"same sync record", `"playedUpTo":15`, `{"uuid":"` + continueA + `","played_up_to":15,"playedTo":75}` + repeat},
		{"fractional offsets", `"playedUpTo":15.25,"playedTo":15.75`, ""},
		{"split fractional offsets", `"playedUpTo":15.25`, `{"uuid":"` + continueA + `","playedTo":15.75}`},
		{"split fractional offsets reversed", `"playedUpTo":15.75`, `{"uuid":"` + continueA + `","playedTo":15.25}`},
		{"whole and fractional offsets", `"playedUpTo":15`, `{"uuid":"` + continueA + `","playedTo":15.25}` + repeat},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := `{"episodes":[{"uuid":"` + continueA + `","url":"https://example.invalid/audio","title":"One",` + tc.offsets + `},
				{"uuid":"` + continueB + `","url":"https://example.invalid/audio","title":"Two","playedUpTo":30,"played_up_to":30,"position":2},
				{"uuid":"` + unplayed + `","url":"https://example.invalid/audio","title":"Three","playedUpTo":0}],
				"episodeSync":[` + tc.syncRows + `]}`
			cli.continueFixture(t, raw)
			if code, out, stderr := cli.runForTest(t, strings.Fields("play --local 1 --dry-run"), ""); code != 0 || out != "dry-run: would play local audio: One ("+continueA+")\n" {
				t.Errorf("local play: %d %q %q", code, out, stderr)
			}
			for flag, want := range map[string]string{"--in-progress": continueB, "--unplayed": unplayed} {
				if code, out, stderr := cli.runForTest(t, []string{"queue", "api", "pick", flag, "--no-play"}, "1\n"); code != 0 || out != want+"\n" {
					t.Errorf("queue pick %s: %d %q %q", flag, code, out, stderr)
				}
				// Search only the disputed episode and cancel if prompted.
				if code, _, stderr := cli.runForTest(t, []string{"local", "pick", flag, "--search", "One"}, "\n"); code != 1 || !strings.Contains(stderr, "no episodes matched") {
					t.Errorf("local pick %s: %d %q", flag, code, stderr)
				}
			}
			if code, out, stderr := cli.runForTest(t, strings.Fields("continue --dry-run"), ""); code != 1 || out != "" || !strings.Contains(stderr, "conflicting saved positions for Up Next episode #1.") {
				t.Errorf("continue: %d %q %q", code, out, stderr)
			}
		})
	}
}

func TestQueueRepeatingEpisodeKeepsPrefixAmbiguous(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	const other = "aaaa1111-2222-2222-2222-222222222222"
	cli.continueFixture(t, `{"episodes":[
		{"uuid":"`+continueA+`","title":"First"},
		{"uuid":"`+other+`","title":"Other"},
		{"uuid":"`+continueA+`","title":"Repeat"}
	]}`)
	code, out, stderr := cli.runForTest(t, strings.Fields("queue --plain --search Repeat"), "")
	if code != 0 || stderr != "" || out != "3\tRepeat\t"+continueA+"\t\n" {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, out, stderr)
	}
}

func TestQueueListingPages(t *testing.T) {
	queueFixture(t, `{"episodes":[{"uuid":"aaaaaaa0-abcd-4abc-8123-000000000001","title":"News A","podcast":"ABC"},{"uuid":"aaaaaaa1-abcd-4abc-8123-000000000001","title":"Other","podcast":"abc"},{"uuid":"aaaaaaa2-abcd-4abc-8123-000000000001","title":"News C","podcast":"abc"},{"uuid":"aaaaaaa3-abcd-4abc-8123-000000000001","title":"News D","podcast":"def"}],"episodeSync":[{"uuid":"aaaaaaa0-abcd-4abc-8123-000000000001","playedUpTo":8}]}`, func(http.ResponseWriter, *http.Request) { t.Error("unexpected podcast lookup") })
	for _, tc := range []struct{ args, want string }{
		{"queue --show-id ABC --search news --offset 1 --plain", "3\tNews C\taaaaaaa2\t\n"},
		{"queue api ls --in-progress --count", "1\n"},
		{"queue --unplayed --count", "3\n"},
		{"queue --search News --offset 1 --limit 1 --count", "1\n"},
		{"queue --offset 999 --json", "[]\n"},
		{"queue --show-id AB --count", "0\n"},
	} {
		code, out, diag := runForTest(t, strings.Fields(tc.args), "")
		if code != 0 || out != tc.want || diag != "" {
			t.Errorf("%s: %d %q %q", tc.args, code, out, diag)
		}
	}
}

func TestQueueBlankShowID(t *testing.T) {
	queueFixture(t, `{"episodes":[{"title":"Test","uuid":"`+firstID+`"}]}`, func(http.ResponseWriter, *http.Request) { t.Error("unexpected podcast lookup") })
	for _, value := range []string{"", " \t "} {
		code, out, diag := runForTest(t, []string{"queue", "--show-id", value, "--count"}, "")
		if code != 2 || out != "" || !strings.Contains(diag, "show-id") {
			t.Errorf("blank ID: %d %q %q", code, out, diag)
		}
	}
}
