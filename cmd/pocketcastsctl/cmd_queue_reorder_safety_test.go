package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"pocketcastsctl/internal/config"
	"pocketcastsctl/internal/pocketcasts"
)

func TestQueueReorderReadOnly(t *testing.T) {
	t.Setenv(config.EnvAccessToken, "test-token")
	t.Setenv(config.EnvAPIBaseURL, "")
	episodes := repeatedEpisodeQueue()
	unique := episodes[:2]
	adjacent := []pocketcasts.UpNextEpisode{episodes[0], episodes[2]}
	for _, tc := range []struct {
		args     string
		episodes []pocketcasts.UpNextEpisode
		want     string
	}{
		{"bump 2", unique, "blocked"},
		{"move 1 2 --json", unique, "blocked"},
		{"dedupe --raw", repeatedEpisodeQueue(), "blocked"},
		{"move 2 1", adjacent, "blocked"},
		{"bump 2 --dry-run --json", adjacent, "plan"},
		{"move " + testEpisodeA + " 3 --dry-run --json", repeatedEpisodeQueue(), "plan"},
		{"dedupe --dry-run --json", repeatedEpisodeQueue(), "plan"},
		{"bump 1 --json", unique, "no-op"},
		{"move 2 2 --json", unique, "no-op"},
		{"move 1 2 --json", []pocketcasts.UpNextEpisode{episodes[0], episodes[0]}, "no-op"},
		{"move 1 3 --json", []pocketcasts.UpNextEpisode{episodes[0], episodes[1], episodes[0]}, "blocked"},
		{"dedupe --json", unique, "no-op"},
		{"move 1 3", unique, "invalid"},
		{"bump 2 --dry-run", unique, "redirect"},
	} {
		t.Run(tc.args, func(t *testing.T) {
			var paths []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				paths = append(paths, r.URL.Path)
				switch r.URL.Path {
				case "/up_next/list":
					if tc.want == "redirect" {
						http.Redirect(w, r, "/up_next/remove", http.StatusTemporaryRedirect)
						return
					}
					_ = json.NewEncoder(w).Encode(map[string]any{"episodes": tc.episodes, "serverModified": "10", "episodeSync": []any{}})
				case "/up_next/remove":
					// The old implementation cleared the queue before the first add failed.
					_, _ = w.Write([]byte(`{}`))
				default:
					http.Error(w, "write failed", http.StatusBadRequest)
				}
			}))
			writeSmokeConfig(t, srv.URL)
			code, out, stderr := runForTest(t, strings.Fields("queue api "+tc.args), "")
			srv.Close()
			if strings.Join(paths, ",") != "/up_next/list" {
				t.Errorf("requests = %v, want only a list", paths)
			}
			switch tc.want {
			case "blocked":
				if code != 1 || out != "" || !strings.Contains(stderr, "lose queue entries") || !strings.Contains(stderr, "--dry-run") {
					t.Fatalf("code=%d stdout=%q stderr=%q", code, out, stderr)
				}
			case "redirect", "invalid":
				want := 1
				if tc.want == "invalid" {
					want = 2
				}
				if code != want || out != "" || stderr == "" {
					t.Fatalf("code=%d stdout=%q stderr=%q", code, out, stderr)
				}
			default:
				var result map[string]any
				if code != 0 || stderr != "" || json.Unmarshal([]byte(out), &result) != nil || result["action"] != strings.Fields(tc.args)[0] {
					t.Fatalf("code=%d stdout=%q stderr=%q", code, out, stderr)
				}
				if tc.want == "plan" && (result["dry_run"] != true || result["changed"] != true) {
					t.Fatalf("unexpected plan: %s", out)
				}
				if tc.want == "no-op" && (result["status"] != "no-op" || result["changed"] != false) {
					t.Fatalf("unexpected no-op: %s", out)
				}
			}
		})
	}
}

func TestQueueReorderRejectsMisroutedList(t *testing.T) {
	t.Setenv(config.EnvAccessToken, "test-token")
	t.Setenv(config.EnvAPIBaseURL, "")
	for _, suffix := range []string{"/up_next/remove?source=", "/up_next/remove#fragment"} {
		t.Run(suffix, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				t.Errorf("unexpected request to %s", r.URL.Path)
				w.WriteHeader(http.StatusBadRequest)
			}))
			defer srv.Close()
			writeSmokeConfig(t, srv.URL+suffix)
			code, out, stderr := runForTest(t, strings.Fields("queue api bump 1 --dry-run"), "")
			if code != 1 || out != "" || !strings.Contains(stderr, "API base URL") {
				t.Fatalf("code=%d stdout=%q stderr=%q", code, out, stderr)
			}
		})
	}
}

func TestQueueReorderRejectsUnreliableList(t *testing.T) {
	t.Setenv(config.EnvAccessToken, "test-token")
	t.Setenv(config.EnvAPIBaseURL, "")
	for _, tc := range []struct {
		name                 string
		status               int
		header, value, field string
	}{
		{"partial", 206, "", "", "episodes"},
		{"ranged", 200, "Content-Range", "items 0-0/3", "episodes"},
		{"no-location", 302, "", "", "episodes"},
		{"redirect", 308, "Location", "/up_next/remove?secret=hidden", "episodes"},
		{"metadata", 200, "", "", "metadata"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/v2/up_next/list" {
					t.Errorf("unexpected request %s", r.URL.Path)
				}
				if tc.header != "" {
					w.Header().Set(tc.header, tc.value)
				}
				w.WriteHeader(tc.status)
				_ = json.NewEncoder(w).Encode(map[string]any{tc.field: repeatedEpisodeQueue()[:1]})
			}))
			defer srv.Close()
			writeSmokeConfig(t, srv.URL+"/v2")
			for _, args := range []string{"dedupe --json", "move 1 1 --dry-run"} {
				code, out, stderr := runForTest(t, strings.Fields("queue api "+args), "")
				if code != 1 || out != "" || stderr == "" || strings.Contains(stderr, "hidden") {
					t.Errorf("%s code=%d stdout=%q stderr=%q", args, code, out, stderr)
				}
			}
		})
	}
}

func TestQueueDedupeUsesNormalizedIdentity(t *testing.T) {
	duplicate := strings.ToUpper(testEpisodeA)
	const first = `{"uuid":"` + testEpisodeA + `","title":"First A"}`
	const other = `{"uuid":"` + testEpisodeB + `","title":"B"}`
	repeat := `{"uuid":"` + duplicate + `","title":"Second A"}`
	for _, tc := range []struct {
		name     string
		episodes []string
		target   int
	}{
		{"adjacent", []string{first, repeat}, 1},
		{"separated", []string{first, other, repeat}, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cli := newInvocation("pocketcastsctl")
			cli.continueFixture(t, `{"episodes":[`+strings.Join(tc.episodes, ",")+`]}`)
			code, out, stderr := cli.runForTest(t, strings.Fields("queue api dedupe --dry-run --json"), "")
			var plan struct {
				Changed     bool     `json:"changed"`
				TargetCount int      `json:"target_count"`
				Removed     []string `json:"removed_uuids"`
			}
			if code != 0 || stderr != "" || json.Unmarshal([]byte(out), &plan) != nil ||
				!plan.Changed || plan.TargetCount != tc.target || len(plan.Removed) != 1 || plan.Removed[0] != duplicate {
				t.Fatalf("code=%d stdout=%q stderr=%q", code, out, stderr)
			}
		})
	}
}

func TestQueueReorderDryRunOutputFailure(t *testing.T) {
	for _, tc := range []struct{ args, queue, prefix string }{
		{"dedupe --dry-run", continueOne, "dry-run: queue api dedupe\nqueue already"},
		{"dedupe --raw --dry-run", continueMany, "dry-run: queue api dedupe\nwould remove 1 repeated queue occurrence(s)\n  - " + continueA[:8]},
		{"bump 2 --dry-run", continueMany, "dry-run: queue api bump\nepisode: First"},
		{"move 2 1 --dry-run", continueMany, "dry-run: queue api move\nepisode: First"},
	} {
		t.Run(tc.args, func(t *testing.T) {
			cli := newInvocation("pc")
			calls := cli.continueFixture(t, tc.queue)
			args := strings.Fields("queue api " + tc.args)
			checkWriteFailure(t, cli, args, 1)
			checkShortWrite(t, cli, args, tc.prefix)
			if calls.Load() != 2 {
				t.Errorf("got %d requests, want one list per preview", calls.Load())
			}
		})
	}
}

func TestQueueReorderNoopOutput(t *testing.T) {
	for _, tc := range []struct{ args, want string }{
		{"dedupe", "queue api dedupe: no changes needed"},
		{"dedupe --raw", "queue api dedupe: no changes needed"},
		{"move 1 1", "queue api move: no changes needed"},
		{"bump 1", "queue api bump: no changes needed"},
	} {
		t.Run(tc.args, func(t *testing.T) {
			cli := newInvocation("pc")
			calls := cli.continueFixture(t, continueOne)
			args := strings.Fields("queue api " + tc.args)
			code, out, diag := cli.runForTest(t, args, "")
			if code != 0 || out != tc.want+"\n" || diag != "" {
				t.Fatalf("exit %d, stdout %q, stderr %q", code, out, diag)
			}
			checkWriteFailure(t, cli, args, 1)
			checkShortWrite(t, cli, args, tc.want)
			if calls.Load() != 3 {
				t.Errorf("got %d requests, want one list per invocation", calls.Load())
			}
		})
	}
}
