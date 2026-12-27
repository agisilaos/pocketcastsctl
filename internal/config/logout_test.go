package config_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"pocketcastsctl/internal/authn"
	"pocketcastsctl/internal/config"
	"pocketcastsctl/internal/testenv"
)

func TestMain(m *testing.M) { testenv.RunWithPrivateCache(m) }

func TestBrowserUpdateCannotRestoreLoggedOutSession(t *testing.T) {
	t.Setenv(config.EnvConfigPath, filepath.Join(t.TempDir(), "config.json"))
	const profile = `{"browser":"chrome","api_headers":{"Authorization":"Bearer fixture","X-Keep":"yes"}}`
	if err := os.WriteFile(config.Path(), []byte(profile), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}

	// Attempt a real logout after the preference writer has read the credential
	// but before it commits. If serialized, retry once the writer has finished.
	var logoutErr error
	browser := "safari"
	_, err = config.UpdateBrowserBeforeRename(config.BrowserUpdate{Browser: &browser}, func() {
		ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
		defer cancel()
		_, logoutErr = authn.Logout(ctx, cfg, nil)
	})
	if err != nil {
		t.Fatal(err)
	}
	if errors.Is(logoutErr, context.DeadlineExceeded) {
		_, logoutErr = authn.Logout(t.Context(), cfg, nil)
	}
	if logoutErr != nil {
		t.Fatal(logoutErr)
	}
	saved, err := config.LoadSaved()
	if err != nil {
		t.Fatal(err)
	}
	if saved.Browser == nil || *saved.Browser != browser || saved.APIHeaders == nil || (*saved.APIHeaders)["X-Keep"] != "yes" {
		t.Fatal("lost the browser preference or unrelated header")
	}
	if _, found := (*saved.APIHeaders)["Authorization"]; found {
		t.Fatal("browser update restored the legacy credential after successful logout")
	}
}
