package main

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"pocketcastsctl/internal/authn"
	"pocketcastsctl/internal/config"
)

func TestAuthOutputModeMatrix(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	store := newCommandMemoryStore()
	credentialStoreCalls := 0
	previousCredentialStoreFactory := cli.credentialStoreFactory
	cli.credentialStoreFactory = func() authn.Store {
		credentialStoreCalls++
		return store
	}
	t.Cleanup(func() { cli.credentialStoreFactory = previousCredentialStoreFactory })

	browserReaderCalls := 0
	previousBrowserReaderFactory := cli.browserReaderFactory
	cli.browserReaderFactory = func() authn.BrowserReader {
		browserReaderCalls++
		return commandBrowserReader{}
	}
	t.Cleanup(func() { cli.browserReaderFactory = previousBrowserReaderFactory })

	commands := []struct {
		name                string
		args                []string
		wantCode            int
		wantHumanOutput     string
		humanOutputToStdout bool
	}{
		{
			name:            "login",
			args:            []string{"auth", "login"},
			wantCode:        2,
			wantHumanOutput: "auth login: email is required",
		},
		{
			name:            "import-browser",
			args:            []string{"auth", "import-browser"},
			wantCode:        2,
			wantHumanOutput: "auth import-browser: --browser is required",
		},
		{
			name:            "refresh",
			args:            []string{"auth", "refresh"},
			wantCode:        1,
			wantHumanOutput: "auth refresh:",
		},
		{
			name:                "status",
			args:                []string{"auth", "status"},
			wantCode:            0,
			wantHumanOutput:     "auth status:",
			humanOutputToStdout: true,
		},
		{
			name:                "verify",
			args:                []string{"auth", "verify"},
			wantCode:            1,
			wantHumanOutput:     "auth verify:",
			humanOutputToStdout: true,
		},
		{
			name:                "logout",
			args:                []string{"auth", "logout"},
			wantCode:            0,
			wantHumanOutput:     "auth logout: OK",
			humanOutputToStdout: true,
		},
	}

	modes := []struct {
		name     string
		flags    []string
		mode     authOutputMode
		conflict bool
	}{
		{name: "human", mode: authOutputHuman},
		{name: "plain", flags: []string{"--plain"}, mode: authOutputPlain},
		{name: "json", flags: []string{"--json"}, mode: authOutputJSON},
		{name: "conflict", flags: []string{"--json", "--plain"}, conflict: true},
	}

	for _, command := range commands {
		for _, mode := range modes {
			t.Run(command.name+"/"+mode.name, func(t *testing.T) {
				credentialStoreCalls = 0
				browserReaderCalls = 0
				args := append(append([]string{}, command.args...), mode.flags...)

				code, stdout, stderr := cli.runForTest(t, args, "")
				wantCode := command.wantCode
				if mode.conflict {
					wantCode = 2
				}
				if code != wantCode {
					t.Fatalf("exit code = %d, want %d; stdout=%q stderr=%q", code, wantCode, stdout, stderr)
				}

				if mode.conflict {
					if strings.TrimSpace(stdout) != "" {
						t.Fatalf("stdout = %q, want empty", stdout)
					}
					if !strings.Contains(stderr, "use only one of --json or --plain") {
						t.Fatalf("stderr missing output conflict: %q", stderr)
					}
					if credentialStoreCalls != 0 || browserReaderCalls != 0 {
						t.Fatalf("conflict performed external setup: credential stores=%d browser readers=%d", credentialStoreCalls, browserReaderCalls)
					}
				} else {
					switch mode.mode {
					case authOutputHuman:
						if command.humanOutputToStdout {
							if !strings.Contains(stdout, command.wantHumanOutput) {
								t.Fatalf("stdout missing %q: %q", command.wantHumanOutput, stdout)
							}
							if strings.TrimSpace(stderr) != "" {
								t.Fatalf("stderr = %q, want empty for human output", stderr)
							}
						} else {
							if strings.TrimSpace(stdout) != "" {
								t.Fatalf("stdout = %q, want empty", stdout)
							}
							if !strings.Contains(stderr, command.wantHumanOutput) {
								t.Fatalf("stderr missing %q: %q", command.wantHumanOutput, stderr)
							}
						}
					case authOutputPlain:
						if !strings.Contains(stdout, "\t") {
							t.Fatalf("stdout is not plain key/value output: %q", stdout)
						}
					case authOutputJSON:
						if !json.Valid([]byte(stdout)) {
							t.Fatalf("stdout is not valid JSON: %q", stdout)
						}
					default:
						t.Fatalf("unsupported test mode %d", mode.mode)
					}
				}

				if mode.mode != authOutputHuman && !mode.conflict && strings.TrimSpace(stderr) != "" {
					t.Fatalf("stderr = %q, want empty for machine output", stderr)
				}
			})
		}
	}
}

func TestAuthOutputConflictTakesValidationPrecedence(t *testing.T) {
	tests := []struct {
		name       string
		args       []string
		notContain string
	}{
		{
			name:       "login positional argument",
			args:       []string{"auth", "login", "--json", "--plain", "extra"},
			notContain: "usage: pocketcastsctl auth login",
		},
		{
			name:       "import-browser missing browser",
			args:       []string{"auth", "import-browser", "--json", "--plain"},
			notContain: "--browser is required",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, stdout, stderr := runForTest(t, tt.args, "")
			if code != 2 {
				t.Fatalf("exit code = %d, want 2", code)
			}
			if strings.TrimSpace(stdout) != "" {
				t.Fatalf("stdout = %q, want empty", stdout)
			}
			if !strings.Contains(stderr, "use only one of --json or --plain") {
				t.Fatalf("stderr missing output conflict: %q", stderr)
			}
			if strings.Contains(stderr, tt.notContain) {
				t.Fatalf("stderr contains lower-priority validation %q: %q", tt.notContain, stderr)
			}
		})
	}
}

func TestAuthPlainFieldBoundaries(t *testing.T) {
	cli := newInvocation("pocketcastsctl")
	cli.setupEnvironmentForTest(t, false, false)
	const raw = "prefix\nsource\tfixture\rend"
	const normalized = "prefix source fixture end"
	t.Setenv(config.EnvURLContains, raw)
	code, plain, stderr := cli.runForTest(t, []string{"auth", "status", "--plain"}, "")
	if code != 0 || strings.Count(plain, "\nsource\t") != 1 || !strings.Contains(plain, "url_contains\t"+normalized+"\n") {
		t.Errorf("status exit=%d, stdout=%q stderr=%q", code, plain, stderr)
	}
	code, out, stderr := cli.runForTest(t, []string{"auth", "status", "--json"}, "")
	var result map[string]any
	if code != 0 || json.Unmarshal([]byte(out), &result) != nil || result["url_contains"] != raw {
		t.Errorf("status JSON lost original value: exit=%d stdout=%q stderr=%q", code, out, stderr)
	}
	t.Setenv(config.EnvConfigPath, filepath.Join(t.TempDir(), raw+".json"))
	writeEffectiveConfigForTest(t, config.Default())
	_, doctor, _ := cli.runForTest(t, []string{"doctor", "--quick", "--plain"}, "")
	if !strings.Contains(doctor, normalized+".json\n") {
		t.Errorf("doctor config path split a row: %q", doctor)
	}
	var rendered strings.Builder
	cli.stdout = &rendered
	cli.renderAuthCommandError("auth login", "auth.login.failed", errors.New(raw), authOutputPlain, 1)
	cli.renderAuthSuccess("auth import-browser", authn.SessionMetadata{Method: raw, Scope: raw}, "chrome", raw, authOutputPlain)
	cli.renderSetupOutput(setupReport{Steps: []setupStep{{Message: raw, Hint: raw}}, Error: raw, Next: []string{raw}}, setupOptions{plainOut: true}, 1)
	for _, key := range []string{"error", "method", "scope", "profile", "step_1_message", "step_1_hint", "next_1"} {
		if !strings.Contains(rendered.String(), key+"\t"+normalized+"\n") {
			t.Errorf("missing normalized field %q", key)
		}
	}
	if strings.Contains(rendered.String(), raw) {
		t.Errorf("plain output contains a split field: %q", rendered.String())
	}
}
