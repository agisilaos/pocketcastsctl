//go:build darwin || linux

package main

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/creack/pty"

	"pocketcastsctl/internal/authn"
	"pocketcastsctl/internal/config"
)

type delayedAuthPrompt struct {
	io.Writer
	prompt string
}

func (w delayedAuthPrompt) Write(p []byte) (int, error) {
	if strings.Contains(string(p), w.prompt) {
		time.Sleep(31 * time.Second)
	}
	return w.Writer.Write(p)
}

func TestAuthInstallAfterSlowPrompt(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Connection", "close")
		switch r.URL.Path {
		case "/user/login_pocket_casts":
			fmt.Fprint(w, `{"accessToken":"login","refreshToken":"refresh"}`)
		case "/up_next/list":
			fmt.Fprint(w, `{"episodes":[]}`)
		default:
			t.Errorf("unexpected path %q", r.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer server.Close()
	for _, tt := range []struct {
		args                     []string
		prompt, input, wantToken string
	}{
		{[]string{"auth", "login", "--email", "candidate@example.com"}, "Replace the active", "fixture\ny\n", "login"},
		{[]string{"auth", "import-browser", "--browser", "chrome"}, "Choose a profile:", "2\n", "second"},
	} {
		t.Run(tt.args[1], func(t *testing.T) {
			cli := newInvocation("pocketcastsctl")
			store := cli.setupSignedOutForTest(t)
			cfg := config.Default()
			cfg.APIBaseURL = server.URL
			if tt.args[1] == "login" {
				cfg.Auth = config.AuthConfig{SessionKey: "active", Email: "current@example.com"}
				store.credentials["active"] = authn.Credentials{AccessToken: "current"}
			} else {
				cli.useCommandBrowserReader(t, commandBrowserReader{
					profiles: []string{"Default", "Profile 1"},
					values: map[string][]string{
						"Default":   {`{"accessToken":"first","expiresIn":3600}`},
						"Profile 1": {`{"accessToken":"second","expiresIn":3600}`},
					},
				})
			}
			writeEffectiveConfigForTest(t, cfg)
			master, slave, err := pty.Open()
			if err != nil {
				t.Fatal(err)
			}
			defer master.Close()
			defer slave.Close()
			timeout := time.AfterFunc(5*time.Second, func() { master.Close() })
			defer timeout.Stop()
			if _, err := master.WriteString(tt.input); err != nil {
				t.Fatal(err)
			}
			code, out, stderr := cli.runForTestWithRunner(t, tt.args, "", func(cli invocation, args []string) int {
				cli.stdin = slave
				cli.stderr = delayedAuthPrompt{cli.stderr, tt.prompt}
				var code int
				synctest.Test(t, func(t *testing.T) { code = cli.run(args) })
				return code
			})
			if code != 0 || !strings.Contains(stderr, tt.prompt) {
				t.Fatalf("exit=%d stdout=%q stderr=%q", code, out, stderr)
			}
			saved, err := config.Load()
			if err != nil || store.saves != 1 || store.credentials[saved.Auth.SessionKey].AccessToken != tt.wantToken {
				t.Fatalf("selected session not installed, saves=%d err=%v", store.saves, err)
			}
		})
	}
}
