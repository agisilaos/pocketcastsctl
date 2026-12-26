//go:build darwin || linux

package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/creack/pty"

	"pocketcastsctl/internal/config"
)

func TestSetupAuthSwitchToEmail(t *testing.T) {
	setupEnvironmentForTest(t, false, false)
	t.Setenv(config.EnvAccessToken, "")
	useCommandBrowserReader(t, commandBrowserReader{})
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

	code, stdout, stderr := runSetupTerminal(t, []string{"setup", "auth"}, "2\nsafari\nmaybe\nYES\nperson@example.invalid\ntest-password\n")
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
	setupEnvironmentForTest(t, false, false)
	t.Setenv(config.EnvAccessToken, "")
	useCommandBrowserReader(t, commandBrowserReader{})
	for _, response := range []string{"n\n", "\n", "\x04"} {
		code, stdout, stderr := runSetupTerminal(t, []string{"setup"}, "2\nsafari\n"+response)
		if code != 1 || stdout != "" || !strings.Contains(stderr, "email and password instead? [y/N]") ||
			!strings.Contains(stderr, "auth import-browser --browser safari") ||
			strings.Contains(stderr, "Pocket Casts email:") || strings.Contains(stderr, "step 3/4") {
			t.Errorf("response=%q exit=%d stdout=%q stderr=%q", response, code, stdout, stderr)
		}
	}
}

func TestSetupSwitchEmailFailure(t *testing.T) {
	setupEnvironmentForTest(t, false, false)
	t.Setenv(config.EnvAccessToken, "")
	useCommandBrowserReader(t, commandBrowserReader{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()
	configureAPIBaseURLForTest(t, server.URL)

	code, _, stderr := runSetupTerminal(t, []string{"setup"}, "2\ndia\ny\n\x04")
	if code != 2 || !strings.Contains(stderr, "sign-in canceled") || strings.Contains(stderr, "terminal login failed") {
		t.Errorf("canceled email prompt exit=%d stderr=%q", code, stderr)
	}
	code, _, stderr = runSetupTerminal(t, []string{"setup"}, "2\ndia\ny\nperson@example.invalid\ntest-password\n")
	if code != 1 || !strings.Contains(stderr, "email or password") ||
		!strings.Contains(stderr, "pocketcastsctl auth login") || !strings.Contains(stderr, "auth import-browser --browser dia") ||
		strings.Contains(stderr, "step 3/4") {
		t.Errorf("rejected login exit=%d stderr=%q", code, stderr)
	}
}

func TestSetupEmailOfferOnlyInGuidedSetup(t *testing.T) {
	setupEnvironmentForTest(t, false, false)
	t.Setenv(config.EnvAccessToken, "")
	useCommandBrowserReader(t, commandBrowserReader{})
	for command, wantCode := range map[string]int{
		"auth import-browser --browser safari": 1,
		"setup --no-input":                     0,
		"setup --json":                         0,
		"setup --plain":                        0,
	} {
		code, stdout, stderr := runSetupTerminal(t, strings.Fields(command), "2\nsafari\ny\n")
		if code != wantCode || strings.Contains(stdout+stderr, "email and password instead?") ||
			strings.Contains(stderr, "Pocket Casts email:") {
			t.Errorf("%s exit=%d stdout=%q stderr=%q", command, code, stdout, stderr)
		}
	}
}

func TestSetupImportBlockedForBothMethods(t *testing.T) {
	setupEnvironmentForTest(t, false, false)
	t.Setenv(config.EnvAccessToken, "")
	useCommandBrowserReader(t, commandBrowserReader{})
	configureAPIBaseURLForTest(t, "https://saved.example")
	t.Setenv(config.EnvAPIBaseURL, "https://temporary.example")
	code, _, stderr := runSetupTerminal(t, []string{"setup"}, "2\nsafari\ny\n")
	if code != 1 || !strings.Contains(stderr, "API base URL is overridden") ||
		strings.Contains(stderr, "email and password instead?") || strings.Contains(stderr, "auth login:") {
		t.Fatalf("exit=%d stderr=%q", code, stderr)
	}
}

func runSetupTerminal(t *testing.T, args []string, answers string) (int, string, string) {
	t.Helper()
	master, slave, err := pty.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer master.Close()
	defer slave.Close()
	// Close the terminal if a regression introduces an extra prompt.
	timeout := time.AfterFunc(5*time.Second, func() { master.Close() })
	defer timeout.Stop()
	if _, err := master.WriteString(answers); err != nil {
		t.Fatal(err)
	}
	return runForTestWithRunner(t, args, "", func(args []string) int {
		os.Stdin = slave
		return run(args)
	})
}
