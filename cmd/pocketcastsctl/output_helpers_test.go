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
		{"number spelling and repeated keys", `{"id":9007199254740993,"id":1e+20}` + "\n\n", false, "{\n  \"id\": 9007199254740993,\n  \"id\": 1e+20\n}\n"},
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

// Truncate one write, then accept more bytes so the test catches any
// further rows written after the first failure.
type shortWriter struct {
	buf   strings.Builder
	limit int
}

func (w *shortWriter) Write(p []byte) (int, error) {
	if w.limit >= 0 && w.buf.Len()+len(p) > w.limit {
		p = p[:w.limit-w.buf.Len()]
		w.limit = -1
	}
	return w.buf.Write(p)
}

func checkShortWrite(t *testing.T, cli invocation, args []string, prefix string) string {
	t.Helper()
	out := &shortWriter{limit: len(prefix)}
	var diag strings.Builder
	cli.stdin, cli.stdout, cli.stderr = strings.NewReader(""), out, &diag
	code := cli.run(args)
	if code != 1 || out.buf.String() != prefix || strings.Count(diag.String(), io.ErrShortWrite.Error()) != 1 {
		t.Errorf("short write: exit %d, output %q, stderr %q", code, out.buf.String(), diag.String())
	}
	return diag.String()
}

func TestJSONShortWrite(t *testing.T) {
	cli := newInvocation("pc")
	cli.setupEnvironmentForTest(t, false, false)
	checkShortWrite(t, cli, []string{"doctor", "explain", "doctor.config.missing", "--json"}, "{")
}

func outputFixture(t *testing.T) invocation {
	t.Helper()
	cli := newInvocation("pocketcastsctl")
	cli.setupEnvironmentForTest(t, false, false)
	t.Setenv("POCKETCASTS_UP_NEXT_CACHE", "")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"episodes":[]}`)
	}))
	t.Cleanup(server.Close)
	configureAPIBaseURLForTest(t, server.URL)
	t.Setenv(config.EnvBrowser, "safari")
	setupWebStatusFakeOsa(t, "")
	return cli
}

func TestJSONOutputFailure(t *testing.T) {
	cli := outputFixture(t)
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
			checkWriteFailure(t, cli, args, 1)
		})
	}
}

func checkWriteFailure(t *testing.T, cli invocation, args []string, wantCode int) string {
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

func TestDoctorRepairOutputFailure(t *testing.T) {
	for _, mode := range []string{"--json", "--plain"} {
		t.Run(mode, func(t *testing.T) {
			cli := newInvocation("pc")
			cli.setupEnvironmentForTest(t, false, false)
			diag := checkWriteFailure(t, cli, []string{"doctor", "--quick", "--fix", "--apply", mode}, 1)
			if _, err := os.Stat(config.Path()); err != nil {
				t.Fatalf("expected doctor to create the config: %v", err)
			}
			if !strings.Contains(diag, "config show --saved") {
				t.Errorf("missing repair recovery hint: %q", diag)
			}
		})
	}
}

func TestDoctorRepairPlainShortWrite(t *testing.T) {
	cli := newInvocation("pc")
	cli.setupEnvironmentForTest(t, false, false)
	code, checks, stderr := cli.runForTest(t, []string{"doctor", "--quick", "--plain"}, "")
	if code != 0 || !strings.Contains(checks, "doctor.config.missing") {
		t.Fatalf("before repair: exit %d, checks %q, stderr %q", code, checks, stderr)
	}
	args := []string{"doctor", "--quick", "--fix", "--apply", "--plain"}
	diag := checkShortWrite(t, cli, args, checks+"ok\tdoctor_fix\t")
	if _, err := os.Stat(config.Path()); err != nil || !strings.Contains(diag, "config show --saved") {
		t.Errorf("repair result: config error %v, stderr %q", err, diag)
	}
}

func TestAuthOutputFailure(t *testing.T) {
	for _, mode := range []string{"--json", "--plain"} {
		t.Run(mode, func(t *testing.T) {
			cli := newInvocation("pc")
			store := cli.setupEnvironmentForTest(t, false, false)
			t.Setenv(config.EnvAccessToken, "")
			cfg := config.Default()
			cfg.Auth.SessionKey = "active"
			writeEffectiveConfigForTest(t, cfg)
			store.credentials["active"] = authn.Credentials{AccessToken: "secret-access"}

			// A usage error retains its original exit status even if its report is lost.
			checkWriteFailure(t, cli, []string{"auth", "login", mode}, 2)
			checkWriteFailure(t, cli, []string{"auth", "import-browser", mode}, 2)
			t.Setenv(config.EnvAccessToken, "process-only-token")
			diag := checkWriteFailure(t, cli, []string{"auth", "logout", mode}, 1)
			if !strings.Contains(diag, config.EnvAccessToken) || strings.Contains(diag, "process-only-token") {
				t.Errorf("missing or unsafe environment override warning: %q", diag)
			}
			if !strings.Contains(diag, "auth logout succeeded") || strings.Contains(diag, "secret-access") {
				t.Errorf("missing or unsafe logout result: %q", diag)
			}
			if store.deletes != 1 || len(store.credentials) != 0 {
				t.Errorf("expected a single logout, deletes=%d remaining=%d", store.deletes, len(store.credentials))
			}
		})
	}
}

func TestQueueReorderJSONOutputFailure(t *testing.T) {
	cli := newInvocation("pc")
	cli.continueFixture(t, continueOne)
	checkWriteFailure(t, cli, strings.Fields("queue api dedupe --dry-run --json"), 1)
	checkWriteFailure(t, cli, strings.Fields("queue api dedupe --json"), 1)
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
			diag := checkWriteFailure(t, cli, strings.Fields(command), 1)
			if calls.Load() != 1 || !strings.Contains(diag, "Check Up Next") || strings.Contains(diag, "private-response") {
				t.Errorf("expected a single request and a recovery hint, requests=%d stderr=%q", calls.Load(), diag)
			}
		})
	}
}

func TestQueuePlainOutputFailure(t *testing.T) {
	cli := newInvocation("pc")
	const rows = `{"episodes":[` + legoRow + `,` + otherRow + `]}`
	calls := cli.continueFixture(t, rows)
	args := []string{"queue", "--plain"}
	const first = "1\tLEGO\t11111111\t\n"
	code, out, stderr := cli.runForTest(t, args, "")
	if code != 0 || out != first+"2\tOther\t22222222\t\n" || stderr != "" {
		t.Fatalf("writable stdout: exit %d, rows %q, stderr %q", code, out, stderr)
	}
	checkWriteFailure(t, cli, args, 1)
	checkShortWrite(t, cli, args, first)
	if calls.Load() != 3 {
		t.Errorf("expected one request per command, got %d", calls.Load())
	}
}

func TestQueuePlainDiagnosticOutputFailure(t *testing.T) {
	cli := newInvocation("pc")
	cli.continueFixture(t, "not JSON")
	checkWriteFailure(t, cli, []string{"queue", "api", "ls", "--plain"}, 1)
}

func TestPlainOutputFailure(t *testing.T) {
	cli := outputFixture(t)
	for _, tc := range []struct {
		command, browserOutput, field string
	}{
		{"doctor --quick --plain", "", "macos_automation\t"},
		{"now --plain", richWebPlaybackSnapshotJSON, "web_episode_title\tEpisode 7\n"},
		{"local status --plain", "", "status\tstopped\n"},
		{"web status --plain", richWebPlaybackSnapshotJSON, "playing\n"},
		{"web status --details --plain", richWebPlaybackSnapshotJSON, "episode_title\tEpisode 7\n"},
		{"web tabs --plain", `["https://example.invalid/"]`, "https://example.invalid/\n"},
		{"queue ls --plain", `[{"title":"Example","href":"example"}]`, "1\tExample\texample\n"},
		{"auth status --plain", "", "authorization_present\ttrue\n"},
		{"auth verify --plain", "", "verified\ttrue\n"},
		{"setup check --plain", "", "command\tcheck\n"},
	} {
		t.Run(tc.command, func(t *testing.T) {
			t.Setenv("OSASCRIPT_OUT", tc.browserOutput)
			args := strings.Fields(tc.command)
			code, out, stderr := cli.runForTest(t, args, "")
			if code != 0 || !strings.Contains(out, tc.field) {
				t.Fatalf("writable stdout: exit %d, output %q, stderr %q", code, out, stderr)
			}
			checkWriteFailure(t, cli, args, 1)
			checkShortWrite(t, cli, args, out[:1])
		})
	}
}

func TestQueuePickUUIDOutputFailure(t *testing.T) {
	cli := newInvocation("pc")
	calls := cli.continueFixture(t, continueOne)
	web := cli.installWebRuntimeProbe(t)
	installFakeFZF(t, "#!/bin/sh\nexec /bin/cat\n")
	args := []string{"queue", "api", "pick", "--no-play"}
	code, out, stderr := cli.runForTest(t, args, "")
	if code != 0 || out != continueA+"\n" || stderr != "" {
		t.Fatalf("writable stdout: exit %d, output %q, stderr %q", code, out, stderr)
	}
	checkWriteFailure(t, cli, args, 1)
	checkShortWrite(t, cli, args, continueA[:8])
	if len(web.controllerOptions) != 0 || len(web.applicationNames) != 0 {
		t.Error("--no-play unexpectedly accessed the Web Player")
	}
	if calls.Load() != 3 {
		t.Errorf("expected one listing per pick, got %d", calls.Load())
	}
}

func TestQueueRemovePreviewUUIDOutputFailure(t *testing.T) {
	cli := newInvocation("pc")
	calls := cli.continueFixture(t, `{"episodes":[{"title":"Test","uuid":"`+firstID+`"},{"title":"Test","uuid":"`+secondID+`"},{"title":"Test","uuid":"`+continueA+`"}]}`)
	for _, command := range []string{"rm --dry-run", "rm --dry-run --raw", "remove --force --dry-run"} {
		t.Run(command, func(t *testing.T) {
			args := append(strings.Fields("queue api "+command), firstID, secondID, continueA)
			code, out, stderr := cli.runForTest(t, args, "")
			if code != 0 || out != firstID+"\n"+secondID+"\n"+continueA+"\n" || stderr != "" {
				t.Fatalf("writable stdout: exit %d, output %q, stderr %q", code, out, stderr)
			}
			checkWriteFailure(t, cli, args, 1)
			checkShortWrite(t, cli, args, firstID+"\n"+secondID[:8])
		})
	}
	if calls.Load() < 3 {
		t.Errorf("removal previews made only %d reads", calls.Load())
	}
}

func TestShellScriptOutputFailure(t *testing.T) {
	cli := newInvocation("pc")
	cli.setupEnvironmentForTest(t, false, false)
	for _, command := range []string{"alias", "completion"} {
		for _, shell := range []string{"bash", "zsh", "fish"} {
			t.Run(command+" "+shell, func(t *testing.T) {
				args := []string{command, shell}
				code, out, diag := cli.runForTest(t, args, "")
				if code != 0 || diag != "" || !strings.HasSuffix(out, "\n") {
					t.Fatalf("script exit %d, bytes %d, stderr %q", code, len(out), diag)
				}
				checkWriteFailure(t, cli, args, 1)
				checkShortWrite(t, cli, args, out[:len(out)/2])
			})
		}
	}
}

func TestHumanReportOutputFailure(t *testing.T) {
	cli := outputFixture(t)
	t.Chdir(t.TempDir())
	if err := os.WriteFile("sample.har", []byte(`{"log":{"entries":[]}}`), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OSASCRIPT_OUT", `[{"title":"Example","href":"example"}]`)
	for _, cmd := range []string{"--help", "help play", "help doctor", "queue api --help", "config path --help", "doctor explain doctor.config.missing", "doctor --quick", "config show", "config show --saved", "queue", "local status", "queue ls", "har summarize sample.har", "har graphql sample.har", "auth status", "auth verify", "setup verify"} {
		t.Run(cmd, func(t *testing.T) {
			args := strings.Fields(cmd)
			code, out, diag := cli.runForTest(t, args, "")
			if code != 0 || out == "" {
				t.Fatalf("writable stdout: %d %q %q", code, out, diag)
			}
			checkWriteFailure(t, cli, args, 1)
			checkShortWrite(t, cli, args, out[:1])
		})
	}
}

func TestQueueReportOutputFailure(t *testing.T) {
	for _, body := range []string{continueOne, "not JSON"} {
		cli := newInvocation("pc")
		cli.continueFixture(t, body)
		checkWriteFailure(t, cli, []string{"queue"}, 1)
		checkWriteFailure(t, cli, []string{"queue", "--search", "no such show"}, 1)
	}
}

func TestSavedChangeOutputFailure(t *testing.T) {
	for _, cmd := range []string{"config init", "config set browser chrome", "web login --browser chrome"} {
		t.Run(cmd, func(t *testing.T) {
			cli := newInvocation("pc")
			cli.isolateBrowserSettings(t)
			cli.applicationAvailable = func(string) bool { return true }
			cli.openWebLoginBrowser = func(string, string, ...string) error { return nil }
			diag := checkWriteFailure(t, cli, strings.Fields(cmd), 1)
			if !strings.Contains(diag, "config show --saved") {
				t.Errorf("missing recovery guidance: %s", diag)
			}
			if _, err := os.Stat(config.Path()); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestDoctorRepairHumanOutputFailure(t *testing.T) {
	cli := newInvocation("pc")
	cli.setupEnvironmentForTest(t, false, false)
	diag := checkWriteFailure(t, cli, strings.Fields("doctor --quick --fix --apply"), 1)
	if !strings.Contains(diag, "after attempting repairs") {
		t.Errorf("missing repair outcome: %s", diag)
	}
}

func TestHumanSessionOutputFailure(t *testing.T) {
	cli := newInvocation("pc")
	cli.setupEnvironmentForTest(t, false, false)
	t.Setenv(config.EnvAccessToken, "process-only-token")
	diag := checkWriteFailure(t, cli, []string{"auth", "logout"}, 1)
	if !strings.Contains(diag, config.EnvAccessToken) || strings.Contains(diag, "process-only-token") || !strings.Contains(diag, "succeeded") {
		t.Errorf("logout outcome: %q", diag)
	}
	for _, name := range []string{"auth login", "auth import-browser", "auth refresh"} {
		t.Run(name, func(t *testing.T) {
			var errOut strings.Builder
			out := &shortWriter{limit: 1}
			host := commandHost{stdout: out, stderr: &errOut}
			code := host.renderAuthSuccess(name, authn.SessionMetadata{}, "", "", authOutputHuman)
			if code != 1 || out.buf.Len() != 1 || !strings.Contains(errOut.String(), name+" succeeded") || !strings.Contains(errOut.String(), io.ErrShortWrite.Error()) {
				t.Fatalf("exit %d, output %q, diagnostic %q", code, out.buf.String(), errOut.String())
			}
		})
	}
}

type shortStringWriter struct{ bytes.Buffer }

func (w *shortStringWriter) WriteString(s string) (int, error) {
	return w.Buffer.WriteString(s[:1])
}

func TestCheckedWriterMixedShortWrite(t *testing.T) {
	var dst shortStringWriter
	out := &checkedWriter{dst: &dst}
	if n, err := io.WriteString(out, "abc"); n != 1 || err != io.ErrShortWrite {
		t.Fatalf("short write = %d, %v", n, err)
	}
	out.Write([]byte("d"))
	out.WriteString("ef")
	if dst.String() != "a" || out.err != io.ErrShortWrite {
		t.Fatalf("output = %q, err = %v", dst.String(), out.err)
	}
}
