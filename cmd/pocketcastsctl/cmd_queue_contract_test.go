package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"pocketcastsctl/internal/config"
)

func TestRunQueueAPIAddMissingUUID(t *testing.T) {
	code, _, stderr := runForTest(t, []string{"queue", "api", "add"}, "")
	if code != 2 {
		t.Fatalf("exit code = %d, want 2", code)
	}
	if !strings.Contains(stderr, "missing episode uuid") {
		t.Fatalf("stderr missing missing-uuid message: %q", stderr)
	}
}

func TestRunQueueAPIAddInvalidEpisodeJSON(t *testing.T) {
	code, _, stderr := runForTest(t, []string{"queue", "api", "add", "--episode-json", "{"}, "")
	if code != 2 {
		t.Fatalf("exit code = %d, want 2", code)
	}
	if !strings.Contains(stderr, "invalid --episode-json") {
		t.Fatalf("stderr missing invalid episode json message: %q", stderr)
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
		{"unquoted title", []string{"--uuid", id, "--title", "First", "Episode",
			"--podcast", "22222222-2222-4222-8222-222222222222",
			"--published", "2025-01-02T03:04:05Z", "--url", "https://example.invalid/fixture"}},
		{"extra argument after JSON", []string{"--episode-json", `{"uuid":"` + id + `","title":"First Episode"}`, "extra"}},
		{"argument after flag terminator", []string{"--uuid", id, "--", "extra"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := requests.Load()
			code, stdout, stderr := runForTest(t, append([]string{"queue", "api", "add"}, tc.args...), "")
			if n := requests.Load() - before; n != 0 || code != 2 || stdout != "" || !strings.Contains(stderr, "usage: pocketcastsctl queue api add") {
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
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Episode.UUID != "fixture" {
			t.Errorf("received uuid %q, want fixture (decode error %v)", body.Episode.UUID, err)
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
		{"conflicting UUID", []string{"--episode-json", `{"uuid":"fixture"}`, "--uuid", "other"}, "--episode-json"},
		{"empty metadata flag", []string{"--title=", "--episode-json", `{"uuid":"fixture"}`}, "--episode-json"},
		{"empty JSON flag", []string{"--episode-json=", "--uuid", "fixture"}, "--episode-json"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := requests.Load()
			code, stdout, stderr := runForTest(t, append([]string{"queue", "api", "add"}, tc.args...), "")
			if n := requests.Load() - before; n != 0 || code != 2 || stdout != "" || !strings.Contains(stderr, tc.want) {
				t.Fatalf("want usage error and zero requests, got requests=%d code=%d stdout=%q stderr=%q", n, code, stdout, stderr)
			}
		})
	}
	t.Run("trim UUID and allow raw output", func(t *testing.T) {
		before := requests.Load()
		code, out, stderr := runForTest(t, []string{"queue", "api", "add", "--episode-json", `{"uuid":" fixture "}`, "--raw"}, "")
		if n := requests.Load() - before; n != 1 || code != 0 || strings.TrimSpace(out) != `{"result":"ok"}` {
			t.Fatalf("requests=%d code=%d stdout=%q stderr=%q", n, code, out, stderr)
		}
	})
}

func TestRunQueueAPIPlayRequiresSelector(t *testing.T) {
	code, _, stderr := runForTest(t, []string{"queue", "api", "play"}, "")
	if code != 2 {
		t.Fatalf("exit code = %d, want 2", code)
	}
	if !strings.Contains(stderr, "usage: pocketcastsctl queue api play <index|uuid|title>") {
		t.Fatalf("stderr missing usage for queue api play: %q", stderr)
	}
}

func TestRunQueueAPIPickRejectsConflictingFilters(t *testing.T) {
	code, _, stderr := runForTest(t, []string{"queue", "api", "pick", "--unplayed", "--in-progress"}, "")
	if code != 2 {
		t.Fatalf("exit code = %d, want 2", code)
	}
	if !strings.Contains(stderr, "use only one of --unplayed or --in-progress") {
		t.Fatalf("stderr missing conflicting filter message: %q", stderr)
	}
}

func TestRunQueueAPIBumpRequiresSelector(t *testing.T) {
	code, _, stderr := runForTest(t, []string{"queue", "api", "bump"}, "")
	if code != 2 {
		t.Fatalf("exit code = %d, want 2", code)
	}
	if stderr != "usage: pocketcastsctl queue api bump <index|uuid> [--dry-run] [--json|--raw]\n" {
		t.Fatalf("unexpected usage for queue api bump: %q", stderr)
	}
}

func TestRunQueueAPIMoveRequiresFromAndTo(t *testing.T) {
	code, _, stderr := runForTest(t, []string{"queue", "api", "move", "1"}, "")
	if code != 2 {
		t.Fatalf("exit code = %d, want 2", code)
	}
	if stderr != "usage: pocketcastsctl queue api move <index|uuid> <to-index> [--dry-run] [--json|--raw]\n" {
		t.Fatalf("unexpected usage for queue api move: %q", stderr)
	}
}

func TestRunQueueAPIDedupeRejectsPositionalArgs(t *testing.T) {
	code, _, stderr := runForTest(t, []string{"queue", "api", "dedupe", "extra"}, "")
	if code != 2 {
		t.Fatalf("exit code = %d, want 2", code)
	}
	if stderr != "usage: pocketcastsctl queue api dedupe [--dry-run] [--json|--raw]\n" {
		t.Fatalf("unexpected usage for queue api dedupe: %q", stderr)
	}
}
