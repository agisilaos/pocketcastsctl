package authn

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"pocketcastsctl/internal/config"
)

func TestUnidentifiedSessionsAreIndependentAcrossProfiles(t *testing.T) {
	t.Setenv(config.EnvAccessToken, "")
	t.Setenv(config.EnvAPIBaseURL, "")
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"episodes":[]}`))
	}))
	defer server.Close()
	api := NewAPI(server.URL, server.Client())
	store := newMemoryStore()
	install := func(token string) config.Config {
		t.Helper()
		t.Setenv(config.EnvConfigPath, filepath.Join(t.TempDir(), "config.json"))
		cfg := config.Default()
		cfg.APIBaseURL = server.URL
		writeSavedAuthConfig(t, config.Path(), server.URL, cfg.Auth, nil)
		updated, err := Install(t.Context(), cfg, store, api, Session{AccessToken: token})
		if err != nil {
			t.Fatal(err)
		}
		return updated
	}

	first := install("first")
	checkFirst := func(operation string) {
		t.Helper()
		token, err := NewManager(first, ManagerOptions{Store: store}).AccessToken(t.Context())
		if err != nil || token != "first" {
			t.Errorf("%s in the second profile changed the first profile’s credential (err=%v)", operation, err)
		}
	}
	for _, token := range []string{"second", "first"} {
		second := install(token)
		checkFirst("install")
		if _, err := Logout(t.Context(), second, store); err != nil {
			t.Fatal(err)
		}
		checkFirst("logout")
	}
}
