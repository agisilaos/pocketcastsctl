package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"pocketcastsctl/internal/app"
	"pocketcastsctl/internal/config"
)

func TestPrintNowWarningsFormatsDiagnostics(t *testing.T) {
	var output bytes.Buffer
	host := commandHost{stderr: &output}
	host.printWarnings("now", []string{"discarded stale state", "cache cleanup pending"})

	want := "now: warning: discarded stale state\nnow: warning: cache cleanup pending\n"
	if output.String() != want {
		t.Fatalf("printWarnings() = %q, want %q", output.String(), want)
	}
}

func TestNowOutputUsesOneRequest(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	t.Setenv(config.EnvAccessToken, "token")
	for _, mode := range []string{"json", "plain", "human"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv(config.EnvConfigPath, filepath.Join(t.TempDir(), "config.json"))
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				calls.Add(1)
				_, _ = io.WriteString(w, `{"episodes":[{"uuid":"94c87775-4f63-42db-9684-e3b1b5fbac08","title":"Next episode"}]}`)
			}))
			defer server.Close()
			// Avoid interacting with the user's browser or local playback state.
			cfg := config.Config{APIBaseURL: server.URL}
			var args []string
			if mode != "human" {
				args = append(args, "--"+mode)
			}
			code, stdout, stderr := cli.runForTestWithRunner(t, args, "", func(cli invocation, args []string) int {
				return cli.runNow(args, func() (config.Config, error) { return cfg, nil })
			})
			if code != 0 || calls.Load() != 1 || stderr != "" {
				t.Fatalf("code=%d calls=%d stderr=%q", code, calls.Load(), stderr)
			}
			if mode == "json" {
				var snapshot app.NowSnapshot
				if err := json.Unmarshal([]byte(stdout), &snapshot); err != nil {
					t.Fatal(err)
				}
				if snapshot.Auth.Status != "configured" || !snapshot.Auth.AuthorizationExists || snapshot.Queue.Status != "ready" || snapshot.Queue.Total != 1 || snapshot.Queue.NextTitle != "Next episode" || len(snapshot.Actions) == 0 {
					t.Fatalf("unexpected snapshot: %+v", snapshot)
				}
				for _, key := range []string{`"generated_at"`, `"local"`, `"queue"`, `"auth"`, `"actions"`, `"meta"`, `"authorization_present": true`, `"token_expiry_known": false`, `"in_progress_count": 0`} {
					if !strings.Contains(stdout, key) {
						t.Fatalf("missing JSON contract %q in %s", key, stdout)
					}
				}
			} else {
				want := []string{"Now playing · Updated", "Up Next: 1 item | next: Next episode", "CLI: CONFIGURED | source environment"}
				if mode == "plain" {
					want = []string{"queue_status\tready\n", "queue_total\t1\n", "queue_next_title\tNext episode\n", "auth_status\tconfigured\n", "auth_present\ttrue\n", "auth_source\tenvironment\n"}
				}
				for _, text := range want {
					if !strings.Contains(stdout, text) {
						t.Fatalf("missing output %q in %s", text, stdout)
					}
				}
			}
		})
	}
}

func TestNowRejectedEnvironmentTokenRecovery(t *testing.T) {
	t.Setenv(config.EnvAccessToken, "fixture")
	t.Setenv(config.EnvConfigPath, filepath.Join(t.TempDir(), "config.json"))
	t.Setenv("PATH", t.TempDir())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()
	t.Setenv(config.EnvAPIBaseURL, server.URL)
	for _, command := range []string{"now --plain", "now --json"} {
		t.Run(command, func(t *testing.T) {
			code, stdout, stderr := runForTest(t, strings.Fields(command), "\n")
			output := stdout + stderr
			if code != 0 || !strings.Contains(output, "Replace or unset POCKETCASTS_ACCESS_TOKEN") ||
				!strings.Contains(stdout, "auth status") || strings.Contains(stdout, "auth login") ||
				strings.Contains(stdout, "auth import-browser") {
				t.Fatalf("exit %d, unexpected environment recovery guidance: %s", code, output)
			}
		})
	}
}

func TestNowHumanOutputFailure(t *testing.T) {
	for _, command := range []string{
		"now",
		"now --watch",
	} {
		t.Run(command, func(t *testing.T) {
			cli := newInvocation("pc")
			calls := cli.continueFixture(t, `{"episodes":[]}`)
			args := strings.Fields(command)
			const failure = "now: failed to write dashboard: "
			if diag := checkWriteFailure(t, cli, args, 1); diag != failure+io.ErrClosedPipe.Error()+"\n" {
				t.Errorf("closed stdout: unexpected stderr %q", diag)
			}

			// A choice already waiting on stdin must not run against a partial menu.
			const choice = "1\n"
			const prefix = "Now playing · Upd"
			input := strings.NewReader(choice)
			out := &shortWriter{limit: len(prefix)}
			var diag strings.Builder
			cli.stdin, cli.stdout, cli.stderr = input, out, &diag
			code := cli.run(args)
			if code != 1 || out.buf.String() != prefix || diag.String() != failure+io.ErrShortWrite.Error()+"\n" {
				t.Errorf("short write: exit %d, output %q, stderr %q", code, out.buf.String(), diag.String())
			}
			if input.Len() != len(choice) {
				t.Error("read a selection after incomplete dashboard output")
			}
			if n := calls.Load(); n != 2 {
				t.Errorf("got %d requests, want one per invocation", n)
			}
		})
	}
}
