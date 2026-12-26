package main

import (
	"context"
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
			{"doctor --quick --json", 0},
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
