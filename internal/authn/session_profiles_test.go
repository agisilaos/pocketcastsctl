package authn

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"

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

func TestFailedInstallPreservesSharedCredentialsAcrossProfiles(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"episodes":[]}`))
	}))
	defer server.Close()
	api := NewAPI(server.URL, server.Client())
	store := newMemoryStore()
	profile := func() config.Config {
		t.Helper()
		t.Setenv(config.EnvConfigPath, filepath.Join(t.TempDir(), "config.json"))
		cfg := config.Default()
		cfg.APIBaseURL = server.URL
		writeSavedAuthConfig(t, config.Path(), server.URL, cfg.Auth, nil)
		return cfg
	}

	first := profile()
	path := config.Path()
	candidate := Session{Email: "shared@example.test", Scope: ScopeWebPlayer, AccessToken: "first", RefreshToken: "refresh"}
	installed, err := Install(t.Context(), first, store, api, candidate)
	if err != nil {
		t.Fatal(err)
	}
	key := installed.Auth.SessionKey
	want := candidate.credentials()
	store.saveErr = errors.New("save refused before write")
	candidate.AccessToken = "second"
	if _, err := Install(t.Context(), profile(), store, api, candidate); !errors.Is(err, store.saveErr) {
		t.Fatalf("second install: %v", err)
	}

	t.Setenv(config.EnvConfigPath, path)
	reloaded, err := config.Load()
	if err != nil || reloaded.Auth.SessionKey != key {
		t.Fatalf("first profile metadata changed: %v", err)
	}
	snapshot, err := NewManager(reloaded, ManagerOptions{Store: store}).Snapshot(t.Context())
	t.Logf("saves=%d deletes=%d first source=%s err=%v", store.saves, len(store.deletes), snapshot.Source, err)
	if err != nil || snapshot.Source != SourceKeychain || store.credentials[key] != want || len(store.deletes) != 0 {
		t.Fatal("failed second install lost the first profile’s credential pair")
	}
}

type refusedProfileSave struct {
	Store
	beforeSave func()
}

func (s refusedProfileSave) Save(context.Context, string, Credentials) error {
	s.beforeSave()
	return errors.New("save refused")
}

func TestConcurrentProfileInstallSurvivesRollback(t *testing.T) {
	// Two independent profile writers can reach the same initially absent key.
	t.Setenv(config.EnvConfigPath, filepath.Join(t.TempDir(), "config.json"))
	cfg := config.Default()
	writeSavedAuthConfig(t, config.Path(), cfg.APIBaseURL, cfg.Auth, nil)
	first := Session{AccountID: "shared", AccessToken: "first"}
	second := Session{AccountID: "shared", AccessToken: "second"}
	store := &concurrentCredentialStore{values: make(map[string]Credentials)}
	synctest.Test(t, func(t *testing.T) {
		done := make(chan error, 1)
		refused := refusedProfileSave{store, func() {
			go func() {
				_, err := config.WithSessionWrite(t.Context(), cfg, func(current config.Config, writer config.SessionWriter) (config.Config, error) {
					return installValidated(t.Context(), current, writer, store, cfg.APIBaseURL, "", first)
				})
				done <- err
			}()
			synctest.Wait()
		}}
		firstPath := config.Path()
		t.Setenv(config.EnvConfigPath, filepath.Join(t.TempDir(), "second.json"))
		_, err := config.WithSessionWrite(t.Context(), cfg, func(current config.Config, writer config.SessionWriter) (config.Config, error) {
			// The second writer has pinned its path. Start the first in its own directory.
			t.Setenv(config.EnvConfigPath, firstPath)
			return installValidated(t.Context(), current, writer, refused, cfg.APIBaseURL, "", second)
		})
		if err == nil {
			t.Fatal("second save succeeded")
		}
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	})
	saved, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if got, err := store.Load(t.Context(), saved.Auth.SessionKey); err != nil || got != first.credentials() {
		t.Fatalf("rollback removed the concurrently published pair: %v", err)
	}
}

func TestInstallWithProfileInLockDirectory(t *testing.T) {
	root, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "pocketcastsctl-install")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(dir, alias); err != nil {
		t.Fatal(err)
	}
	for name, parent := range map[string]string{"same": dir, "symlink": alias, "distinct": t.TempDir()} {
		t.Run(name, func(t *testing.T) {
			t.Setenv(config.EnvConfigPath, filepath.Join(parent, name+".json"))
			cfg := config.Default()
			store := newMemoryStore()
			synctest.Test(t, func(t *testing.T) {
				_, err := config.WithSessionWrite(t.Context(), cfg, func(current config.Config, writer config.SessionWriter) (config.Config, error) {
					return installValidated(t.Context(), current, writer, store, cfg.APIBaseURL, "", Session{AccountID: "shared", AccessToken: "fixture"})
				})
				if err != nil {
					t.Fatal(err)
				}
			})
			saved, err := config.Load()
			if err != nil || store.saves != 1 || store.credentials[saved.Auth.SessionKey].AccessToken != "fixture" {
				t.Fatal("profile did not publish its saved pair")
			}
		})
	}
}
