package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"pocketcastsctl/internal/authn"
	"pocketcastsctl/internal/config"
	"pocketcastsctl/internal/pocketcasts"
)

func TestClassifyAuthValidationError(t *testing.T) {
	tests := []struct {
		name     string
		err      error
		wantCode string
	}{
		{name: "response with deadline", err: errors.Join(pocketcasts.NewHTTPError(http.StatusRequestTimeout, ""), context.DeadlineExceeded), wantCode: "doctor.auth.unverified"},
		{name: "wrapped deadline", err: fmt.Errorf("auth verify: %w", context.DeadlineExceeded), wantCode: "doctor.auth.network.timeout"},
		{name: "timeout", err: errors.New("context deadline exceeded timeout"), wantCode: "doctor.auth.network.timeout"},
		{name: "unreachable", err: errors.New("dial tcp: no such host"), wantCode: "doctor.auth.network.unreachable"},
		{name: "api unavailable", err: errors.New("http 503: unavailable"), wantCode: "doctor.auth.api.unavailable"},
		{name: "generic", err: errors.New("temporary failure"), wantCode: "doctor.auth.unverified"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, _ := classifyAuthValidationError(tt.err)
			if code != tt.wantCode {
				t.Fatalf("code = %q, want %q", code, tt.wantCode)
			}
		})
	}
}

// Keep all emitted diagnostic literals covered, including platform-specific
// branches that cannot all be reached on a single review host.
func TestDoctorEmittedCodesResolve(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	file, err := parser.ParseFile(token.NewFileSet(), "cmd_doctor.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	catalog := cli.doctorCodeCatalog("")
	pending := map[string]bool{"collectDoctorChecks": true, "classifyAuthValidationError": true}
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || !pending[fn.Name.Name] {
			continue
		}
		delete(pending, fn.Name.Name)
		foundCode := false
		ast.Inspect(fn.Body, func(node ast.Node) bool {
			literal, ok := node.(*ast.BasicLit)
			if !ok || literal.Kind != token.STRING {
				return true
			}
			value, err := strconv.Unquote(literal.Value)
			if err == nil && strings.HasPrefix(value, "doctor.") {
				foundCode = true
				if _, ok := catalog[value]; !ok {
					t.Errorf("emitted code %q has no descriptor", value)
				}
			}
			return true
		})
		if !foundCode {
			t.Errorf("no diagnostic codes found in %s", fn.Name.Name)
		}
	}
	for name := range pending {
		t.Errorf("missing diagnostic function %s", name)
	}
}

func TestDoctorExplainAndSuggestionsUseDescriptors(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	fallback, _ := cli.browserFallback("")
	for code, entry := range cli.doctorCodeCatalog(fallback) {
		t.Run(code, func(t *testing.T) {
			if entry.Title == "" || entry.Description == "" || entry.Hint == "" {
				t.Fatalf("incomplete descriptor: %+v", entry)
			}
			exit, stdout, stderr := cli.runForTest(t, []string{"doctor", "explain", code, "--json"}, "")
			var got map[string]string
			if exit != 0 || stderr != "" || json.Unmarshal([]byte(stdout), &got) != nil {
				t.Fatalf("explain: exit=%d stdout=%q stderr=%q", exit, stdout, stderr)
			}
			want := map[string]string{"code": code, "title": entry.Title, "description": entry.Description, "fix": entry.Hint}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("explain = %v, want %v", got, want)
			}
			checks := []doctorCheck{{Code: code, Status: "warn"}, {Code: code, Status: "fail"}}
			commands := doctorSuggestedFixes(checks, cli.doctorCodeCatalog(fallback))
			if len(commands) != len(entry.Commands) || (len(commands) > 0 && !reflect.DeepEqual(commands, entry.Commands)) {
				t.Fatalf("suggestions = %v, want %v", commands, entry.Commands)
			}
			if got := doctorSuggestedFixes([]doctorCheck{{Code: code, Status: "ok"}}, cli.doctorCodeCatalog("")); len(got) != 0 {
				t.Fatalf("healthy check suggests repairs: %v", got)
			}
		})
	}
}

func TestDoctorResolvesSavedSessionOncePerRun(t *testing.T) {
	cli := newInvocation("pc")
	store := cli.setupEnvironmentForTest(t, false, false)
	t.Setenv(config.EnvAccessToken, "")
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.URL.Path != "/up_next/list" || r.Header.Get("Authorization") != "Bearer current" {
			t.Error("unexpected request or stale session")
		}
		fmt.Fprint(w, `{"episodes":[]}`)
	}))
	defer server.Close()
	cfg := config.Default()
	cfg.APIBaseURL = server.URL
	cfg.Auth.SessionKey = "active"
	writeEffectiveConfigForTest(t, cfg)

	store.credentials["active"] = authn.Credentials{AccessToken: "first"}
	code, out, stderr := cli.runForTest(t, []string{"doctor", "--quick", "--json"}, "")
	if code != 0 || stderr != "" || strings.Contains(out, "auth_validation") || store.loads != 1 || requests.Load() != 0 {
		t.Fatalf("quick doctor: exit %d, loads %d, requests %d", code, store.loads, requests.Load())
	}

	store.credentials["active"] = authn.Credentials{AccessToken: "current"}
	code, out, stderr = cli.runForTest(t, []string{"doctor", "--json"}, "")
	if code != 0 || stderr != "" || !strings.Contains(out, "API session verified") || store.loads != 2 || requests.Load() != 1 {
		t.Fatalf("full doctor: exit %d, additional loads %d, requests %d", code, store.loads-1, requests.Load())
	}
}

func TestDoctorAuthValidationGuidance(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	t.Setenv(config.EnvAccessToken, "disposable-test-token")
	t.Setenv(config.EnvConfigPath, filepath.Join(t.TempDir(), "missing.json"))
	for _, tt := range []struct {
		status int
		code   string
		want   []string
	}{
		{http.StatusUnauthorized, "doctor.auth.invalid", []string{cli.cliCommand("auth verify --json")}},
		{http.StatusServiceUnavailable, "doctor.auth.api.unavailable", []string{cli.cliCommand("queue --count")}},
		{http.StatusGatewayTimeout, "doctor.auth.api.unavailable", []string{cli.cliCommand("queue --count")}},
		{http.StatusRequestTimeout, "doctor.auth.unverified", []string{cli.cliCommand("auth verify")}},
		{http.StatusBadRequest, "doctor.auth.unverified", []string{cli.cliCommand("auth verify")}},
	} {
		t.Run(http.StatusText(tt.status), func(t *testing.T) {
			var requests atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				writeVerificationStatus(w, tt.status)
			}))
			defer server.Close()
			cfg := config.Default()
			cfg.Browser = "invalid"
			cfg.APIBaseURL = server.URL
			quick, _ := cli.collectDoctorChecks(cfg, false)
			if requests.Load() != 0 {
				t.Fatalf("quick mode contacted API %d times", requests.Load())
			}
			for _, c := range quick {
				if c.ID == "auth_validation" {
					t.Fatal("quick mode emitted auth validation")
				}
			}
			checks, catalog := cli.collectDoctorChecks(cfg, true)
			if got := requests.Load(); got != 1 {
				t.Fatalf("full mode contacted API %d times, want 1", got)
			}
			var validation doctorCheck
			for _, c := range checks {
				if c.ID == "auth_validation" {
					validation = c
				}
			}
			if validation.Code != tt.code || validation.Hint != cli.doctorCodeCatalog("")[tt.code].Hint {
				t.Fatalf("validation = %+v, want code %s and owned hint", validation, tt.code)
			}
			if got := doctorSuggestedFixes([]doctorCheck{validation}, catalog); !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("suggestions = %v, want %v", got, tt.want)
			}
			if tt.status == http.StatusUnauthorized && validation.Status != "fail" {
				t.Fatalf("rejected auth must fail: %+v", validation)
			}
			if tt.status != http.StatusUnauthorized && validation.Status != "warn" {
				t.Fatalf("unverified auth must warn: %+v", validation)
			}
		})
	}
}

func TestDoctorNetworkGuidanceDoesNotReplaceSession(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	for _, err := range []error{errors.New("timeout"), errors.New("no such host"), errors.New("http 503"), errors.New("temporary failure")} {
		code, _ := classifyAuthValidationError(err)
		commands := doctorSuggestedFixes([]doctorCheck{{ID: "auth_validation", Code: code, Status: "warn"}}, cli.doctorCodeCatalog(""))
		if len(commands) != 1 || strings.Contains(commands[0], "auth login") || strings.Contains(commands[0], "import-browser") {
			t.Fatalf("transient %v suggests credential replacement: %v", err, commands)
		}
	}
}

func TestDoctorLegacyMigrationGuidance(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	t.Setenv(config.EnvAccessToken, "")
	t.Setenv(config.EnvConfigPath, filepath.Join(t.TempDir(), "missing.json"))
	cfg := config.Default()
	cfg.Browser = "invalid"
	cfg.APIHeaders["Authorization"] = "Bearer disposable-legacy-token"
	checks, _ := cli.collectDoctorChecks(cfg, false)
	for _, check := range checks {
		if check.ID != "api_session" {
			continue
		}
		if check.Code != "doctor.auth.legacy_config" || check.Status != "warn" {
			t.Fatalf("legacy session = %+v", check)
		}
		if !strings.Contains(check.Hint, cli.cliCommand("auth login")) || !strings.Contains(check.Hint, cli.cliCommand("auth import-browser --browser dia")) {
			t.Fatalf("legacy migration hint lost: %q", check.Hint)
		}
		return
	}
	t.Fatal("legacy session check not emitted")
}

func TestDoctorBrowserFallbackGuidance(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	for _, tt := range []struct{ installed, command string }{
		{"Safari", "config set browser safari"},
		{"Google Chrome", "config set browser chrome"},
		{"", ""},
	} {
		cli.applicationAvailable = func(name string) bool { return name == tt.installed && name != "" }
		fallback, _ := cli.browserFallback("")
		entry := cli.doctorCodeCatalog(fallback)["doctor.browser.app_missing"]
		if tt.command == "" {
			if len(entry.Commands) != 0 || !strings.Contains(entry.Hint, "install") {
				t.Fatalf("no installed fallback: %+v", entry)
			}
		} else if !reflect.DeepEqual(entry.Commands, []string{cli.cliCommand(tt.command)}) || !strings.Contains(entry.Hint, cli.cliCommand(tt.command)) {
			t.Fatalf("fallback %s: %+v", tt.installed, entry)
		}
	}
}

func TestDoctorQuickOutputContractAndDryGuidance(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	t.Setenv("PATH", t.TempDir())
	t.Setenv(config.EnvAccessToken, "")
	path := filepath.Join(t.TempDir(), "config.json")
	t.Setenv(config.EnvConfigPath, path)
	cfg := config.Default()
	cfg.URLContains = ""
	wantChecks := []doctorCheck{
		{ID: "macos_automation", Status: "fail", Code: "doctor.macos.automation.missing", Message: "osascript not found", Hint: "run on macOS with AppleScript support"},
		{ID: "browser_config", Status: "fail", Code: "doctor.browser.invalid_config", Message: "url-contains cannot be empty", Hint: "set a supported browser via --browser or POCKETCASTS_BROWSER"},
		{ID: "config_file", Status: "ok", Message: "Using default settings."},
		{ID: "api_session", Status: "warn", Code: "doctor.auth.session_missing", Message: "API authentication is not configured", Hint: "run `pocketcastsctl auth login` or `pocketcastsctl auth import-browser --browser dia`"},
		{ID: "local_player", Status: "warn", Code: "doctor.local_player.missing", Message: "no local player found (mpv/afplay)", Hint: "install mpv for better local playback"},
		{ID: "picker_optional", Status: "warn", Code: "doctor.picker.fzf_missing", Message: "fzf not found (interactive picker will use basic prompt)", Hint: "install fzf for a faster picker UX"},
	}
	for _, mode := range []string{"quick", "full"} {
		args := []string{"--json"}
		if mode == "quick" {
			args = append(args, "--quick")
		}
		exit, stdout, stderr := cli.runForTestWithRunner(t, args, "", func(cli invocation, args []string) int { return cli.runDoctor(args, cfg) })
		var got map[string]json.RawMessage
		if exit != 1 || stderr != "" || json.Unmarshal([]byte(stdout), &got) != nil {
			t.Fatalf("JSON result exit=%d stdout=%q stderr=%q", exit, stdout, stderr)
		}
		wantKeys := []string{"checks", "counts", "mode", "status", "suggested_fixes"}
		keys := make([]string, 0, len(got))
		for key := range got {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		if !reflect.DeepEqual(keys, wantKeys) || string(got["mode"]) != `"`+mode+`"` || string(got["status"]) != `"fail"` {
			t.Fatalf("JSON schema/mode/status changed: %s", stdout)
		}
		var checks []doctorCheck
		var counts map[string]int
		var suggestions []string
		if err := json.Unmarshal(got["checks"], &checks); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(got["counts"], &counts); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(got["suggested_fixes"], &suggestions); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(checks, wantChecks) || !reflect.DeepEqual(counts, map[string]int{"ok": 1, "warn": 3, "fail": 2}) {
			t.Fatalf("checks/counts changed: %+v %v", checks, counts)
		}
		if !reflect.DeepEqual(suggestions, []string{"pocketcastsctl auth login", "pocketcastsctl auth import-browser --browser dia", "brew install mpv", "brew install fzf"}) {
			t.Fatalf("suggestion ordering changed: %v", suggestions)
		}
	}
	exit, stdout, stderr := cli.runForTestWithRunner(t, []string{"--quick", "--plain"}, "", func(cli invocation, args []string) int { return cli.runDoctor(args, cfg) })
	var wantPlain strings.Builder
	for _, c := range wantChecks {
		fmt.Fprintf(&wantPlain, "%s\t%s\t%s\t%s\n", c.Status, c.ID, c.Code, c.Message)
	}
	if exit != 1 || stdout != wantPlain.String() || stderr != "" {
		t.Fatalf("plain contract changed: exit=%d stdout=%q stderr=%q", exit, stdout, stderr)
	}
	exit, stdout, _ = cli.runForTestWithRunner(t, []string{"--quick"}, "", func(cli invocation, args []string) int { return cli.runDoctor(args, cfg) })
	if exit != 1 || strings.Contains(stdout, "suggested fixes") {
		t.Fatalf("unexpected human report: exit=%d stdout=%q", exit, stdout)
	}
	for _, cmd := range []string{"pocketcastsctl auth login", "pocketcastsctl auth import-browser --browser dia", "next: brew install mpv", "next: brew install fzf"} {
		if strings.Count(stdout, cmd) != 1 {
			t.Errorf("expected %q once in %q", cmd, stdout)
		}
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("dry guidance created config: %v", err)
	}
}

func TestDoctorUsesOneBrowserFallbackObservation(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	fallbackProbes := 0
	cli.applicationAvailable = func(name string) bool {
		if name == "Safari" {
			fallbackProbes++
			return fallbackProbes == 1
		}
		return false
	}
	t.Setenv(config.EnvAccessToken, "")
	t.Setenv(config.EnvConfigPath, filepath.Join(t.TempDir(), "config.json"))
	exit, stdout, stderr := cli.runForTestWithRunner(t, []string{"--quick", "--json"}, "", func(cli invocation, args []string) int {
		return cli.runDoctor(args, config.Default())
	})
	if exit != 1 || stderr != "" || fallbackProbes != 1 {
		t.Fatalf("exit=%d stderr=%q fallback probes=%d", exit, stderr, fallbackProbes)
	}
	var report struct {
		Checks      []doctorCheck `json:"checks"`
		Suggestions []string      `json:"suggested_fixes"`
	}
	if err := json.Unmarshal([]byte(stdout), &report); err != nil {
		t.Fatal(err)
	}
	if len(report.Suggestions) == 0 || report.Suggestions[0] != "pocketcastsctl config set browser safari" {
		t.Fatalf("fallback suggestion lost: %v", report.Suggestions)
	}
	for _, check := range report.Checks {
		if check.Code == "doctor.browser.app_missing" && check.Hint != "run `pocketcastsctl config set browser safari`" {
			t.Fatalf("fallback hint disagrees: %+v", check)
		}
	}
}

func TestDoctorExplainUnrelatedCodeDoesNotProbeBrowsers(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	cli.applicationAvailable = func(string) bool {
		t.Error("unrelated explanation probed browser availability")
		return false
	}
	exit, _, stderr := cli.runForTest(t, []string{"doctor", "explain", "doctor.auth.network.timeout"}, "")
	if exit != 0 || stderr != "" {
		t.Fatalf("explain exit=%d stderr=%q", exit, stderr)
	}
}

func TestDoctorHelpDistinguishesFixesFromRefresh(t *testing.T) {
	code, out, stderr := runForTest(t, []string{"doctor", "--help"}, "")
	help := out + stderr
	if code != 0 || strings.Contains(help, "no changes are made") || strings.Contains(help, "--apply") ||
		!strings.Contains(help, "default") || !strings.Contains(help, "refresh saved credentials") {
		t.Fatalf("doctor help does not distinguish suggested fixes and credential refresh: %s", help)
	}
}

func TestDoctorHumanChecks(t *testing.T) {
	cli := newInvocation("pc")
	cli.applicationAvailable = func(string) bool { return false }
	for code := range cli.doctorCodeCatalog("") {
		exit, out, diag := cli.runForTest(t, []string{"doctor", "explain", code}, "")
		_, check, found := strings.Cut(out, "\ncheck: ")
		if exit != 0 || !found || strings.TrimSpace(check) == "" {
			t.Errorf("%s: exit %d, output %q, diagnostic %q", code, exit, out, diag)
		}
	}
}

func TestDoctorDirectory(t *testing.T) {
	cli := newInvocation("pc")
	cli.applicationAvailable = func(string) bool { t.Fatal("directory probed applications"); return false }
	run := func(want int, args ...string) string {
		t.Helper()
		code, out, diag := cli.runForTestWithRunner(t, append([]string{"doctor", "explain"}, args...), "", func(cli invocation, args []string) int {
			return cli.runWithConfigLoader(args, func() (config.Config, error) { t.Fatal("read config"); return config.Config{}, nil })
		})
		if code != want || want == 0 && diag != "" || want != 0 && out != "" {
			t.Fatalf("%v: %d %q %q", args, code, out, diag)
		}
		return out
	}
	var rows []doctorListing
	if err := json.Unmarshal([]byte(run(0, "--json", "--list")), &rows); err != nil {
		t.Fatal(err)
	}
	catalog := cli.doctorCodeCatalog("")
	if len(rows) != len(catalog) {
		t.Fatal(rows)
	}
	var names []string
	for _, row := range rows {
		entry := catalog[row.Code]
		if entry.Title != row.Title || entry.Description != row.Description {
			t.Fatal(row)
		}
		names = append(names, row.Code)
	}
	if !sort.StringsAreSorted(names) || run(0, "--list", "--plain") != strings.Join(names, "\n")+"\n" {
		t.Fatal("missing or reordered codes")
	}
	if got := run(0, "--list", "AUTH", "network", "--plain"); got != "doctor.auth.network.timeout\ndoctor.auth.network.unreachable\n" {
		t.Error(got)
	}
	if !strings.Contains(run(0, "--list", "osascript"), "doctor.macos.automation.missing") {
		t.Error("description search failed")
	}
	if run(0, "--list", "absentword", "--json") != "[]\n" || run(0, "--list", "absentword", "--plain") != "" {
		t.Error("no matches")
	}
	if got := run(0, "doctor.config.unreadable", "--plain"); strings.Count(got, "\t") != 3 || strings.Count(got, "\n") != 1 {
		t.Error(got)
	}
	run(2, "--list", " ")
	run(2, "--list", "--plain", "--json")
}

func TestMissingConfigUsesDefaultsWithoutRepair(t *testing.T) {
	cli := newInvocation("pc")
	cli.setupEnvironmentForTest(t, false, false)
	code, out, diag := cli.runForTest(t, []string{"doctor", "--quick"}, "")
	if code != 0 || !strings.Contains(out, "[OK] config_file: Using default settings.") || strings.Contains(out+diag, "config init") || strings.Contains(out, "suggested fixes") {
		t.Fatalf("exit %d, output %q, diagnostic %q", code, out, diag)
	}
	if _, err := os.Stat(config.Path()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unexpected config state: %v", err)
	}
}
