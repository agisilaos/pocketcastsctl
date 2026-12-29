//go:build darwin || linux

package main

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/creack/pty"

	"pocketcastsctl/internal/config"
)

func (cli *invocation) setupSignedOutForTest(t *testing.T) *commandMemoryStore {
	t.Helper()
	store := cli.setupEnvironmentForTest(t, false, false)
	t.Setenv(config.EnvAccessToken, "")
	cli.useCommandBrowserReader(t, commandBrowserReader{})
	return store
}

func TestSetupAuthSwitchToEmail(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	cli.setupSignedOutForTest(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/user/login_pocket_casts":
			fmt.Fprint(w, `{"accessToken":"test-session","expiresIn":3600,"tokenType":"Bearer"}`)
		case "/up_next/list":
			fmt.Fprint(w, `{"episodes":[]}`)
		default:
			t.Errorf("unexpected request to %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	configureAPIBaseURLForTest(t, server.URL)

	code, stdout, stderr := cli.runSetupTerminal(t, []string{"setup", "auth"}, "2\nsafari\nmaybe\nYES\nperson@example.invalid\ntest-password\n")
	if code != 0 || !strings.Contains(stdout, "auth login: OK") ||
		!strings.Contains(stderr, "no valid Pocket Casts session") ||
		strings.Count(stderr, "email and password instead?") != 2 ||
		!strings.Contains(stderr, "Choose yes or no.") ||
		!strings.Contains(stderr, "Pocket Casts password (hidden)") ||
		strings.Count(stderr, "How would you like to sign in?") != 1 ||
		strings.Contains(stderr, "next:") {
		t.Fatalf("exit=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	saved, err := config.Load()
	if err != nil || saved.Auth.Method != "password" || saved.Browser != "chrome" {
		t.Fatalf("method=%q browser=%q err=%v", saved.Auth.Method, saved.Browser, err)
	}
}

func TestSetupDeclineEmailKeepsImportError(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	cli.setupSignedOutForTest(t)
	for _, response := range []string{"n\n", "\n", "\x04"} {
		code, stdout, stderr := cli.runSetupTerminal(t, []string{"setup"}, "2\nsafari\n"+response)
		if code != 1 || stdout != "" || !strings.Contains(stderr, "email and password instead? [y/N]") ||
			!strings.Contains(stderr, "auth import-browser --browser safari") ||
			strings.Contains(stderr, "Pocket Casts email:") || strings.Contains(stderr, "step 3/4") {
			t.Errorf("response=%q exit=%d stdout=%q stderr=%q", response, code, stdout, stderr)
		}
	}
}

func TestSetupSwitchEmailFailure(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	cli.setupSignedOutForTest(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()
	configureAPIBaseURLForTest(t, server.URL)

	code, _, stderr := cli.runSetupTerminal(t, []string{"setup"}, "2\ndia\ny\n\x04")
	if code != 2 || !strings.Contains(stderr, "sign-in canceled") || strings.Contains(stderr, "terminal login failed") {
		t.Errorf("canceled email prompt exit=%d stderr=%q", code, stderr)
	}
	code, _, stderr = cli.runSetupTerminal(t, []string{"setup"}, "2\ndia\ny\nperson@example.invalid\ntest-password\n")
	if code != 1 || !strings.Contains(stderr, "email or password") ||
		!strings.Contains(stderr, "pocketcastsctl auth login") || !strings.Contains(stderr, "auth import-browser --browser dia") ||
		strings.Contains(stderr, "step 3/4") {
		t.Errorf("rejected login exit=%d stderr=%q", code, stderr)
	}
}

func TestSetupEmailOfferOnlyInGuidedSetup(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	cli.setupSignedOutForTest(t)
	for command, wantCode := range map[string]int{
		"auth import-browser --browser safari": 1,
		"setup --no-input":                     0,
		"setup --json":                         0,
		"setup --plain":                        0,
	} {
		code, stdout, stderr := cli.runSetupTerminal(t, strings.Fields(command), "2\nsafari\ny\n")
		if code != wantCode || strings.Contains(stdout+stderr, "email and password instead?") ||
			strings.Contains(stderr, "Pocket Casts email:") {
			t.Errorf("%s exit=%d stdout=%q stderr=%q", command, code, stdout, stderr)
		}
	}
}

func TestSetupImportBlockedForBothMethods(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	cli.setupSignedOutForTest(t)
	configureAPIBaseURLForTest(t, "https://saved.example")
	t.Setenv(config.EnvAPIBaseURL, "https://temporary.example")
	code, _, stderr := cli.runSetupTerminal(t, []string{"setup"}, "2\nsafari\ny\n")
	if code != 1 || !strings.Contains(stderr, "API base URL is overridden") ||
		strings.Contains(stderr, "email and password instead?") || strings.Contains(stderr, "auth login:") {
		t.Fatalf("exit=%d stderr=%q", code, stderr)
	}
}

func TestSetupBrowserVerificationFailure(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	for _, status := range []int{http.StatusUnauthorized, http.StatusServiceUnavailable} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			cli.setupSignedOutForTest(t)
			cli.useCommandBrowserReader(t, commandBrowserReader{
				profiles: []string{"Default"},
				values:   map[string][]string{"Default": {`{"accessToken":"test-cookie","expiresIn":3600}`}},
			})
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(status)
			}))
			defer server.Close()
			configureAPIBaseURLForTest(t, server.URL)

			code, stdout, stderr := cli.runSetupTerminal(t, []string{"setup"}, "2\nchrome\nn\n")
			rejected := status == http.StatusUnauthorized
			if code != 1 || stdout != "" || strings.Contains(stderr, "test-cookie") ||
				strings.Contains(stderr, "email and password instead?") != rejected ||
				strings.Contains(stderr, "rejected") != rejected ||
				(!rejected && !strings.Contains(stderr, "network")) {
				t.Fatalf("exit=%d stdout=%q stderr=%q", code, stdout, stderr)
			}
		})
	}
}

func TestSetupBrowserProfileRetry(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	store := cli.setupSignedOutForTest(t)
	cli.useCommandBrowserReader(t, commandBrowserReader{
		profiles: []string{"Default", "Profile 1"},
		values: map[string][]string{
			"Default":   {`{"accessToken":"first","expiresIn":3600}`},
			"Profile 1": {`{"accessToken":"second","expiresIn":3600}`},
		},
	})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"episodes":[]}`)
	}))
	defer server.Close()
	configureAPIBaseURLForTest(t, server.URL)

	code, _, stderr := cli.runSetupTerminal(t, []string{"setup", "auth"}, "2\nchrome\n9\n\x04")
	if code != 2 || strings.Count(stderr, "Choose a profile:") != 2 || strings.Contains(stderr, "email and password instead?") {
		t.Fatalf("closed input exit=%d stderr=%q", code, stderr)
	}
	code, stdout, stderr := cli.runSetupTerminal(t, []string{"setup", "auth"}, "2\nchrome\ntypo\n2\n")
	if code != 0 || !strings.Contains(stdout, "auth import-browser: OK") ||
		strings.Count(stderr, "Choose a profile:") != 2 || strings.Contains(stderr, "email and password instead?") {
		t.Fatalf("exit=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	saved, err := config.Load()
	if err != nil || store.saves != 1 || store.credentials[saved.Auth.SessionKey].AccessToken != "second" {
		t.Fatalf("expected only the selected profile to be saved, saves=%d err=%v", store.saves, err)
	}
}

func TestSetupLostSignInConfirmation(t *testing.T) {
	for _, tc := range []struct{ name, answers string }{
		{"login", "1\nperson@example.invalid\ntest-password\n"},
		{"import", "2\nchrome\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cli := newInvocation("pc")
			store := cli.setupSignedOutForTest(t)
			const session = `{"accessToken":"test-session","expiresIn":3600,"tokenType":"Bearer"}`
			cli.useCommandBrowserReader(t, commandBrowserReader{profiles: []string{"Default"}, values: map[string][]string{"Default": {session}}})
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/user/login_pocket_casts":
					fmt.Fprint(w, session)
				case "/up_next/list":
					fmt.Fprint(w, `{"episodes":[]}`)
				default:
					t.Errorf("unexpected path %s", r.URL.Path)
				}
			}))
			defer server.Close()
			configureAPIBaseURLForTest(t, server.URL)
			code, _, diag := cli.runSetupTerminalWithOutput(t, []string{"setup", "auth"}, tc.answers, &shortWriter{limit: 1})
			if code != 1 || store.saves != 1 || !strings.Contains(diag, "succeeded") || strings.Contains(diag, "next: run") || strings.Contains(diag, "import failed") || strings.Contains(diag, "test-session") {
				t.Fatalf("exit %d, saves %d, stderr %q", code, store.saves, diag)
			}
		})
	}
}

func (cli *invocation) runSetupTerminal(t *testing.T, args []string, answers string) (int, string, string) {
	t.Helper()
	return cli.runSetupTerminalWithOutput(t, args, answers, nil)
}

func (cli *invocation) runSetupTerminalWithOutput(t *testing.T, args []string, answers string, out io.Writer) (int, string, string) {
	t.Helper()
	master, slave, err := pty.Open()
	if err != nil {
		t.Fatal(err)
	}
	// Close the master first so macOS need not drain unread terminal echo.
	defer slave.Close()
	defer master.Close()
	// Close the terminal if a regression introduces an extra prompt.
	timeout := time.AfterFunc(5*time.Second, func() { master.Close() })
	defer timeout.Stop()
	if _, err := master.WriteString(answers); err != nil {
		t.Fatal(err)
	}
	return cli.runForTestWithRunner(t, args, "", func(cli invocation, args []string) int {
		cli.stdin = slave
		if out != nil {
			cli.stdout = out
		}
		return cli.run(args)
	})
}
