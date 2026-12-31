package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"pocketcastsctl/internal/config"
)

func TestQueueRetryUsesHTTPStatus(t *testing.T) {
	t.Setenv(config.EnvAccessToken, "fixture")
	for _, tc := range []struct {
		status        int
		message, hint string
		wantCalls     int32
	}{
		{400, "temporary timeout EOF", "", 1},
		{403, "connection reset", "", 1},
		{429, "timeout", "120", 1},
		{503, "unknown parse error", "", 2},
	} {
		t.Run(fmt.Sprint(tc.status), func(t *testing.T) {
			var calls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "POST" || r.URL.Path != "/up_next/list" || r.Header.Get("Authorization") != "Bearer fixture" {
					t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
				}
				if calls.Add(1) == 1 {
					if tc.hint != "" {
						w.Header().Set("Retry-After", tc.hint)
					}
					http.Error(w, tc.message, tc.status)
					return
				}
				fmt.Fprint(w, `{"episodes":[]}`)
			}))
			defer srv.Close()
			writeSmokeConfig(t, srv.URL)
			code, out, stderr := runForTest(t, []string{"queue", "--json"}, "")
			if calls.Load() != tc.wantCalls {
				t.Fatalf("calls=%d, want %d", calls.Load(), tc.wantCalls)
			}
			if tc.wantCalls == 1 {
				if code != 1 || out != "" || !strings.Contains(stderr, fmt.Sprintf("after 1 attempt(s): http %d", tc.status)) {
					t.Fatalf("code=%d out=%q stderr=%q", code, out, stderr)
				}
			} else if code != 0 || out != "[]\n" || stderr != "" {
				t.Fatalf("code=%d out=%q stderr=%q", code, out, stderr)
			}
		})
	}
}

func TestQueueAuthRecoveryRequiresRejection(t *testing.T) {
	t.Setenv(config.EnvAccessToken, "fixture")
	// An invalid port fails URL parsing before sending a request.
	const base = "https://example.invalid:401unauthorized"
	t.Setenv(config.EnvAPIBaseURL, base)
	writeSmokeConfig(t, base)
	code, out, stderr := runForTest(t, []string{"queue", "--json"}, "")
	if code != 1 || out != "" || !strings.Contains(stderr, "invalid port") || strings.Contains(stderr, "next:") {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, out, stderr)
	}
}

func TestQueueAuthRecoveryAcrossCommands(t *testing.T) {
	t.Setenv(config.EnvAccessToken, "fixture")
	for _, status := range []int{401, 403} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "rejected", status)
		}))
		defer srv.Close()
		writeSmokeConfig(t, srv.URL)
		t.Setenv(config.EnvAPIBaseURL, srv.URL)
		for _, args := range [][]string{
			{"queue"},
			{"play", "--dry-run", "1"},
			{"queue", "add", continueA},
			{"queue", "rm", "--force", "test"},
		} {
			code, out, diag := runForTest(t, args, "")
			if code != 1 || out != "" || strings.Contains(diag, rejectedEnvironmentHint) != (status == 401) {
				t.Errorf("%d %v code=%d stdout=%q stderr=%q", status, args, code, out, diag)
			}
		}
	}
}

func TestQueueMissingCredentialsSuggestsSetup(t *testing.T) {
	cli := newInvocation("pocketcastsctl")
	calls := cli.continueFixture(t, `{"episodes":[]}`)
	t.Setenv(config.EnvAccessToken, "")
	const want = "You're not signed in.\nRun pocketcastsctl setup to get started.\n"
	for _, args := range [][]string{{"queue"}, {"queue", "--json"}, {"queue", "--plain"}, {"queue", "--search", "South"}} {
		code, out, diag := cli.runForTest(t, args, "")
		if code != 1 || out != "" || diag != want {
			t.Errorf("%v: exit %d, stdout %q, stderr %q", args, code, out, diag)
		}
	}
	if calls.Load() != 0 {
		t.Errorf("signed-out listings made %d queue requests", calls.Load())
	}
}
