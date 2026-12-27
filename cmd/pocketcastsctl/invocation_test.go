package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"pocketcastsctl/internal/authn"
	"pocketcastsctl/internal/browsercontrol"
	"pocketcastsctl/internal/config"
)

func TestInvocationAdaptersReachDashboard(t *testing.T) {
	cli := newInvocation("pc-test")
	cli.setupEnvironmentForTest(t, false, false)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusUnauthorized) }))
	defer server.Close()
	configureAPIBaseURLForTest(t, server.URL)
	cli.webControllerFactory = func(browsercontrol.Options) (*browsercontrol.Controller, error) {
		return nil, errors.New("fixture web failure")
	}
	code, out, stderr := cli.runForTest(t, []string{"now", "--json"}, "")
	if code != 0 || !strings.Contains(out, "fixture web failure") || !strings.Contains(out, "pocketcastsctl auth verify") || strings.Contains(out, "auth login") || stderr != "" {
		t.Fatalf("dashboard did not use this invocation's adapters and rejected environment credential: %d %q %q", code, out, stderr)
	}
	code, out, stderr = cli.runForTest(t, []string{"now"}, "")
	if code != 0 || !strings.Contains(out, "UNAUTHORIZED") || strings.Contains(out, "(0 items") {
		t.Fatalf("dashboard reported a size for an unreadable queue: %d %q %q", code, out, stderr)
	}
}

func TestIndependentFlagProbes(t *testing.T) {
	cli := newInvocation("pc-test")
	for _, command := range []string{"now", "auth login", "queue api ls", "continue"} {
		t.Run(command, func(t *testing.T) {
			t.Parallel()
			for range 20 {
				args := append(strings.Fields(command), "--help")
				topic, start := commandTopic(args)
				usage, ok := cli.probeDirectFlagHelp(args, topic, start)
				if !ok || !strings.Contains(usage, command) {
					t.Fatalf("%s help crossed invocation: %q", command, usage)
				}
			}
		})
	}
}

type unavailableCleanup struct{ authn.Store }

func (unavailableCleanup) Delete(_ context.Context, _ string) error {
	return errors.New("fixture cleanup")
}

func TestLogoutReportsAppliedChangeOnCleanupFailure(t *testing.T) {
	cli := newInvocation("pc-test")
	cli.setupEnvironmentForTest(t, false, false)
	t.Setenv(config.EnvAccessToken, "")
	cfg := config.Default()
	cfg.Auth.SessionKey = "fixture"
	cli.credentialStoreFactory = func() authn.Store { return unavailableCleanup{newCommandMemoryStore()} }
	for _, mode := range []string{"--json", "--plain"} {
		writeEffectiveConfigForTest(t, cfg)
		code, out, stderr := cli.runForTest(t, []string{"auth", "logout", mode}, "")
		saved, err := config.Load()
		if err != nil || saved.Auth.SessionKey != "" || code != 1 || !strings.Contains(out, "logout_cleanup_failed") || stderr != "" {
			t.Fatalf("%s: logout outcome missing: %d %q %q (%v)", mode, code, out, stderr, err)
		}
	}
}

func TestConflictingHeadersDoNotRecommendLoginOrKeychainRepair(t *testing.T) {
	cli := newInvocation("pc-test")
	cli.setupEnvironmentForTest(t, false, false)
	t.Setenv(config.EnvAccessToken, "")
	cfg := config.Default()
	cfg.APIHeaders = map[string]string{"Authorization": "Bearer one", " authorization ": "Bearer two"}
	writeEffectiveConfigForTest(t, cfg)
	for _, action := range []string{"doctor --quick --json", "setup check --json", "setup auth --json", "setup verify --json", "auth login --password-stdin --email test@example.invalid --json"} {
		_, out, stderr := cli.runForTest(t, strings.Fields(action), "")
		if !strings.Contains(out, "conflicting Authorization") || strings.Contains(out, "restore Keychain") || strings.Contains(out, "pocketcastsctl auth login") || strings.Contains(out, "auth import-browser") || strings.Contains(out, "Sign-in required") {
			t.Errorf("%s suggested replacing or recovering a saved credential for a config error, stdout=%q stderr=%q", action, out, stderr)
		}
	}
}
