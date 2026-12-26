package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"pocketcastsctl/internal/config"
	"pocketcastsctl/internal/localplayback"
)

func TestShortcutTargets(t *testing.T) {
	for _, tc := range []struct{ short, full string }{
		{"queue", "queue api ls"}, {"queue --raw", "queue api ls --raw"}, {"queue ls", "queue ls"}, {"queue --help", "queue --help"},
		{"play 3 --browser chrome", "queue api play 3 --browser chrome"},
		{"play --search --local 3", "queue api play --search --local 3"},
		{"play -- --local", "queue api play -- --local"},
		{"pause", "web pause"}, {"status --details", "web status --details"}, {"next", "web next"}, {"prev", "web prev"}, {"toggle", "web toggle"},
		{"play --local 3 --from-start", "local play 3 --from-start"},
		{"pause --local", "local pause"}, {"status --local --json", "local status --json"},
		{"resume", "local resume"}, {"stop", "local stop"},
	} {
		got := rewriteAliases(strings.Fields(tc.short))
		if !slices.Equal(got, strings.Fields(tc.full)) {
			t.Errorf("%s => %q", tc.short, got)
		}
	}
}

func TestShortcutPlaybackAndQueue(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/up_next/list" {
			t.Errorf("unexpected request %s", r.URL.Path)
			w.WriteHeader(404)
			return
		}
		fmt.Fprint(w, `{"episodes":[{"uuid":"a1111111-1111-1111-1111-111111111111","title":"Fixture episode","playedUpTo":65}]}`)
	}))
	defer server.Close()
	t.Setenv(config.EnvConfigPath, filepath.Join(t.TempDir(), "config.json"))
	t.Setenv(config.EnvAccessToken, "synthetic-token")
	t.Setenv(config.EnvAPIBaseURL, server.URL)
	for _, tc := range []struct {
		args string
		code int
		want string
	}{
		{"queue", 0, "Fixture episode"}, {"queue --limit 1 --search Fixture --json", 0, "Fixture episode"},
		{"play 1 --browser chrome --dry-run", 0, "would play in web player: Fixture episode"},
		{"play --local 1 --dry-run", 0, "would play local audio: Fixture episode"},
		{"play --local 1 --browser chrome --dry-run", 2, "flag provided but not defined"},
		{"play 1 --local --dry-run", 2, "flag provided but not defined"},
		{"play 1 --search --local --dry-run", 1, "no episodes matched"},
	} {
		code, out, errOut := runForTest(t, strings.Fields(tc.args), "")
		if code != tc.code || !strings.Contains(out+errOut, tc.want) || (code == 0 && errOut != "") {
			t.Errorf("%s: code=%d stdout=%q stderr=%q", tc.args, code, out, errOut)
		}
	}
}

func TestShortcutsSkipConfigForHelpAndLocalControls(t *testing.T) {
	for _, args := range []string{"help play", "help pause", "help status", "help next", "help alias", "queue --help", "queue --json --help", "play 3 --help", "play --local 3 --help", "status --local --json", "alias zsh", "stop extra", "resume extra", "pause --local extra"} {
		t.Run(args, func(t *testing.T) {
			t.Setenv(config.EnvConfigPath, filepath.Join(t.TempDir(), "config.json"))
			code, out, errOut := runForTestWithRunner(t, strings.Fields(args), "", func(argv []string) int {
				return runWithConfigLoader(argv, func() (config.Config, error) { t.Fatal("loaded config"); return config.Config{}, nil })
			})
			want := 0
			if args == "status --local --json" && runtime.GOOS != "darwin" {
				want = 1
				if !strings.Contains(errOut, localplayback.ErrUnsupportedPlatform.Error()) {
					t.Fatalf("unexpected local status error: %q", errOut)
				}
			}
			if strings.HasSuffix(args, " extra") {
				want = 2
			}
			if code != want || out+errOut == "" {
				t.Fatalf("code=%d stdout=%q stderr=%q", code, out, errOut)
			}
		})
	}
}

func TestQueueShortcutRequiresConfig(t *testing.T) {
	t.Setenv(config.EnvConfigPath, filepath.Join(t.TempDir(), "config.json"))
	if err := os.WriteFile(os.Getenv(config.EnvConfigPath), []byte("{broken"), 0600); err != nil {
		t.Fatal(err)
	}
	code, out, errOut := runForTest(t, []string{"queue"}, "")
	if code != 1 || out != "" || !strings.Contains(errOut, "failed to load config") {
		t.Fatalf("queue ignored broken config: %d %q %q", code, out, errOut)
	}
}

func TestOptionalPC(t *testing.T) {
	for _, shell := range []string{"bash", "zsh", "fish"} {
		t.Run(shell, func(t *testing.T) {
			exe, err := exec.LookPath(shell)
			if err != nil {
				t.Skip(err)
			}
			dir := t.TempDir()
			code, script, stderr := runForTest(t, []string{"alias", shell}, "")
			if code != 0 || stderr != "" {
				t.Fatal(code, stderr)
			}
			if err := os.WriteFile(filepath.Join(dir, "pocketcastsctl"), []byte("#!/bin/sh\nprintf '<%s>' \"$@\"\nexit 17\n"), 0700); err != nil {
				t.Fatal(err)
			}
			flag := "-f"
			if shell == "zsh" {
				// A standard compinit setup can exist without our completion file.
				script = "autoload -Uz compinit; compinit -D\n" + script
			}
			existing := "function pc { echo existing; }\n"
			if shell == "fish" {
				flag = "--no-config"
				existing = "function pc; echo existing; end\n"
			} else if shell == "bash" {
				flag = "--norc"
				// Non-interactive Bash hides aliases from command -v.
				check := exec.Command(exe, flag, "-c", "alias pc='echo existing'\n"+script+"\n! declare -F pc")
				if out, err := check.CombinedOutput(); err != nil {
					t.Fatalf("overrode Bash alias: %s %v", out, err)
				}
			}
			for _, collision := range []bool{false, true} {
				text := script + "\npc play --local 'a b' '' '--dry-run'\n"
				want, exit := "<play><--local><a b><><--dry-run>", 17
				if collision {
					text = existing + text
					want, exit = "existing\n", 0
				}
				cmd := exec.Command(exe, flag, "-c", text)
				cmd.Env = []string{"PATH=" + dir + ":/usr/bin:/bin", "HOME=" + dir}
				got, err := cmd.CombinedOutput()
				if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != exit || string(got) != want {
					t.Errorf("collision=%t output=%q error=%v", collision, got, err)
				}
			}
		})
	}
}

func TestPCZshStartup(t *testing.T) {
	exe, err := exec.LookPath("zsh")
	if err != nil {
		t.Skip(err)
	}
	code, script, stderr := runForTest(t, []string{"alias", "zsh"}, "")
	if code != 0 || stderr != "" {
		t.Fatal(code, stderr)
	}
	for _, tc := range []struct{ name, setup, check string }{
		{"no compinit", "", `(( ${+functions[pc]} ))`},
		{"global alias", `alias -g pc='echo existing'`, `(( ! ${+functions[pc]} && ! ${+functions[echo]} && ! ${+functions[existing]} && ${+galiases[pc]} ))`},
		{"completion loaded", `autoload -Uz compinit; compinit -D; compdef _pocketcastsctl pocketcastsctl`, `[[ ${_comps[pc]} == _pocketcastsctl ]]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd := exec.Command(exe, "-f", "-c", "set -eu\n"+tc.setup+"\neval \"$1\"\n"+tc.check, "--", script)
			cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + t.TempDir()}
			if out, err := cmd.CombinedOutput(); err != nil || len(out) != 0 {
				t.Fatalf("startup: %v %s", err, out)
			}
		})
	}
}

func TestQueueShortcutRejectsUnexpectedArgumentsBeforeFetch(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("invalid queue arguments triggered a request")
		fmt.Fprint(w, `{"episodes":[]}`)
	}))
	defer server.Close()
	t.Setenv(config.EnvConfigPath, filepath.Join(t.TempDir(), "config.json"))
	t.Setenv(config.EnvAccessToken, "synthetic-token")
	t.Setenv(config.EnvAPIBaseURL, server.URL)
	for _, args := range []string{"queue --json api rm uuid", "queue --plain ls", "queue --limit 3 -- extra", "queue -", "queue --"} {
		code, out, errOut := runForTest(t, strings.Fields(args), "")
		if code != 2 || out != "" || errOut == "" {
			t.Errorf("%s: %d %q %q", args, code, out, errOut)
		}
	}
}

func TestShortcutBrowserIsolation(t *testing.T) {
	t.Setenv(config.EnvConfigPath, filepath.Join(t.TempDir(), "config.json"))
	state := []byte(`{"pid":1234}`)
	if err := os.WriteFile(config.StatePath(), state, 0600); err != nil {
		t.Fatal(err)
	}
	probe := installWebRuntimeProbe(t)
	for _, name := range []string{"pause", "status", "next", "prev", "toggle"} {
		before := len(probe.controllerOptions)
		code, _, errOut := runForTest(t, []string{name, "--browser", "safari", "--url-contains", "--local"}, "")
		if code != 2 || !strings.Contains(errOut, "web controller probe") || len(probe.controllerOptions) != before+1 {
			t.Fatalf("%s: %d %q", name, code, errOut)
		}
		if options := probe.controllerOptions[before]; options.Browser != "safari" || options.URLContains != "--local" {
			t.Fatalf("misrouted %s: %+v", name, options)
		}
	}
	for _, args := range []string{"pause --local --browser chrome", "status --local --details", "next --local", "resume --browser safari", "stop --help"} {
		code, _, _ := runForTest(t, strings.Fields(args), "")
		want := 2
		if args == "stop --help" {
			want = 0
		}
		if code != want || len(probe.controllerOptions) != 5 {
			t.Fatalf("unexpected dispatch: %s (%d)", args, code)
		}
	}
	if got, err := os.ReadFile(config.StatePath()); err != nil || string(got) != string(state) {
		t.Fatal("local state changed", err)
	}
}
