package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"testing/synctest"

	"pocketcastsctl/internal/authn"
	"pocketcastsctl/internal/config"
)

type blockedCredentialLookup struct{ authn.Store }

func (blockedCredentialLookup) Load(ctx context.Context, _ string) (authn.Credentials, error) {
	<-ctx.Done()
	return authn.Credentials{}, ctx.Err()
}

func TestInterruptedCredentialLookupOnlySuggestsRetry(t *testing.T) {
	cli := newInvocation("pocketcastsctl")
	store := cli.setupEnvironmentForTest(t, false, false)
	t.Setenv(config.EnvAccessToken, "")
	cfg := config.Default()
	cfg.Auth.SessionKey = "fixture"
	writeEffectiveConfigForTest(t, cfg)
	cli.credentialStoreFactory = func() authn.Store { return blockedCredentialLookup{store} }
	synctest.Test(t, func(t *testing.T) {
		for _, tc := range []struct {
			command string
			exit    int
		}{
			{"doctor --quick --json", 1},
			{"setup check --json", 1},
			{"setup --json", 1},
		} {
			code, out, stderr := cli.runForTest(t, strings.Fields(tc.command), "")
			if code != tc.exit || !strings.Contains(out, "auth status") || strings.Contains(out, "auth logout") || strings.Contains(out, "auth login") {
				t.Errorf("%s: exit=%d, stdout=%q stderr=%q", tc.command, code, out, stderr)
			}
			if strings.HasPrefix(tc.command, "doctor") && !strings.Contains(out, "doctor.auth.lookup_interrupted") {
				t.Error("doctor did not distinguish an interrupted credential lookup")
			}
		}
	})
}

func TestAuthVerifySuggestsCredentialRepair(t *testing.T) {
	cli := newInvocation("pocketcastsctl")
	cli.setupEnvironmentForTest(t, false, false)
	t.Setenv(config.EnvAccessToken, "")
	for _, tc := range []struct {
		name string
		cfg  config.Config
		hint string
	}{
		{"unavailable", config.Config{Auth: config.AuthConfig{SessionKey: "missing"}}, keychainRecoveryHint},
		{"conflict", config.Config{APIHeaders: map[string]string{"Authorization": "first-secret", " authorization ": "second-secret"}}, headerConflictHint},
	} {
		writeEffectiveConfigForTest(t, tc.cfg)
		code, out, stderr := cli.runForTest(t, []string{"auth", "verify"}, "")
		if code != 1 || stderr != "" || !strings.Contains(out, "next: "+tc.hint) || strings.Contains(out, "-secret") {
			t.Errorf("%s: wrong credential recovery advice, exit=%d, stdout=%q stderr=%q", tc.name, code, out, stderr)
		}
	}
}

// A later config writer can prevent metadata persistence after token rotation.
type metadataFailureStore struct{ authn.Store }

func (s metadataFailureStore) Save(ctx context.Context, key string, pair authn.Credentials) error {
	if err := s.Store.Save(ctx, key, pair); err != nil {
		return err
	}
	return os.WriteFile(config.Path(), []byte("{broken"), 0600)
}

func TestAuthVerifyReportsPartialRefresh(t *testing.T) {
	cli := newInvocation("pocketcastsctl")
	store := cli.setupEnvironmentForTest(t, false, false)
	t.Setenv(config.EnvAccessToken, "")
	cli.credentialStoreFactory = func() authn.Store { return metadataFailureStore{store} }
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/user/token" {
			t.Errorf("unexpected request %q after failed persistence", r.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_, _ = w.Write([]byte(`{"accessToken":"new-secret","refreshToken":"new-refresh-secret","expiresIn":3600}`))
	}))
	defer server.Close()
	cfg := config.Default()
	cfg.APIBaseURL = server.URL
	cfg.Auth = config.AuthConfig{SessionKey: "active", ExpiresAt: 1}
	reset := func() {
		writeEffectiveConfigForTest(t, cfg)
		store.credentials["active"] = authn.Credentials{AccessToken: "old-secret", RefreshToken: "old-refresh-secret"}
	}
	for _, mode := range []string{"--json", "--plain"} {
		for _, command := range []string{"verify", "refresh"} {
			reset()
			diag := checkWriteFailure(t, cli, []string{"auth", command, mode}, 1)
			if !strings.Contains(diag, "refresh_metadata_failed") || strings.Contains(diag, "-secret") {
				t.Errorf("auth %s lost partial refresh or exposed a credential: %q", command, diag)
			}
			if !strings.Contains(diag, "Check auth status") {
				t.Errorf("auth %s missing recovery hint: %q", command, diag)
			}
		}
		reset()
		diag := checkWriteFailure(t, cli, []string{"setup", "verify", mode}, 1)
		if !strings.Contains(diag, "Check auth status") || strings.Contains(diag, "-secret") {
			t.Errorf("missing or unsafe setup verification hint: %q", diag)
		}

		reset()
		code, out, stderr := cli.runForTest(t, []string{"auth", "verify", mode}, "")
		if code != 1 || stderr != "" || strings.Contains(out, "-secret") || store.credentials["active"].AccessToken != "new-secret" {
			t.Fatalf("%s: unexpected output, exit code or credential state", mode)
		}
		if mode == "--json" {
			var result map[string]any
			if err := json.Unmarshal([]byte(out), &result); err != nil || result["verified"] != false || result["status"] != "unverified" || result["persistence_outcome"] != "refresh_metadata_failed" {
				t.Errorf("missing partial refresh in JSON: %s", out)
			}
		} else if !strings.Contains(out, "persistence_outcome\trefresh_metadata_failed\n") || !strings.Contains(out, "verified\tfalse\n") {
			t.Errorf("missing partial refresh in plain output: %s", out)
		}
	}
	for _, mode := range []string{"--json", "--plain", ""} {
		reset()
		code, out, stderr := cli.runForTest(t, strings.Fields("setup verify "+mode), "")
		report := out + stderr
		if code != 1 || store.credentials["active"].AccessToken != "new-secret" || strings.Contains(report, "-secret") {
			t.Fatalf("setup verify %s: unexpected exit, credential state or secret leak", mode)
		}
		if !strings.Contains(report, authOutputRecoveryHint) || strings.Contains(report, "checking network") {
			t.Errorf("setup verify %s: misleading recovery advice: %q", mode, report)
		}
	}
}

func TestQuickDoctorCredentialReadiness(t *testing.T) {
	for _, tc := range []struct {
		name     string
		cfg      config.Config
		wantCode string
		exit     int
	}{
		{"signed out", config.Default(), "doctor.auth.session_missing", 0},
		{"unavailable", config.Config{Auth: config.AuthConfig{SessionKey: "missing"}}, "doctor.auth.session_unavailable", 1},
		{"conflict", config.Config{APIHeaders: map[string]string{"Authorization": "one", " authorization ": "two"}}, "doctor.auth.conflicting_headers", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cli := newInvocation("pc")
			cli.setupEnvironmentForTest(t, false, false)
			t.Setenv(config.EnvAccessToken, "")
			writeEffectiveConfigForTest(t, tc.cfg)
			code, out, diag := cli.runForTest(t, []string{"doctor", "--quick", "--json"}, "")
			var report struct {
				Checks []doctorCheck
				Status string
			}
			if err := json.Unmarshal([]byte(out), &report); err != nil {
				t.Fatal(err)
			}
			for _, c := range report.Checks {
				if c.Code == tc.wantCode && code == tc.exit && (c.Status == "fail") == (tc.exit == 1) && (report.Status == "fail") == (tc.exit == 1) {
					return
				}
			}
			t.Fatalf("exit %d, output %s %s", code, out, diag)
		})
	}
}
