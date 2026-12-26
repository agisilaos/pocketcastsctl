package main

import (
	"path/filepath"
	"strings"
	"testing"

	"pocketcastsctl/internal/config"
)

func TestAuthHumanDistinguishesUnavailableAndMissing(t *testing.T) {
	cli := newInvocation("pocketcastsctl")
	store := cli.useCommandMemoryStore(t)
	t.Setenv(config.EnvConfigPath, filepath.Join(t.TempDir(), "config.json"))
	t.Setenv(config.EnvAccessToken, "")

	writeSavedConfigForTest(t, map[string]any{"auth": config.AuthConfig{SessionKey: "unavailable"}})
	code, out, stderr := cli.runForTest(t, []string{"auth", "status"}, "")
	if code != 0 || stderr != "" || store.loads != 1 ||
		!strings.Contains(out, "authorization: unavailable") || !strings.Contains(out, "Keychain access") ||
		strings.Contains(out, "auth login") || strings.Contains(out, "import-browser") {
		t.Errorf("unavailable session: exit=%d stdout=%q stderr=%q", code, out, stderr)
	}

	writeSavedConfigForTest(t, map[string]any{})
	code, out, stderr = cli.runForTest(t, []string{"auth", "verify"}, "")
	if code != 1 || stderr != "" || !strings.Contains(out, "authorization: missing") ||
		!strings.Contains(out, "auth login") || strings.Contains(out, "401") {
		t.Errorf("missing session: exit=%d stdout=%q stderr=%q", code, out, stderr)
	}
}
