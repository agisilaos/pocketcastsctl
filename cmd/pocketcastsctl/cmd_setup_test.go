package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"pocketcastsctl/internal/config"
)

// Use only synthetic credentials, an HTTP fixture, and scratch executables.
func (cli *invocation) setupEnvironmentForTest(t *testing.T, warning, blocking bool) *commandMemoryStore {
	t.Helper()
	t.Setenv(config.EnvConfigPath, filepath.Join(t.TempDir(), "config.json"))
	t.Setenv(config.EnvBrowser, "")
	t.Setenv(config.EnvBrowserApp, "")
	t.Setenv(config.EnvURLContains, "")
	t.Setenv(config.EnvAPIBaseURL, "")
	t.Setenv(config.EnvAccessToken, "synthetic-setup-token")
	store := cli.useCommandMemoryStore(t)
	bin := t.TempDir()
	for _, name := range []string{"osascript", "mpv", "fzf"} {
		if (warning && name == "fzf") || (blocking && name == "osascript") {
			continue
		}
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin)
	previous := cli.applicationAvailable
	cli.applicationAvailable = func(string) bool { return true }
	t.Cleanup(func() { cli.applicationAvailable = previous })
	return store
}

func TestSetupWithoutWebPlayer(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	cli.setupEnvironmentForTest(t, false, false)
	cli.applicationAvailable = func(name string) bool { return name == "Safari" }
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"episodes":[]}`)
	}))
	defer server.Close()
	configureAPIBaseURLForTest(t, server.URL)

	if code, _, _ := cli.runForTest(t, []string{"doctor", "--quick"}, ""); code != 1 {
		t.Errorf("doctor should still report missing Chrome, exit=%d", code)
	}
	if code, output, _ := cli.runForTest(t, []string{"setup", "check", "--json"}, ""); code != 1 ||
		!strings.Contains(output, "Chrome") || !strings.Contains(output, "Web Player") ||
		!strings.Contains(output, "pocketcastsctl setup --json") {
		t.Errorf("strict check should explain browser failure and local alternative, exit=%d output=%s", code, output)
	}
	code, stdout, stderr := cli.runForTest(t, []string{"setup", "--json"}, "")
	var report setupReport
	if err := json.Unmarshal([]byte(stdout), &report); err != nil || code != 0 || report.Status != "warn" ||
		len(report.Steps) != 4 || report.Steps[3].ID != "ready" ||
		!strings.Contains(report.Steps[0].Message, "Chrome") || !strings.Contains(report.Steps[0].Message, "Web Player") {
		t.Fatalf("exit=%d stdout=%s stderr=%q", code, stdout, stderr)
	}
	cfg, err := config.Load()
	if err != nil || cfg.Browser != "chrome" {
		t.Fatalf("setup changed the playback browser to %q, err=%v", cfg.Browser, err)
	}
	t.Setenv(config.EnvAccessToken, "")
	code, _, stderr = cli.runForTest(t, []string{"setup"}, "")
	if code != 0 || !strings.Contains(stderr, "Chrome") || !strings.Contains(stderr, "Web Player") ||
		!strings.Contains(stderr, "step 2/4") {
		t.Fatalf("signed out: exit=%d stderr=%q", code, stderr)
	}
}

func TestSetupUnavailableKeychain(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	cli.setupEnvironmentForTest(t, false, false)
	t.Setenv(config.EnvAccessToken, "")
	cfg := config.Default()
	cfg.Auth.SessionKey = "unavailable"
	writeEffectiveConfigForTest(t, cfg)
	for _, command := range []string{"setup", "setup --json", "setup check --json", "setup auth --plain"} {
		code, stdout, stderr := cli.runForTest(t, strings.Fields(command), "")
		output := stdout + stderr
		if code != 1 || !strings.Contains(output, "active Keychain session is unavailable") ||
			!strings.Contains(output, "restore Keychain access") || strings.Contains(output, "auth login") ||
			strings.Contains(output, "Sign-in required") || strings.Contains(output, "import-browser") {
			t.Errorf("%s exit=%d stdout=%q stderr=%q", command, code, stdout, stderr)
		}
	}
}

func TestSetupCheckGuidance(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	cli.setupEnvironmentForTest(t, true, false)
	cfg := config.Default()
	result := cli.setupStepCheck(cfg, "run")
	if result.step.Status != "warn" || !strings.Contains(result.step.Message, "fzf") ||
		!strings.Contains(result.step.Message, "default settings") {
		t.Errorf("unexplained optional warnings: %+v", result)
	}
	cfg.URLContains = ""
	if result := cli.setupStepCheck(cfg, "run"); result.exitCode != 1 || !strings.Contains(result.step.Message, "url-contains") {
		t.Errorf("invalid browser configuration should block setup: %+v", result)
	}
}

func TestSetupReportOutcomes(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	tests := []struct {
		name         string
		command      string
		warning      bool
		blocking     bool
		missingAuth  bool
		legacyAuth   bool
		reloadError  bool
		apiStatus    int
		wantCode     int
		wantStatus   string
		wantVerified bool
		wantSteps    []string
		wantNext     bool
		wantRequests int
	}{
		{name: "all success", command: "run", apiStatus: 200, wantVerified: true, wantStatus: "ok", wantSteps: []string{"check:ok", "auth:ok", "verify:ok", "ready:ok"}, wantNext: true, wantRequests: 1},
		{name: "warning survives ready", command: "run", warning: true, apiStatus: 200, wantVerified: true, wantStatus: "warn", wantSteps: []string{"check:warn", "auth:ok", "verify:ok", "ready:ok"}, wantNext: true, wantRequests: 1},
		{name: "verify accepted", command: "verify", apiStatus: 200, wantVerified: true, wantStatus: "ok", wantSteps: []string{"verify:ok"}, wantRequests: 1},
		{name: "warning only check", command: "check", warning: true, wantStatus: "warn", wantSteps: []string{"check:warn"}},
		{name: "missing auth run", command: "run", missingAuth: true, wantStatus: "warn", wantSteps: []string{"check:warn", "auth:skip"}, wantNext: true},
		{name: "skipped auth", command: "auth", missingAuth: true, wantStatus: "warn", wantSteps: []string{"auth:skip"}, wantNext: true},
		{name: "missing osascript", command: "run", blocking: true, apiStatus: 200, wantVerified: true, wantStatus: "warn", wantSteps: []string{"check:warn", "auth:ok", "verify:ok", "ready:ok"}, wantNext: true, wantRequests: 1},
		{name: "blocking check", command: "check", blocking: true, wantCode: 1, wantStatus: "fail", wantSteps: []string{"check:fail"}},
		{name: "verify rejected after warning", command: "run", warning: true, apiStatus: 401, wantCode: 1, wantStatus: "fail", wantSteps: []string{"check:warn", "auth:ok", "verify:fail"}, wantRequests: 1},
		{name: "verify missing auth", command: "verify", missingAuth: true, wantCode: 1, wantStatus: "fail", wantSteps: []string{"verify:fail"}},
		{name: "verify transient", command: "verify", apiStatus: 503, wantCode: 1, wantStatus: "fail", wantSteps: []string{"verify:fail"}, wantRequests: 1},
		{name: "reload failure", command: "run", reloadError: true, wantCode: 1, wantStatus: "fail", wantSteps: []string{"check:ok", "auth:ok", "config:fail"}},
		{name: "legacy reload failure", command: "run", legacyAuth: true, reloadError: true, wantCode: 1, wantStatus: "fail", wantSteps: []string{"check:warn", "auth:ok", "config:fail"}},
		{name: "auth disappears on reload", command: "run", legacyAuth: true, wantStatus: "warn", wantSteps: []string{"check:warn", "auth:ok", "config:warn"}},
	}
	for _, tt := range tests {
		for _, mode := range []string{"json", "plain", "human"} {
			t.Run(tt.name+"/"+mode, func(t *testing.T) {
				cli.setupEnvironmentForTest(t, tt.warning, tt.blocking)
				if tt.missingAuth || tt.legacyAuth {
					t.Setenv(config.EnvAccessToken, "")
				}
				requests := 0
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					requests++
					if r.URL.Path != "/up_next/list" || r.Header.Get("Authorization") != "Bearer synthetic-setup-token" {
						t.Errorf("unexpected request: %s auth=%q", r.URL.Path, r.Header.Get("Authorization"))
					}
					status := tt.apiStatus
					if status == 0 {
						status = http.StatusOK
					}
					writeVerificationStatus(w, status)
					_, _ = w.Write([]byte(`{"episodes":[]}`))
				}))
				defer server.Close()
				cfg := config.Default()
				cfg.APIBaseURL = server.URL
				writeEffectiveConfigForTest(t, cfg)
				if tt.legacyAuth {
					cfg.APIHeaders["Authorization"] = "Bearer synthetic-setup-token"
				}
				loadCalls := 0
				reloadErr := errors.New("synthetic reload failure")
				loader := func() (config.Config, error) {
					loadCalls++
					if tt.reloadError {
						return config.Config{}, reloadErr
					}
					reloaded := cfg
					if tt.legacyAuth {
						reloaded.APIHeaders = map[string]string{}
					}
					return reloaded, nil
				}
				args := []string{tt.command, "--no-input"}
				if mode != "human" {
					args = append(args, "--"+mode)
				}
				code, stdout, stderr := cli.runForTestWithRunner(t, args, "", func(cli invocation, args []string) int {
					return cli.runSetup(args, cfg, loader)
				})
				if code != tt.wantCode || requests != tt.wantRequests {
					t.Fatalf("code=%d requests=%d stdout=%q stderr=%q", code, requests, stdout, stderr)
				}
				wantReloads := 0
				if tt.command == "run" {
					wantReloads = 1
				}
				if loadCalls != wantReloads {
					t.Fatalf("reloads=%d, want %d", loadCalls, wantReloads)
				}
				if mode == "human" {
					if tt.wantVerified && (!strings.Contains(stdout, "API session verified.") || strings.Contains(stdout, "play 1")) {
						t.Fatalf("unexpected verification summary: %q", stdout)
					}
					if tt.wantVerified && tt.command == "run" && !strings.Contains(stdout, "pocketcastsctl queue api ls") {
						t.Fatalf("missing Up Next action: %q", stdout)
					}
					if tt.missingAuth && tt.wantCode == 0 && (!strings.Contains(stdout, "Setup incomplete") ||
						!strings.Contains(stdout, "pocketcastsctl setup in a terminal") ||
						!strings.Contains(stdout, "help auth login") || !strings.Contains(stdout, "auth verify --json")) {
						t.Fatalf("missing sign-in guidance: %q", stdout)
					}
					if strings.Contains(stderr, "next:") != (tt.wantCode != 0) {
						t.Fatalf("unexpected human recovery: stdout=%q stderr=%q", stdout, stderr)
					}
					if strings.Contains(stderr, "How would you like to sign in?") {
						t.Fatal("no-input prompted for auth")
					}
					return
				}
				var report setupReport
				var verified string
				if mode == "json" {
					var fields map[string]json.RawMessage
					if err := json.Unmarshal([]byte(stdout), &fields); err != nil {
						t.Fatal(err)
					}
					verified = string(fields["api_verified"])
					if err := json.Unmarshal([]byte(stdout), &report); err != nil {
						t.Fatalf("JSON: %v; stdout=%q", err, stdout)
					}
				} else {
					fields := map[string]string{}
					for _, line := range strings.Split(strings.TrimSpace(stdout), "\n") {
						key, value, ok := strings.Cut(line, "\t")
						if !ok {
							t.Fatalf("non-report stdout: %q", line)
						}
						fields[key] = value
					}
					verified = fields["api_verified"]
					report.Status, report.Error = fields["status"], fields["error"]
					report.Command, report.Mode = fields["command"], fields["mode"]
					for i := 1; fields[fmt.Sprintf("step_%d_id", i)] != ""; i++ {
						prefix := fmt.Sprintf("step_%d_", i)
						report.Steps = append(report.Steps, setupStep{ID: fields[prefix+"id"], Status: fields[prefix+"status"], Message: fields[prefix+"message"], Hint: fields[prefix+"hint"]})
					}
					for i := 1; fields[fmt.Sprintf("next_%d", i)] != ""; i++ {
						report.Next = append(report.Next, fields[fmt.Sprintf("next_%d", i)])
					}
				}
				wantVerified := ""
				if tt.command == "run" || tt.command == "verify" {
					wantVerified = fmt.Sprint(tt.wantVerified)
				}
				if verified != wantVerified {
					t.Fatalf("api_verified=%q, want %q", verified, wantVerified)
				}
				if tt.wantVerified && tt.command == "run" && !reflect.DeepEqual(report.Next, []string{"pocketcastsctl queue api ls"}) {
					t.Fatalf("unexpected verified next steps: %v", report.Next)
				}
				if tt.missingAuth && tt.wantCode == 0 && (len(report.Next) != 2 || !strings.Contains(report.Next[0], "--password-stdin") || !strings.Contains(report.Next[1], "auth import-browser")) {
					t.Fatalf("missing sign-in alternatives: %v", report.Next)
				}
				if report.Status != tt.wantStatus || report.Command != tt.command || report.Mode != "agentic" || (len(report.Next) > 0) != tt.wantNext {
					t.Fatalf("unexpected report: %+v", report)
				}
				steps := []string{}
				for _, step := range report.Steps {
					steps = append(steps, step.ID+":"+step.Status)
				}
				if !reflect.DeepEqual(steps, tt.wantSteps) {
					t.Fatalf("steps=%v, want %v", steps, tt.wantSteps)
				}
				if tt.wantCode != 0 {
					last := report.Steps[len(report.Steps)-1]
					if tt.reloadError && !strings.Contains(report.Error, reloadErr.Error()) {
						t.Fatalf("missing reload error: %q", report.Error)
					}
					if report.Error != last.Message || report.Error == "" || last.Hint == "" {
						t.Fatalf("failure lacks error/hint: %+v", report)
					}
					if tt.apiStatus == 503 && !strings.Contains(last.Hint, "checking network") {
						t.Fatalf("transient recovery hint=%q", last.Hint)
					}
				} else if report.Error != "" {
					t.Fatalf("non-failing report error=%q", report.Error)
				}
			})
		}
	}
}

func TestRejectedEnvironmentTokenRecovery(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	cli.setupEnvironmentForTest(t, false, false)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()
	configureAPIBaseURLForTest(t, server.URL)
	for _, command := range []string{
		"setup", "setup --json", "setup verify --plain", "auth verify", "doctor --full --fix",
		"queue api ls", "queue api play --dry-run 1", "queue api pick --no-play",
		"queue api bump --dry-run 1", "queue api move --dry-run 1 2", "queue api dedupe --dry-run",
	} {
		t.Run(command, func(t *testing.T) {
			code, stdout, stderr := cli.runForTest(t, strings.Fields(command), "")
			output := stdout + stderr
			if code != 1 || !strings.Contains(output, "Replace or unset POCKETCASTS_ACCESS_TOKEN") ||
				strings.Contains(output, "auth login") || strings.Contains(output, "import-browser") ||
				strings.Contains(output, "synthetic-setup-token") {
				t.Fatalf("exit=%d output=%q", code, output)
			}
		})
	}
}

func TestSetupImportKeepsPlaybackBrowser(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	cli.setupEnvironmentForTest(t, false, false)
	t.Setenv(config.EnvAccessToken, "")
	cli.useCommandBrowserReader(t, commandBrowserReader{
		profiles: []string{"Default"},
		values:   map[string][]string{"Default": {`{"accessToken":"imported-session","expiresIn":3600,"tokenType":"Bearer"}`}},
	})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/up_next/list" || r.Header.Get("Authorization") != "Bearer imported-session" {
			t.Error("expected queue verification with imported session")
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		fmt.Fprint(w, `{"episodes":[]}`)
	}))
	defer server.Close()
	cfg := config.Default()
	cfg.Browser, cfg.APIBaseURL = "safari", server.URL
	writeEffectiveConfigForTest(t, cfg)
	code, stdout, stderr := cli.runForTestWithRunner(t, nil, "2\nfirefox\nchrome\n", func(cli invocation, _ []string) int {
		return cli.setupStepAuth(cfg, setupOptions{}).exitCode
	})
	if code != 0 || strings.Contains(stdout+stderr, "imported-session") {
		t.Fatalf("browser import failed or exposed credentials, exit=%d", code)
	}
	saved, err := config.Load()
	if err != nil || saved.Browser != "safari" || saved.Auth.Method != "browser-chrome" {
		t.Fatalf("browser=%q method=%q err=%v", saved.Browser, saved.Auth.Method, err)
	}
	code, stdout, stderr = cli.runForTest(t, []string{"queue", "api", "ls", "--json"}, "")
	if code != 0 || strings.TrimSpace(stdout) != "[]" {
		t.Fatalf("could not list with imported session, exit=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
}

func TestSetupAuthFailureOutcome(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	for _, tt := range []struct {
		name, input, message, hint string
		wantCode                   int
	}{
		{name: "closed input", input: "", wantCode: 2, message: "sign-in canceled", hint: "run `pocketcastsctl setup` in a terminal"},
		{name: "closed browser prompt", input: "2\n", wantCode: 2, message: "sign-in canceled", hint: "run `pocketcastsctl setup` in a terminal"},
		{name: "terminal login fails", input: "1\n", wantCode: 2, message: "terminal login failed", hint: "run `pocketcastsctl auth login`"},
		{name: "corrected choices", input: "3\n2\nfirefox\n\nSafari\n", wantCode: 1, message: "browser session import failed", hint: "run `pocketcastsctl auth import-browser --browser safari`"},
		{name: "browser session missing", input: "2\nchrome\n", wantCode: 1, message: "browser session import failed", hint: "run `pocketcastsctl auth import-browser --browser chrome`"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cli.setupEnvironmentForTest(t, false, false)
			t.Setenv(config.EnvAccessToken, "")
			cli.useCommandBrowserReader(t, commandBrowserReader{})
			var outcome setupOutcome
			code, stdout, stderr := cli.runForTestWithRunner(t, nil, tt.input, func(cli invocation, _ []string) int {
				outcome = cli.setupStepAuth(config.Default(), setupOptions{})
				return outcome.exitCode
			})
			if code != tt.wantCode || stdout != "" || !strings.Contains(stderr, "How would you like to sign in?") ||
				!strings.Contains(stderr, "signed-in session") {
				t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
			}
			if tt.name == "corrected choices" && (strings.Count(stderr, "Method [1]") != 2 ||
				strings.Count(stderr, "Browser (chrome, dia or safari)") != 3 ||
				!strings.Contains(stderr, "Choose 1 or 2") || strings.Contains(stderr, "--browser firefox")) {
				t.Fatalf("invalid choice recovery: %q", stderr)
			}
			if outcome.step.ID != "auth" || outcome.step.Status != "fail" || len(outcome.next) != 0 ||
				outcome.step.Message != tt.message || outcome.step.Hint != tt.hint {
				t.Fatalf("outcome=%+v, want failure %q with hint %q", outcome, tt.message, tt.hint)
			}
		})
	}
}
