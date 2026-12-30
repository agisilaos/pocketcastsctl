package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"pocketcastsctl/internal/config"
)

func TestRunQueueAPIAddPlayPickErrors(t *testing.T) {
	for _, tc := range []struct {
		args, want string
	}{
		{"queue add", "missing episode uuid"},
		{"queue add --episode-json {", "invalid --episode-json"},
		{"play", "usage: pocketcastsctl play <index|uuid|title>"},
		{"pick --unplayed --in-progress", "use only one of --unplayed or --in-progress"},
	} {
		t.Run(tc.args, func(t *testing.T) {
			code, stdout, stderr := runForTest(t, strings.Fields(tc.args), "")
			if code != 2 || stdout != "" || !strings.Contains(stderr, tc.want) {
				t.Fatalf("want usage error containing %q, got code=%d stdout=%q stderr=%q", tc.want, code, stdout, stderr)
			}
		})
	}
}

func TestRunQueueAPIAddRejectsExtraArgumentsBeforeMutation(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", home)
	t.Setenv(config.EnvConfigPath, filepath.Join(home, "config.json"))
	t.Setenv(config.EnvAccessToken, "fixture")
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		_, _ = w.Write([]byte(`{"result":"ok"}`))
	}))
	defer server.Close()
	t.Setenv(config.EnvAPIBaseURL, server.URL)

	const id = "11111111-1111-4111-8111-111111111111"
	for _, tc := range []struct {
		name string
		args []string
	}{
		{"two IDs", []string{id, id}},
		{"extra argument after JSON", []string{"--episode-json", `{"uuid":"` + id + `","title":"First Episode"}`, "extra"}},
		{"argument after flag terminator", []string{id, "--", "extra"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := requests.Load()
			code, stdout, stderr := runForTest(t, append([]string{"queue", "add"}, tc.args...), "")
			if n := requests.Load() - before; n != 0 || code != 2 || stdout != "" || !strings.Contains(stderr, "usage: pocketcastsctl queue add") {
				t.Fatalf("want usage error and zero requests, got requests=%d code=%d stdout=%q stderr=%q", n, code, stdout, stderr)
			}
		})
	}
}

func TestRunQueueAPIAddEpisodeJSON(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		var body struct{ Episode struct{ UUID string } }
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Episode.UUID != continueA {
			t.Errorf("received uuid %q, want full ID (decode error %v)", body.Episode.UUID, err)
		}
		_, _ = w.Write([]byte(`{"result":"ok"}`))
	}))
	defer server.Close()
	writeSmokeConfig(t, server.URL)
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"blank UUID", []string{"--episode-json", `{"uuid":"  "}`}, "missing episode uuid"},
		{"conflicting UUID", []string{"--episode-json", `{"uuid":"fixture"}`, "other"}, "--episode-json"},
		{"empty metadata flag", []string{"--title=", "--episode-json", `{"uuid":"fixture"}`}, "--episode-json"},
		{"empty JSON flag", []string{"--episode-json="}, "--episode-json"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := requests.Load()
			code, stdout, stderr := runForTest(t, append([]string{"queue", "add"}, tc.args...), "")
			if n := requests.Load() - before; n != 0 || code != 2 || stdout != "" || !strings.Contains(stderr, tc.want) {
				t.Fatalf("want usage error and zero requests, got requests=%d code=%d stdout=%q stderr=%q", n, code, stdout, stderr)
			}
		})
	}
	t.Run("trim UUID and format response", func(t *testing.T) {
		before := requests.Load()
		code, out, stderr := runForTest(t, []string{"queue", "add", "--episode-json", `{"uuid":" ` + continueA + ` "}`}, "")
		if n := requests.Load() - before; n != 1 || code != 0 || !strings.Contains(out, `"result": "ok"`) {
			t.Fatalf("requests=%d code=%d stdout=%q stderr=%q", n, code, out, stderr)
		}
	})
}

func TestQueueRemoveMatchesPreview(t *testing.T) {
	want := []string{testEpisodeB, testEpisodeA}
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/up_next/list" {
			w.Write([]byte(`{"episodes":[{"title":"Test","uuid":"` + testEpisodeA + `"},{"title":"Test","uuid":"` + testEpisodeB + `"}]}`))
			return
		}
		requests.Add(1)
		if r.Method != http.MethodPost || r.URL.Path != "/up_next/remove" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		var body struct {
			UUIDs []string `json:"uuids"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode remove request: %v", err)
		} else if !slices.Equal(body.UUIDs, want) {
			t.Errorf("removed %q, want previewed IDs %q", body.UUIDs, want)
		}
		_, _ = w.Write([]byte(`{"result":"ok"}`))
	}))
	defer server.Close()
	t.Setenv(config.EnvConfigPath, filepath.Join(t.TempDir(), "config.json"))
	t.Setenv(config.EnvAccessToken, "fixture")
	t.Setenv(config.EnvAPIBaseURL, server.URL)

	ids := []string{" " + testEpisodeB, "  ", testEpisodeA + " "}
	code, out, stderr := runForTest(t, append([]string{"queue", "rm", "--dry-run"}, ids...), "")
	if n := requests.Load(); n != 0 || code != 0 || out != strings.Join(want, "\n")+"\n" || stderr != "" {
		t.Fatalf("preview: requests=%d code=%d stdout=%q stderr=%q", n, code, out, stderr)
	}
	code, out, stderr = runForTest(t, []string{"queue", "rm", "--force"}, "")
	if n := requests.Load(); n != 0 || code != 2 || out != "" || stderr != "usage: pocketcastsctl queue rm <episode-uuid> [more-uuids...]\n" {
		t.Fatalf("missing IDs: requests=%d code=%d stdout=%q stderr=%q", n, code, out, stderr)
	}
	code, out, stderr = runForTest(t, []string{"queue", "rm", "--force", "  "}, "")
	if n := requests.Load(); n != 0 || code != 2 || out != "" || !strings.Contains(stderr, "no uuids provided") {
		t.Fatalf("blank IDs: requests=%d code=%d stdout=%q stderr=%q", n, code, out, stderr)
	}
	code, out, stderr = runForTest(t, append([]string{"queue", "rm", "--force"}, ids...), "")
	if n := requests.Load(); n != 1 || code != 0 || stderr != "" {
		t.Fatalf("remove: requests=%d code=%d stdout=%q stderr=%q", n, code, out, stderr)
	}
}

func TestQueueMutationPreviews(t *testing.T) {
	cli := newInvocation("pc")
	reads := cli.continueFixture(t, continueOne, continueOne, continueOne, `{"episodes":[{"title":"Test","uuid":"`+continueA+`"},{"title":"Test","uuid":"`+continueA+`"}]}`)
	for _, a := range [][]string{{continueA}, {"--episode-json", `{"uuid":"` + continueA + `","title":"Example","url":"https://private.invalid"}`}} {
		code, out, diag := cli.runForTest(t, append([]string{"queue", "add", "--dry-run"}, a...), "")
		if code != 0 || !strings.Contains(out, "position 1") || (len(a) > 1 && !strings.Contains(out, "Example")) || strings.Contains(out, "private") {
			t.Fatalf("%d %q %q", code, out, diag)
		}
	}
	for _, id := range []string{"3", testEpisodeA, continueA} {
		code, out, diag := cli.runForTest(t, []string{"queue", "rm", "--dry-run", id}, "")
		if code == 0 || out != "" || diag == "" {
			t.Fatalf("%s: %d %q %q", id, code, out, diag)
		}
	}
	if reads.Load() != 4 {
		t.Fatal(reads.Load())
	}
}

func TestRemovalPreviewWarnsOnceForLegacyCredential(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/up_next/list" {
			t.Errorf("unexpected write: %s", r.URL.Path)
		}
		w.Write([]byte(continueOne))
	}))
	defer srv.Close()
	writeSmokeConfig(t, srv.URL)
	t.Setenv(config.EnvAccessToken, "")
	code, out, diag := runForTest(t, []string{"queue", "rm", "--dry-run", continueA}, "")
	if code != 0 || out != continueA+"\n" || strings.Count(diag, "plaintext") != 1 {
		t.Fatalf("%d %q %q", code, out, diag)
	}
}

func TestVerifiedQueueChangeShortWrite(t *testing.T) {
	cli := newInvocation("pc")
	reads := cli.continueFixture(t, continueOne, `{"episodes":[]}`)
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, command := range []string{"queue add", "queue rm"} {
		var diag strings.Builder
		cli.stdout, cli.stderr = &shortWriter{limit: 1}, &diag
		code := cli.confirmQueueChange(t.Context(), cli.newQueueClient(cfg), command, queueChange{ids: []string{continueA}, adding: command == "queue add", removedTitle: "One"})
		want := command + ": Up Next change verified, but printing the confirmation failed: short write. Check Up Next before retrying.\n"
		if code != 1 || diag.String() != want {
			t.Errorf("%s: exit %d, stderr %q", command, code, diag.String())
		}
	}
	if reads.Load() != 2 {
		t.Fatalf("expected one verification read per change, got %d", reads.Load())
	}
}

func TestQueueRemoveBatchValidation(t *testing.T) {
	upper := strings.ToUpper(continueA)
	row := `{"uuid":" ` + upper + ` ","title":"First"}`
	other := `{"uuid":"` + continueB + `","title":"Other"}`
	cli := newInvocation("pc")
	reads := cli.continueFixture(t,
		`{"episodes":[`+row+`,`+other+`]}`,
		`{"episodes":[`+other+`]}`,
		`{"episodes":[`+row+`,`+other+`,{"uuid":"`+continueA+`","title":"Again"},`+row+`]}`)
	for _, tc := range []struct {
		second    string
		code      int
		out, diag string
	}{
		{strings.ToUpper(continueB), 2, "", "queue rm: duplicate episode UUID\n"},
		{continueA, 0, continueB + "\n" + upper + "\n", ""},
		{continueA, 1, "", "queue rm: expected one match for " + continueA + " in Up Next, found 0. No episodes removed.\n"},
		{continueA, 1, "", "queue rm: expected one match for " + continueA + " in Up Next, found 3. No episodes removed.\n"},
	} {
		code, out, diag := cli.runForTest(t, []string{"queue", "rm", "--dry-run", continueB, tc.second}, "")
		if code != tc.code || out != tc.out || diag != tc.diag {
			t.Errorf("exit %d, stdout %q, stderr %q", code, out, diag)
		}
	}
	if reads.Load() != 3 {
		t.Fatalf("got %d list reads, want 3", reads.Load())
	}
}

func TestRetiredQueueOptionsFailBeforeRequest(t *testing.T) {
	cli := newInvocation("pc")
	reads := cli.continueFixture(t, continueOne)
	for _, cmd := range []string{"queue --raw", "queue rm --force --raw " + continueA, "queue rm --force --no-input " + continueA, "queue add --uuid " + continueA, "queue add " + continueA + " --raw", "queue add invalid", "queue add --episode-json {\"uuid\":\"invalid\"}"} {
		code, out, diag := cli.runForTest(t, strings.Fields(cmd), "")
		if code != 2 || out != "" || diag == "" || reads.Load() != 0 {
			t.Errorf("%s: %d %q %q", cmd, code, out, diag)
		}
	}
}

func TestRetiredQueueRoutesAndIncompatiblePickModes(t *testing.T) {
	cli := newInvocation("pc")
	reads := cli.continueFixture(t, continueOne)
	for _, cmd := range []string{"queue api ls", "queue api rm --force " + continueA, "queue ls", "queue remove --force " + continueA, "queue pick", "queue play 1", "local pick", "pick --no-play", "pick --local --id-only", "pick --local --browser safari", "pick --id-only --web-base https://example.org", "pick --from-start"} {
		code, out, diag := cli.runForTest(t, strings.Fields(cmd), "")
		if code != 2 || diag == "" || reads.Load() != 0 {
			t.Errorf("%s: exit %d, stdout %q, stderr %q, reads %d", cmd, code, out, diag, reads.Load())
		}
	}
}
