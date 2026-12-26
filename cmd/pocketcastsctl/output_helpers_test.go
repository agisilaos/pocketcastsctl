package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"pocketcastsctl/internal/authn"
	"pocketcastsctl/internal/config"
)

func TestPrintJSONSuccess(t *testing.T) {
	var buf bytes.Buffer
	if err := (commandHost{stdout: &buf}).printJSON(map[string]string{"status": "ok"}); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if out != "{\n  \"status\": \"ok\"\n}\n" {
		t.Fatalf("unexpected output: %q", out)
	}
}

func TestPrintJSONError(t *testing.T) {
	err := (commandHost{}).printJSON(make(chan int))
	if err == nil {
		t.Fatalf("expected printJSON error for unsupported type")
	}
}

func TestPrintRawOrPrettyJSON(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		raw        bool
		want       string
	}{
		{"raw", `{"ok":true}`, true, "{\"ok\":true}\n"},
		{"empty body", "", false, "ok\n"},
		{"non-JSON body", "accepted", false, "accepted\n"},
		{"pretty JSON", `{"status":"ok"}`, false, "{\n  \"status\": \"ok\"\n}\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			cli := commandHost{stdout: &out}
			if err := cli.printRawOrPrettyJSON([]byte(tc.body), tc.raw); err != nil || out.String() != tc.want {
				t.Fatalf("output %q, err %v, want %q", out.String(), err, tc.want)
			}
		})
	}
}

type shortJSONWriter struct {
	written int
}

func (w *shortJSONWriter) Write(p []byte) (int, error) {
	n := len(p) / 2
	w.written += n
	return n, nil
}

func TestJSONShortWrite(t *testing.T) {
	cli := newInvocation("pc")
	cli.setupEnvironmentForTest(t, false, false)
	var out shortJSONWriter
	var diag strings.Builder
	cli.stdout, cli.stderr = &out, &diag
	code := cli.run([]string{"doctor", "explain", "doctor.config.missing", "--json"})
	if code != 1 || out.written == 0 || !strings.Contains(diag.String(), io.ErrShortWrite.Error()) {
		t.Fatalf("short write: exit %d, wrote %d bytes, stderr %q", code, out.written, diag.String())
	}
}

func TestJSONOutputFailure(t *testing.T) {
	cli := newInvocation("pocketcastsctl")
	cli.setupEnvironmentForTest(t, false, false)
	t.Setenv("POCKETCASTS_UP_NEXT_CACHE", "")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"episodes":[]}`)
	}))
	defer server.Close()
	configureAPIBaseURLForTest(t, server.URL)
	t.Setenv(config.EnvBrowser, "safari")
	setupWebStatusFakeOsa(t, "")
	t.Chdir(t.TempDir())
	if err := os.WriteFile("sample.har", []byte(`{"log":{"entries":[]}}`), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		command, browserOutput, want string
	}{
		{command: "doctor explain doctor.config.missing --json"},
		{command: "doctor --quick --json"},
		{command: "config show --json"},
		{command: "config show --saved --json"},
		{command: "queue --json", want: "[]\n"},
		{command: "queue --raw"},
		{command: "now --json", browserOutput: richWebPlaybackSnapshotJSON},
		{command: "local status --json"},
		{command: "web status --json", browserOutput: richWebPlaybackSnapshotJSON},
		{command: "web tabs --json", browserOutput: `[]`, want: "[]\n"},
		{command: "queue ls --json", browserOutput: `[{"title":"Example","href":"example"}]`},
		{command: "har summarize --json sample.har"},
		{command: "har graphql --json sample.har"},
		{command: "auth status --json"},
		{command: "auth verify --json"},
		{command: "setup check --json"},
	} {
		t.Run(tc.command, func(t *testing.T) {
			t.Setenv("OSASCRIPT_OUT", tc.browserOutput)
			args := strings.Fields(tc.command)
			code, out, stderr := cli.runForTest(t, args, "")
			if code != 0 || !json.Valid([]byte(out)) {
				t.Fatalf("writable stdout: exit %d, output %q, stderr %q", code, out, stderr)
			}
			if tc.want != "" && out != tc.want {
				t.Errorf("output %q, want %q", out, tc.want)
			}
			checkJSONWriteFailure(t, cli, args, 1)
		})
	}
}

func checkJSONWriteFailure(t *testing.T, cli invocation, args []string, wantCode int) string {
	t.Helper()
	reader, writer := io.Pipe()
	reader.Close()
	defer writer.Close()
	var diag strings.Builder
	cli.stdin, cli.stdout, cli.stderr = strings.NewReader(""), writer, &diag
	code := cli.run(args)
	// Commands such as setup may also write progress to stderr.
	if code != wantCode || strings.Count(diag.String(), io.ErrClosedPipe.Error()) != 1 {
		t.Errorf("closed stdout: exit %d, stderr %q, want exit %d and one write diagnostic", code, diag.String(), wantCode)
	}
	return diag.String()
}

func TestDoctorRepairJSONOutputFailure(t *testing.T) {
	cli := newInvocation("pc")
	cli.setupEnvironmentForTest(t, false, false)
	diag := checkJSONWriteFailure(t, cli, []string{"doctor", "--quick", "--fix", "--apply", "--json"}, 1)
	if _, err := os.Stat(config.Path()); err != nil {
		t.Fatalf("expected doctor to create the config: %v", err)
	}
	if !strings.Contains(diag, "config show --saved") {
		t.Errorf("missing repair recovery hint: %q", diag)
	}
}

func TestAuthJSONOutputFailure(t *testing.T) {
	cli := newInvocation("pc")
	store := cli.setupEnvironmentForTest(t, false, false)
	t.Setenv(config.EnvAccessToken, "")
	cfg := config.Default()
	cfg.Auth.SessionKey = "active"
	writeEffectiveConfigForTest(t, cfg)
	store.credentials["active"] = authn.Credentials{AccessToken: "secret-access"}

	// A usage error retains its original exit status even if its JSON is lost.
	checkJSONWriteFailure(t, cli, []string{"auth", "login", "--json"}, 2)
	t.Setenv(config.EnvAccessToken, "process-only-token")
	diag := checkJSONWriteFailure(t, cli, []string{"auth", "logout", "--json"}, 1)
	if !strings.Contains(diag, config.EnvAccessToken) || strings.Contains(diag, "process-only-token") {
		t.Errorf("missing or unsafe environment override warning: %q", diag)
	}
	if !strings.Contains(diag, "auth logout succeeded") || strings.Contains(diag, "secret-access") {
		t.Errorf("missing or unsafe logout result: %q", diag)
	}
	if store.deletes != 1 || len(store.credentials) != 0 {
		t.Errorf("expected a single logout, deletes=%d remaining=%d", store.deletes, len(store.credentials))
	}
}

func TestQueueReorderJSONOutputFailure(t *testing.T) {
	cli := newInvocation("pc")
	cli.continueFixture(t, continueOne)
	checkJSONWriteFailure(t, cli, strings.Fields("queue api dedupe --dry-run --json"), 1)
	checkJSONWriteFailure(t, cli, strings.Fields("queue api dedupe --json"), 1)
}

func TestQueueMutationJSONOutputFailure(t *testing.T) {
	cli := newInvocation("pc")
	cli.setupEnvironmentForTest(t, false, false)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	for _, command := range []string{"queue api add --uuid fixture", "queue api rm --force fixture", "queue api rm --force --raw fixture"} {
		t.Run(command, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				fmt.Fprint(w, `{"result":"private-response"}`)
			}))
			defer server.Close()
			configureAPIBaseURLForTest(t, server.URL)
			diag := checkJSONWriteFailure(t, cli, strings.Fields(command), 1)
			if calls.Load() != 1 || !strings.Contains(diag, "Check Up Next") || strings.Contains(diag, "private-response") {
				t.Errorf("expected a single request and a recovery hint, requests=%d stderr=%q", calls.Load(), diag)
			}
		})
	}
}
