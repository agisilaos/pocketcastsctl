package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"pocketcastsctl/internal/authutil"
	"pocketcastsctl/internal/config"
	"pocketcastsctl/internal/pocketcasts"
)

func TestFormatVersion(t *testing.T) {
	got := formatVersion("v1.2.3", "abc123", "2025-01-02")
	want := "pocketcastsctl v1.2.3 (abc123) 2025-01-02"
	if got != want {
		t.Fatalf("formatVersion() = %q, want %q", got, want)
	}
}

func TestRewriteAliases(t *testing.T) {
	tests := []struct {
		name string
		in   []string
		want []string
	}{
		{
			name: "play alias",
			in:   []string{"play", "3"},
			want: []string{"queue", "api", "play", "3"},
		},
		{
			name: "noop for unknown",
			in:   []string{"foo", "bar"},
			want: []string{"foo", "bar"},
		},
		{
			name: "empty args",
			in:   []string{},
			want: []string{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := rewriteAliases(tt.in)
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("rewriteAliases(%v) = %v, want %v", tt.in, got, tt.want)
			}
		})
	}
}

func TestRedactedConfig(t *testing.T) {
	cfg := config.Config{
		Browser:     "chrome",
		BrowserApp:  "",
		URLContains: "pocketcasts.com",
		APIBaseURL:  "https://api.pocketcasts.com",
		APIHeaders: map[string]string{
			"Authorization": "Bearer abc123",
			"X-Empty":       "",
		},
	}

	redacted := redactedConfig(cfg, false)
	if got := redacted.APIHeaders["Authorization"]; got != "[redacted]" {
		t.Fatalf("redacted header = %q, want [redacted]", got)
	}
	if got := redacted.APIHeaders["X-Empty"]; got != "" {
		t.Fatalf("empty header = %q, want empty", got)
	}

	revealed := redactedConfig(cfg, true)
	if got := revealed.APIHeaders["Authorization"]; got != "Bearer abc123" {
		t.Fatalf("revealed header = %q, want original value", got)
	}
}

func TestQueueRemoveHelp(t *testing.T) {
	const usage = "pocketcastsctl queue api rm [--dry-run] [--force] [--no-input] [--raw] <episode-uuid...>"
	for _, command := range []string{"help", "help queue", "help queue api", "help queue api rm"} {
		code, stdout, stderr := runForTest(t, strings.Fields(command), "")
		if code != 0 || stderr != "" || !strings.Contains(stdout, usage) ||
			!strings.Contains(stdout, "Non-interactive removal requires --force") ||
			!strings.Contains(stdout, "Use --dry-run to preview") {
			t.Errorf("%s: expected removal flags and confirmation guidance, exit %d, stderr %q", command, code, stderr)
		}
	}
	code, stdout, stderr := runForTest(t, strings.Fields("queue api rm --help"), "")
	if code != 0 || stdout != "" || !strings.Contains(stderr, "requires --force unless --dry-run") {
		t.Errorf("queue api rm --help: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

func TestRunQueueHelpFlag(t *testing.T) {
	code, stdout, stderr := runForTest(t, []string{"queue", "--help"}, "")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0; stderr=%q", code, stderr)
	}
	if !strings.Contains(stdout, "pocketcastsctl queue ls") {
		t.Fatalf("stdout missing queue help: %q", stdout)
	}
}

func TestRunUnknownHelpTopic(t *testing.T) {
	code, _, stderr := runForTest(t, []string{"help", "queue", "api", "unknown"}, "")
	if code != 2 {
		t.Fatalf("exit code = %d, want 2", code)
	}
	if !strings.Contains(stderr, "unknown help topic: queue api unknown") {
		t.Fatalf("stderr missing unknown help message: %q", stderr)
	}
}

func TestRunQueueRemoveRequiresForceNonInteractive(t *testing.T) {
	cli := newInvocation("pc")
	requests := cli.continueFixture(t, continueOne)
	for _, command := range []string{"queue api rm episode-1", "queue api rm --no-input episode-1"} {
		code, stdout, stderr := cli.runForTest(t, strings.Fields(command), "")
		if code != 2 || stdout != "" || !strings.Contains(stderr, "non-interactive mode requires --force") {
			t.Errorf("%s: exit %d, stdout %q, stderr %q", command, code, stdout, stderr)
		}
	}
	code, stdout, stderr := cli.runForTest(t, strings.Fields("queue api rm --no-input --dry-run episode-1"), "")
	if code != 0 || stdout != "episode-1\n" || stderr != "" {
		t.Errorf("dry run: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if requests.Load() != 0 {
		t.Errorf("unexpected requests for rejected or previewed removal: %d", requests.Load())
	}
}

func TestRunQueueAPILSMutuallyExclusiveOutputFlags(t *testing.T) {
	code, _, stderr := runForTest(t, []string{"queue", "api", "ls", "--json", "--plain"}, "")
	if code != 2 {
		t.Fatalf("exit code = %d, want 2", code)
	}
	if !strings.Contains(stderr, "use only one of --json, --plain, or --raw") {
		t.Fatalf("stderr missing output mode conflict message: %q", stderr)
	}
}

func TestSingleValueOutput(t *testing.T) {
	cli := newInvocation("pocketcastsctl")
	path := filepath.Join(t.TempDir(), "config file.json")
	t.Setenv(config.EnvConfigPath, path)
	for _, tc := range []struct{ command, value string }{
		{"config path", path},
		{"version", cli.versionText},
		{"--version", cli.versionText},
	} {
		t.Run(tc.command, func(t *testing.T) {
			args := strings.Fields(tc.command)
			code, out, diag := cli.runForTest(t, args, "")
			if code != 0 || out != tc.value+"\n" || diag != "" {
				t.Fatalf("exit %d, stdout %q, stderr %q", code, out, diag)
			}
			checkWriteFailure(t, cli, args, 1)
			checkShortWrite(t, cli, args, tc.value[:8])
		})
	}
}

func TestRunHelpWritesStdoutOnly(t *testing.T) {
	code, stdout, stderr := runForTest(t, []string{"help", "queue"}, "")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	if !strings.Contains(stdout, "Usage:") {
		t.Fatalf("stdout missing usage: %q", stdout)
	}
	if strings.TrimSpace(stderr) != "" {
		t.Fatalf("stderr not empty: %q", stderr)
	}
}

func TestRunQueueRemoveErrorWritesStderrOnly(t *testing.T) {
	code, stdout, stderr := runForTest(t, []string{"queue", "api", "rm", "episode-1"}, "")
	if code != 2 {
		t.Fatalf("exit code = %d, want 2", code)
	}
	if strings.TrimSpace(stdout) != "" {
		t.Fatalf("stdout expected empty on error, got: %q", stdout)
	}
	if !strings.Contains(stderr, "non-interactive mode requires --force") {
		t.Fatalf("stderr missing safety message: %q", stderr)
	}
}

func TestRunAuthStatusDefault(t *testing.T) {
	code, stdout, stderr := runForTest(t, []string{"auth", "status"}, "")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0; stderr=%q", code, stderr)
	}
	if !strings.Contains(stdout, "auth status: WARN") {
		t.Fatalf("stdout missing auth status header: %q", stdout)
	}
	if !strings.Contains(stdout, "authorization: missing") {
		t.Fatalf("stdout missing authorization status: %q", stdout)
	}
	if !strings.Contains(stdout, "next: pocketcastsctl auth import-browser --browser dia") {
		t.Fatalf("stdout missing auth next-step tip: %q", stdout)
	}
	if strings.TrimSpace(stderr) != "" {
		t.Fatalf("stderr expected empty, got: %q", stderr)
	}
}

func TestRunAuthStatusExpirySeverity(t *testing.T) {
	t.Setenv(config.EnvConfigPath, filepath.Join(t.TempDir(), "config.json"))
	for _, tc := range []struct {
		remaining time.Duration
		want      string
	}{
		{-time.Minute, "[WARN] token_expiry: expired"},
		{2 * time.Hour, "[OK] token_expiry: valid"},
	} {
		expiry := time.Now().Add(tc.remaining).Unix()
		payload := fmt.Sprintf(`{"exp":%d}`, expiry)
		t.Setenv(config.EnvAccessToken, "x."+base64.RawURLEncoding.EncodeToString([]byte(payload))+".y")
		code, stdout, stderr := runForTest(t, []string{"auth", "status"}, "")
		if code != 0 || stderr != "" || !strings.Contains(stdout, tc.want) {
			t.Errorf("want %q, got exit %d stdout=%q stderr=%q", tc.want, code, stdout, stderr)
		}
	}
}

func TestRunAuthStatusJSON(t *testing.T) {
	code, stdout, stderr := runForTest(t, []string{"auth", "status", "--json"}, "")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0; stderr=%q", code, stderr)
	}
	if !strings.Contains(stdout, "\"authorization_present\": false") {
		t.Fatalf("stdout missing JSON auth status: %q", stdout)
	}
	if strings.TrimSpace(stderr) != "" {
		t.Fatalf("stderr not empty: %q", stderr)
	}
}

func TestRunAuthStatusConfiguredStillWarnsUnverified(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	t.Setenv(config.EnvConfigPath, cfgPath)
	err := os.WriteFile(cfgPath, []byte(`{
  "browser":"chrome",
  "url_contains":"pocketcasts.com",
  "api_base_url":"https://api.pocketcasts.com",
  "api_headers":{"Authorization":"Bearer not-a-jwt"}
}`), 0o600)
	if err != nil {
		t.Fatalf("write config: %v", err)
	}

	code, stdout, stderr := runForTest(t, []string{"auth", "status"}, "")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0; stderr=%q", code, stderr)
	}
	if !strings.Contains(stdout, "auth status: WARN") {
		t.Fatalf("stdout missing WARN status: %q", stdout)
	}
	if !strings.Contains(stdout, "authorization validity: not verified") {
		t.Fatalf("stdout missing unverified warning: %q", stdout)
	}
}

func TestRunAuthVerifyMissingAuth(t *testing.T) {
	t.Setenv(config.EnvAccessToken, "")
	t.Setenv(config.EnvConfigPath, filepath.Join(t.TempDir(), "config.json"))
	code, stdout, stderr := runForTest(t, []string{"auth", "verify"}, "")
	if code != 1 {
		t.Fatalf("exit code = %d, want 1; stderr=%q", code, stderr)
	}
	if !strings.Contains(stdout, "auth verify: FAIL") {
		t.Fatalf("stdout missing FAIL status: %q", stdout)
	}
	if !strings.Contains(stdout, "[FAIL] authorization: missing") || strings.Contains(stdout, "401") {
		t.Fatalf("expected a missing credential report without an API rejection: %q", stdout)
	}
	if !strings.Contains(stdout, "next: pocketcastsctl auth login") {
		t.Fatalf("stdout missing recovery command: %q", stdout)
	}
}

func TestRunAuthVerifyJSONMissingAuth(t *testing.T) {
	code, stdout, stderr := runForTest(t, []string{"auth", "verify", "--json"}, "")
	if code != 1 {
		t.Fatalf("exit code = %d, want 1; stderr=%q", code, stderr)
	}
	if !strings.Contains(stdout, "\"verified\": false") {
		t.Fatalf("stdout missing verified=false: %q", stdout)
	}
	if !strings.Contains(stdout, "\"status\": \"unauthorized\"") {
		t.Fatalf("stdout missing unauthorized status: %q", stdout)
	}
}

func TestRunNowJSON(t *testing.T) {
	code, stdout, stderr := runForTest(t, []string{"now", "--json"}, "")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0; stderr=%q", code, stderr)
	}
	if !strings.Contains(stdout, "\"web\"") {
		t.Fatalf("stdout missing web field: %q", stdout)
	}
	if !strings.Contains(stdout, "\"actions\"") {
		t.Fatalf("stdout missing actions field: %q", stdout)
	}
}

func TestRunNowPlain(t *testing.T) {
	code, stdout, stderr := runForTest(t, []string{"now", "--plain"}, "")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0; stderr=%q", code, stderr)
	}
	if !strings.Contains(stdout, "web_status\t") {
		t.Fatalf("stdout missing plain web status: %q", stdout)
	}
}

func TestRunNowWatchWithJSONRejected(t *testing.T) {
	code, _, stderr := runForTest(t, []string{"now", "--watch", "--json"}, "")
	if code != 2 {
		t.Fatalf("exit code = %d, want 2", code)
	}
	if !strings.Contains(stderr, "--watch supports human output only") {
		t.Fatalf("stderr missing watch/json validation: %q", stderr)
	}
}

func TestRunNowInteractiveSkip(t *testing.T) {
	code, stdout, stderr := runForTest(t, []string{"now", "--interactive"}, "\n")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0; stderr=%q", code, stderr)
	}
	if !strings.Contains(stdout, "POCKETCASTS NOW") {
		t.Fatalf("stdout missing now dashboard: %q", stdout)
	}
	if !strings.Contains(stderr, "Run suggested action number") {
		t.Fatalf("stderr missing interactive prompt: %q", stderr)
	}
}

func TestRunNowInteractiveRejectsJSON(t *testing.T) {
	code, _, stderr := runForTest(t, []string{"now", "--interactive", "--json"}, "")
	if code != 2 {
		t.Fatalf("exit code = %d, want 2", code)
	}
	if !strings.Contains(stderr, "--interactive requires non-watch human output") {
		t.Fatalf("stderr missing interactive validation: %q", stderr)
	}
}

func TestRunNowWatchMaxUpdatesOne(t *testing.T) {
	code, stdout, stderr := runForTest(t, []string{"now", "--watch", "--interval", "1ms", "--max-updates", "1"}, "")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0; stderr=%q", code, stderr)
	}
	if !strings.Contains(stdout, "POCKETCASTS NOW") {
		t.Fatalf("stdout missing now dashboard header: %q", stdout)
	}
}

func TestRunNowVerifyAuthMissingIsGraceful(t *testing.T) {
	code, stdout, stderr := runForTest(t, []string{"now", "--verify-auth", "--json"}, "")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0; stderr=%q", code, stderr)
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(stdout), &payload); err != nil {
		t.Fatalf("invalid json: %v\n%s", err, stdout)
	}
	auth, ok := payload["auth"].(map[string]any)
	if !ok {
		t.Fatalf("missing auth object: %v", payload)
	}
	if auth["status"] != "missing" {
		t.Fatalf("auth.status = %v, want missing", auth["status"])
	}
}

func TestRunAuthStatusPlain(t *testing.T) {
	code, stdout, stderr := runForTest(t, []string{"auth", "status", "--plain"}, "")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0; stderr=%q", code, stderr)
	}
	if !strings.Contains(stdout, "authorization_present\tfalse") {
		t.Fatalf("stdout missing plain auth status: %q", stdout)
	}
}

func TestPlainContracts(t *testing.T) {
	tests := []struct {
		name string
		args []string
		keys []string
		code int
	}{
		{
			name: "now plain",
			args: []string{"now", "--plain"},
			keys: []string{"generated_at", "web_status", "local_status", "queue_status", "auth_status"},
			code: 0,
		},
		{
			name: "doctor plain",
			args: []string{"doctor", "--plain", "--quick"},
			keys: []string{"macos_automation", "browser_config"},
			code: -1, // 0 or 1 depending env
		},
		{
			name: "auth status plain",
			args: []string{"auth", "status", "--plain"},
			keys: []string{"authorization_present", "api_headers_count", "config_path"},
			code: 0,
		},
		{
			name: "auth verify plain",
			args: []string{"auth", "verify", "--plain"},
			keys: []string{"verified", "status"},
			code: 1,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, stdout, stderr := runForTest(t, tt.args, "")
			if tt.code == -1 {
				if code != 0 && code != 1 {
					t.Fatalf("exit code = %d, want 0 or 1; stderr=%q", code, stderr)
				}
			} else if code != tt.code {
				t.Fatalf("exit code = %d, want %d; stderr=%q", code, tt.code, stderr)
			}
			for _, key := range tt.keys {
				if !strings.Contains(stdout, key) {
					t.Fatalf("stdout missing key %q: %q", key, stdout)
				}
			}
		})
	}
}

func TestLocalStatusJSONContract(t *testing.T) {
	code, stdout, stderr := runForTest(t, []string{"local", "status", "--json"}, "")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0; stderr=%q", code, stderr)
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(stdout), &payload); err != nil {
		t.Fatalf("invalid json: %v\n%s", err, stdout)
	}
	if _, ok := payload["status"]; !ok {
		t.Fatalf("json missing status field: %v", payload)
	}
}

func TestRunDoctorExplainKnownCode(t *testing.T) {
	code, stdout, stderr := runForTest(t, []string{"doctor", "explain", "doctor.auth.invalid"}, "")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0; stderr=%q", code, stderr)
	}
	if !strings.Contains(stdout, "API session rejected") {
		t.Fatalf("stdout missing doctor explain title: %q", stdout)
	}
	if !strings.Contains(stdout, "pocketcastsctl auth login") {
		t.Fatalf("stdout missing doctor explain fix: %q", stdout)
	}
}

func TestRunDoctorRejectsConfiguredBrowserThatIsNotInstalled(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	cfgPath := filepath.Join(t.TempDir(), "config.json")
	t.Setenv(config.EnvConfigPath, cfgPath)
	if err := os.WriteFile(cfgPath, []byte(`{
  "browser":"chrome",
  "url_contains":"pocketcasts.com",
  "api_base_url":"https://api.pocketcasts.com",
  "api_headers":{}
}`), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	previous := cli.applicationAvailable
	cli.applicationAvailable = func(appName string) bool { return appName == "Safari" }
	t.Cleanup(func() { cli.applicationAvailable = previous })

	code, stdout, stderr := cli.runForTest(t, []string{"doctor", "--quick"}, "")
	if code != 1 {
		t.Fatalf("exit code = %d, want 1; stderr=%q", code, stderr)
	}
	for _, want := range []string{
		`[FAIL] browser_application: browser application "Google Chrome" is not installed`,
		"next: run `pocketcastsctl config set browser safari`",
	} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("stdout missing %q: %q", want, stdout)
		}
	}
}

func TestRunDoctorExplainsDiaLaunchRequirement(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	cfgPath := filepath.Join(t.TempDir(), "config.json")
	t.Setenv(config.EnvConfigPath, cfgPath)
	if err := os.WriteFile(cfgPath, []byte(`{
  "browser":"dia",
  "url_contains":"pocketcasts.com",
  "api_base_url":"https://api.pocketcasts.com",
  "api_headers":{}
}`), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	previousAvailable := cli.applicationAvailable
	previousInspect := cli.inspectDiaProcess
	cli.applicationAvailable = func(appName string) bool { return appName == "Dia" }
	cli.inspectDiaProcess = func(string) diaProcessState {
		return diaJavaScriptDisabled
	}
	t.Cleanup(func() {
		cli.applicationAvailable = previousAvailable
		cli.inspectDiaProcess = previousInspect
	})

	code, stdout, stderr := cli.runForTest(t, []string{"doctor", "--quick"}, "")
	if code != 1 {
		t.Fatalf("exit code = %d, want 1; stderr=%q", code, stderr)
	}
	for _, want := range []string{
		"[FAIL] browser_javascript: Dia is running without AppleScript JavaScript support",
		"quit Dia, then run `pocketcastsctl web login --browser dia`",
	} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("stdout missing %q: %q", want, stdout)
		}
	}
}

func TestRunDoctorExplainKnownCodeJSONFlagAfterCode(t *testing.T) {
	code, stdout, stderr := runForTest(t, []string{"doctor", "explain", "doctor.auth.invalid", "--json"}, "")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0; stderr=%q", code, stderr)
	}
	if !strings.Contains(stdout, "\"code\": \"doctor.auth.invalid\"") {
		t.Fatalf("stdout missing doctor explain code: %q", stdout)
	}
}

func TestRunDoctorExplainKnownCodeJSONFlagBeforeCode(t *testing.T) {
	code, stdout, stderr := runForTest(t, []string{"doctor", "explain", "--json", "doctor.auth.invalid"}, "")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0; stderr=%q", code, stderr)
	}
	if !strings.Contains(stdout, "\"code\": \"doctor.auth.invalid\"") {
		t.Fatalf("stdout missing doctor explain code: %q", stdout)
	}
}

func TestRunDoctorExplainUnknownCode(t *testing.T) {
	code, _, stderr := runForTest(t, []string{"doctor", "explain", "doctor.unknown"}, "")
	if code != 2 {
		t.Fatalf("exit code = %d, want 2", code)
	}
	if !strings.Contains(stderr, "unknown code") {
		t.Fatalf("stderr missing unknown code message: %q", stderr)
	}
}

func TestApplyQueueOccurrenceFilters(t *testing.T) {
	eps := []struct {
		uuid      string
		title     string
		published string
	}{
		{"a1111111-1111-1111-1111-111111111111", "Old", "2025-01-01T00:00:00Z"},
		{"b2222222-2222-2222-2222-222222222222", "Mid", "2025-06-01T00:00:00Z"},
		{"c3333333-3333-3333-3333-333333333333", "New", "2025-12-01T00:00:00Z"},
	}
	input := make([]pocketcasts.UpNextEpisode, 0, len(eps))
	for _, ep := range eps {
		input = append(input, pocketcasts.UpNextEpisode{UUID: ep.uuid, Title: ep.title, Published: ep.published})
	}
	progress := map[string]pocketcasts.EpisodeProgress{
		"b2222222-2222-2222-2222-222222222222": {State: pocketcasts.ProgressSaved, Seconds: 120},
	}

	occurrences := queueOccurrences(input)
	unplayed := applyQueueOccurrenceFilters(occurrences, progress, "", false, true, false)
	if len(unplayed) != 2 {
		t.Fatalf("unplayed len = %d, want 2", len(unplayed))
	}
	inProgress := applyQueueOccurrenceFilters(occurrences, progress, "", false, false, true)
	if len(inProgress) != 1 || inProgress[0].Episode.UUID != "b2222222-2222-2222-2222-222222222222" {
		t.Fatalf("inProgress unexpected: %+v", inProgress)
	}
	recent := applyQueueOccurrenceFilters(occurrences, progress, "", true, false, false)
	if len(recent) != 3 || recent[0].Episode.Title != "New" {
		t.Fatalf("recent ordering unexpected: %+v", recent)
	}
}

func TestRunStartNoInputMissingAuth(t *testing.T) {
	code, stdout, stderr := runForTest(t, []string{"start", "--no-input"}, "")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	if !strings.Contains(stderr, "`start` is deprecated; use `pocketcastsctl setup`") {
		t.Fatalf("stderr missing deprecation warning: %q", stderr)
	}
	if !strings.Contains(stdout, "pocketcastsctl help auth login") {
		t.Fatalf("stdout missing sign-in help: %q", stdout)
	}
}

func TestRunStartJSONMissingAuth(t *testing.T) {
	code, stdout, stderr := runForTest(t, []string{"start", "--json"}, "")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0; stderr=%q", code, stderr)
	}
	if !strings.Contains(stdout, "\"status\": \"warn\"") {
		t.Fatalf("stdout missing warning status: %q", stdout)
	}
	if !strings.Contains(stdout, "\"id\": \"auth\"") {
		t.Fatalf("stdout missing auth step: %q", stdout)
	}
}

func TestRunSetupJSONMissingAuth(t *testing.T) {
	code, stdout, stderr := runForTest(t, []string{"setup", "--json"}, "")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0; stderr=%q", code, stderr)
	}
	if !strings.Contains(stdout, "\"status\": \"warn\"") {
		t.Fatalf("stdout missing warning status: %q", stdout)
	}
	if !strings.Contains(stdout, "\"id\": \"auth\"") {
		t.Fatalf("stdout missing auth step: %q", stdout)
	}
}

func TestRunSetupCheckJSON(t *testing.T) {
	code, stdout, stderr := runForTest(t, []string{"setup", "check", "--json"}, "")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0; stderr=%q", code, stderr)
	}
	if !strings.Contains(stdout, "\"command\": \"check\"") {
		t.Fatalf("stdout missing command=check: %q", stdout)
	}
	if !strings.Contains(stdout, "\"id\": \"check\"") {
		t.Fatalf("stdout missing check step: %q", stdout)
	}
}

func TestRunSetupAuthNoInputPlain(t *testing.T) {
	code, stdout, stderr := runForTest(t, []string{"setup", "auth", "--no-input", "--plain"}, "")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0; stderr=%q", code, stderr)
	}
	if !strings.Contains(stdout, "command\tauth") {
		t.Fatalf("stdout missing command auth: %q", stdout)
	}
	if !strings.Contains(stdout, "step_1_id\tauth") {
		t.Fatalf("stdout missing auth step id: %q", stdout)
	}
}

func TestRunSetupVerifyJSONMissingAuth(t *testing.T) {
	code, stdout, stderr := runForTest(t, []string{"setup", "verify", "--json"}, "")
	if code != 1 {
		t.Fatalf("exit code = %d, want 1; stderr=%q", code, stderr)
	}
	if !strings.Contains(stdout, "\"command\": \"verify\"") {
		t.Fatalf("stdout missing command verify: %q", stdout)
	}
	if !strings.Contains(stdout, "\"id\": \"verify\"") {
		t.Fatalf("stdout missing verify step: %q", stdout)
	}
}

func TestRetryTransientSuccessAfterRetry(t *testing.T) {
	attempts := 0
	err := retryTransient(context.Background(), 3, time.Millisecond, func() error {
		attempts++
		if attempts < 2 {
			return fmt.Errorf("connection refused")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("retryTransient() error = %v, want nil", err)
	}
	if attempts != 2 {
		t.Fatalf("attempts = %d, want 2", attempts)
	}
}

func TestRetryTransientNonRetryableNoRetry(t *testing.T) {
	attempts := 0
	err := retryTransient(context.Background(), 3, time.Millisecond, func() error {
		attempts++
		return fmt.Errorf("invalid browser options")
	})
	if err == nil {
		t.Fatalf("retryTransient() error = nil, want non-nil")
	}
	if attempts != 1 {
		t.Fatalf("attempts = %d, want 1", attempts)
	}
	if !strings.Contains(err.Error(), "after 1 attempt(s):") {
		t.Fatalf("unexpected wrapped error: %v", err)
	}
}

func TestIsRetryableTransientError(t *testing.T) {
	if !isRetryableTransientError(fmt.Errorf("connection reset by peer")) {
		t.Fatalf("expected retryable transient error")
	}
	if isRetryableTransientError(fmt.Errorf("invalid browser options")) {
		t.Fatalf("expected non-retryable error")
	}
}

func TestIsUnauthorizedError(t *testing.T) {
	if !authutil.IsUnauthorizedError(fmt.Errorf("http 401: Unauthorized")) {
		t.Fatalf("expected unauthorized error to be detected")
	}
	if authutil.IsUnauthorizedError(fmt.Errorf("http 500: internal error")) {
		t.Fatalf("did not expect non-401 error to be detected as unauthorized")
	}
}

func TestRedactUserPath(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		t.Skip("home dir unavailable")
	}
	got := redactUserPath(filepath.Join(home, "Library", "Application Support", "pocketcastsctl", "config.json"))
	if !strings.HasPrefix(got, "~/") {
		t.Fatalf("expected redacted path to start with ~/, got %q", got)
	}
}

func TestFormatHMS(t *testing.T) {
	if got := formatHMS(1805); got != "30:05" {
		t.Fatalf("formatHMS(1805) = %q, want 30:05", got)
	}
	if got := formatHMS(3661); got != "1:01:01" {
		t.Fatalf("formatHMS(3661) = %q, want 1:01:01", got)
	}
}

func TestSummarizeDoctorChecks(t *testing.T) {
	ok, warn, fail := summarizeDoctorChecks([]doctorCheck{
		{Status: "ok"},
		{Status: "warn"},
		{Status: "warn"},
		{Status: "fail"},
	})
	if ok != 1 || warn != 2 || fail != 1 {
		t.Fatalf("counts = (%d,%d,%d), want (1,2,1)", ok, warn, fail)
	}
}

func TestRunHelpStart(t *testing.T) {
	code, stdout, stderr := runForTest(t, []string{"help", "start"}, "")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0; stderr=%q", code, stderr)
	}
	if !strings.Contains(stdout, "Recommended first-run flow:") {
		t.Fatalf("stdout missing start flow: %q", stdout)
	}
}

func TestRunHelpSetup(t *testing.T) {
	code, stdout, stderr := runForTest(t, []string{"help", "setup"}, "")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0; stderr=%q", code, stderr)
	}
	if !strings.Contains(stdout, "pocketcastsctl setup") {
		t.Fatalf("stdout missing setup usage: %q", stdout)
	}
}

func TestRunHelpSetupCheck(t *testing.T) {
	code, stdout, stderr := runForTest(t, []string{"help", "setup", "check"}, "")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0; stderr=%q", code, stderr)
	}
	if !strings.Contains(stdout, "pocketcastsctl setup check") {
		t.Fatalf("stdout missing setup check usage: %q", stdout)
	}
}

func TestRunHelpNow(t *testing.T) {
	code, stdout, stderr := runForTest(t, []string{"help", "now"}, "")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0; stderr=%q", code, stderr)
	}
	if !strings.Contains(stdout, "pocketcastsctl now") {
		t.Fatalf("stdout missing now usage: %q", stdout)
	}
}

func TestRunHelpAuthRefresh(t *testing.T) {
	code, stdout, stderr := runForTest(t, []string{"help", "auth", "refresh"}, "")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0; stderr=%q", code, stderr)
	}
	if !strings.Contains(stdout, "pocketcastsctl auth refresh") {
		t.Fatalf("stdout missing auth refresh usage: %q", stdout)
	}
	if !strings.Contains(stdout, "--json|--plain") {
		t.Fatalf("stdout missing output options: %q", stdout)
	}
}

func TestRunAuthRefreshMissingSession(t *testing.T) {
	code, stdout, stderr := runForTest(t, []string{"auth", "refresh", "--json"}, "")
	if code != 1 {
		t.Fatalf("exit code = %d, want 1", code)
	}
	if !strings.Contains(stdout, "auth.refresh.failed") {
		t.Fatalf("stdout missing refresh failure: %q", stdout)
	}
	if strings.TrimSpace(stderr) != "" {
		t.Fatalf("stderr = %q", stderr)
	}
}

func TestRunDoctorJSON(t *testing.T) {
	code, stdout, stderr := runForTest(t, []string{"doctor", "--json"}, "")
	if code != 0 && code != 1 {
		t.Fatalf("exit code = %d, want 0 or 1", code)
	}
	if !strings.Contains(stdout, "\"checks\"") {
		t.Fatalf("stdout missing checks field: %q", stdout)
	}
	if !strings.Contains(stdout, "\"status\"") {
		t.Fatalf("stdout missing status field: %q", stdout)
	}
	if strings.TrimSpace(stderr) != "" {
		t.Fatalf("stderr should be empty for --json output, got: %q", stderr)
	}
}

func TestRunDoctorModeConflict(t *testing.T) {
	code, _, stderr := runForTest(t, []string{"doctor", "--quick", "--full"}, "")
	if code != 2 {
		t.Fatalf("exit code = %d, want 2", code)
	}
	if !strings.Contains(stderr, "use only one of --quick or --full") {
		t.Fatalf("stderr missing mode conflict message: %q", stderr)
	}
}

func TestRunDoctorQuickJSON(t *testing.T) {
	code, stdout, stderr := runForTest(t, []string{"doctor", "--json", "--quick"}, "")
	if code != 0 && code != 1 {
		t.Fatalf("exit code = %d, want 0 or 1", code)
	}
	if !strings.Contains(stdout, `"mode": "quick"`) {
		t.Fatalf("stdout missing quick mode: %q", stdout)
	}
	if strings.TrimSpace(stderr) != "" {
		t.Fatalf("stderr should be empty for --json output, got: %q", stderr)
	}
}

func TestRunDoctorModeMessages(t *testing.T) {
	codeQuick, _, errQuick := runForTest(t, []string{"doctor", "--quick"}, "")
	if codeQuick != 0 && codeQuick != 1 {
		t.Fatalf("quick exit code = %d, want 0 or 1", codeQuick)
	}
	if !strings.Contains(errQuick, "running quick checks") {
		t.Fatalf("quick stderr missing mode message: %q", errQuick)
	}

	codeFull, _, errFull := runForTest(t, []string{"doctor", "--full"}, "")
	if codeFull != 0 && codeFull != 1 {
		t.Fatalf("full exit code = %d, want 0 or 1", codeFull)
	}
	if !strings.Contains(errFull, "running full checks") {
		t.Fatalf("full stderr missing mode message: %q", errFull)
	}
}

func TestRunDoctorFixPrintsSuggestions(t *testing.T) {
	code, stdout, _ := runForTest(t, []string{"doctor", "--quick", "--fix"}, "")
	if code != 0 && code != 1 {
		t.Fatalf("exit code = %d, want 0 or 1", code)
	}
	if !strings.Contains(stdout, "suggested fixes") {
		t.Fatalf("stdout missing suggested fixes section: %q", stdout)
	}
}

func TestAuthTokenExpiry(t *testing.T) {
	payload := `{"exp":4102444800}`
	tok := "x." + base64.RawURLEncoding.EncodeToString([]byte(payload)) + ".y"
	exp, ok := authutil.TokenExpiryUnix(map[string]string{"Authorization": "Bearer " + tok})
	if !ok {
		t.Fatalf("expected token expiry to be detected")
	}
	if exp != 4102444800 {
		t.Fatalf("exp = %d, want 4102444800", exp)
	}
}

func TestNestedHelpBypassesMalformedConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	t.Setenv(config.EnvConfigPath, path)
	if err := os.WriteFile(path, []byte("{broken\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, args := range [][]string{
		{"auth", "--help"},
		{"auth", "help"},
		{"web", "login", "--help"},
		{"auth", "login", "--no-input", "--help"},
		{"auth", "login", "--no-input=TRUE", "--help"},
		{"auth", "logout", "--help"},
		{"auth", "import-browser", "--help"},
		{"doctor", "--quick", "--help"},
		{"doctor", "explain", "CODE", "--help"},
		{"getting-started", "--help"},
		{"local", "pick", "--from-start", "--help"},
		{"queue", "api", "help"},
		{"queue", "api", "ls", "--help"},
		{"queue", "api", "remove", "--help"},
		{"queue", "api", "play", "1", "--help"},
		{"setup", "--no-input", "--help"},
		{"web", "login", "--url=https://example.com", "--help"},
	} {
		t.Run(strings.Join(args, "_"), func(t *testing.T) {
			code, stdout, stderr := runForTest(t, args, "")
			if code != 0 || strings.Contains(stdout+stderr, "failed to load config") {
				t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
			}
		})
	}
	for _, args := range [][]string{
		{"doctor", "help"},
		{"now", "help"},
		{"setup", "help"},
		{"web", "login", "--url", "--help"},
		{"auth", "login", "--bogus=value", "--help"},
		{"now", "--interval=bogus", "--help"},
		{"auth", "login", "--no-input=bogus", "--help"},
		{"web", "login", "--", "--help"},
	} {
		code, _, stderr := runForTest(t, args, "")
		if code != 1 || !strings.Contains(stderr, "failed to load config") {
			t.Fatalf("non-help token bypassed config load for %v: code=%d stderr=%q", args, code, stderr)
		}
	}
}

func TestAliasBootstrapFailureEmitsOneDiagnostic(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	t.Setenv(config.EnvConfigPath, path)
	if err := os.WriteFile(path, []byte("{broken\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	code, stdout, stderr := runForTest(t, []string{"play", "1", "--dry-run"}, "")
	if code != 1 || stdout != "" || !strings.HasPrefix(stderr, "failed to load config:") || strings.Count(stderr, "\n") != 1 {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
}

func runForTest(t *testing.T, args []string, stdin string) (int, string, string) {
	t.Helper()
	cli := newInvocation("pocketcastsctl")
	return cli.runForTest(t, args, stdin)
}

func (cli invocation) runForTest(t *testing.T, args []string, stdin string) (int, string, string) {
	t.Helper()
	return cli.runForTestWithRunner(t, args, stdin, invocation.run)
}

func (cli invocation) runForTestWithRunner(t *testing.T, args []string, stdin string, runner func(invocation, []string) int) (int, string, string) {
	t.Helper()
	if os.Getenv(config.EnvConfigPath) == "" {
		t.Setenv(config.EnvConfigPath, filepath.Join(t.TempDir(), "config.json"))
	}
	var out, diagnostics bytes.Buffer
	cli.stdin, cli.stdout, cli.stderr = strings.NewReader(stdin), &out, &diagnostics
	code := runner(cli, args)
	return code, out.String(), diagnostics.String()
}

func configureAPIBaseURLForTest(t *testing.T, apiBaseURL string) {
	t.Helper()
	writeSavedConfigForTest(t, map[string]any{
		"browser":      "chrome",
		"browser_app":  "",
		"url_contains": "pocketcasts.com",
		"api_base_url": apiBaseURL,
		"api_headers":  map[string]string{},
	})
}

func writeEffectiveConfigForTest(t *testing.T, cfg config.Config) {
	t.Helper()
	writeSavedConfigForTest(t, map[string]any{
		"browser":      cfg.Browser,
		"browser_app":  cfg.BrowserApp,
		"url_contains": cfg.URLContains,
		"api_base_url": cfg.APIBaseURL,
		"api_headers":  cfg.APIHeaders,
		"auth":         cfg.Auth,
	})
}

func writeSavedConfigForTest(t *testing.T, doc map[string]any) {
	t.Helper()
	if os.Getenv(config.EnvConfigPath) == "" {
		t.Setenv(config.EnvConfigPath, filepath.Join(t.TempDir(), "config.json"))
	}
	b, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	b = append(b, '\n')
	if err := os.MkdirAll(filepath.Dir(config.Path()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config.Path(), b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestRemovedAliases(t *testing.T) {
	for _, cmd := range []string{"ls", "pick", "login", "rm", "auth sync", "auth tabs", "auth clear"} {
		t.Run(cmd, func(t *testing.T) {
			for _, args := range [][]string{strings.Fields(cmd + " --help"), strings.Fields("help " + cmd)} {
				code, _, stderr := runForTest(t, args, "")
				if code != 2 || !strings.Contains(stderr, "unknown") {
					t.Errorf("%v: got %d %q, want unknown command or topic", args, code, stderr)
				}
			}
		})
	}
}
