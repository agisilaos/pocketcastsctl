package authn

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"pocketcastsctl/internal/config"
)

// Exercise KeyringStore's real item ordering with synthetic, in-memory items.
type interruptedPairStore struct{ *memoryStore }

func (s interruptedPairStore) Save(ctx context.Context, key string, pair Credentials) error {
	writer := keychainPairWriter{
		write: func(_ context.Context, service, key, value string) error {
			if service == keychainAccessService {
				return context.Canceled
			}
			current := s.credentials[key]
			current.RefreshToken = value
			s.credentials[key] = current
			return nil
		},
		remove: func(_ context.Context, service, key string) error {
			current := s.credentials[key]
			current.RefreshToken = ""
			s.credentials[key] = current
			return nil
		},
	}
	return writer.save(ctx, key, pair)
}

func TestInterruptedCredentialPairReportsOnlyActiveChanges(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/user/token" {
			io.WriteString(w, `{"accessToken":"replacement","refreshToken":"rotated","expiresIn":3600}`)
			return
		}
		io.WriteString(w, `{"episodes":[]}`)
	}))
	defer server.Close()
	t.Setenv(config.EnvAccessToken, "")
	t.Setenv(config.EnvAPIBaseURL, "")
	for _, tc := range []struct {
		name, refresh string
		want          PersistenceOutcome
	}{
		{"same key replacement", "replacement", "install_credentials_incomplete"},
		{"same key access only", "", "install_credentials_incomplete"},
		{"different key", "replacement", ""},
		{"rotation", "rotated", "refresh_credentials_incomplete"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(config.EnvConfigPath, filepath.Join(t.TempDir(), "config.json"))
			candidate := Session{AccessToken: "replacement", RefreshToken: tc.refresh, AccountID: "account", Scope: ScopeWebPlayer}
			cfg := config.Default()
			cfg.APIBaseURL = server.URL
			key := candidate.key(server.URL)
			if tc.want == "" {
				key = "previous"
			}
			cfg.Auth = config.AuthConfig{SessionKey: key, AccountID: "account", Scope: ScopeWebPlayer}
			writeSavedAuthConfig(t, config.Path(), cfg.APIBaseURL, cfg.Auth, nil)
			store := interruptedPairStore{newMemoryStore()}
			old := Credentials{AccessToken: "old", RefreshToken: "old-refresh"}
			store.credentials[key] = old
			var err error
			if tc.name == "rotation" {
				manager := NewManager(cfg, ManagerOptions{Store: store, HTTP: server.Client()})
				_, err = manager.ForceRefresh(t.Context())
				if token, cachedErr := manager.ResolvedAccessToken(t.Context()); token != "" || cachedErr == nil {
					t.Error("manager reused credentials after an incomplete rotation")
				}
			} else {
				_, err = Install(t.Context(), cfg, store, NewAPI(server.URL, server.Client()), candidate)
			}
			if !errors.Is(err, context.Canceled) || strings.Contains(err.Error(), "session installed") {
				t.Fatalf("unexpected interruption: %v", err)
			}
			partial, applied := errors.AsType[*PartialPersistenceError](err)
			if applied != (tc.want != "") || (applied && partial.Outcome != tc.want) {
				t.Errorf("expected outcome %q, got %v", tc.want, err)
			}
			want := old
			if tc.want != "" {
				want.RefreshToken = tc.refresh
			}
			if len(store.credentials) != 1 || store.credentials[key] != want {
				t.Error("unexpected credential state after interrupted write")
			}
			saved, err := config.Load()
			if err != nil || saved.Auth != cfg.Auth {
				t.Fatalf("saved metadata changed after interrupted write: %v", err)
			}
		})
	}
}

type cancelOnDeleteStore struct {
	Store
	cancel context.CancelFunc
}

func (s cancelOnDeleteStore) Delete(ctx context.Context, key string) error {
	s.cancel()
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, ok := ctx.Deadline(); !ok {
		return errors.New("unbounded cleanup")
	}
	return s.Store.Delete(ctx, key)
}

func TestDurableSessionCleanupSurvivesCancellation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, `{"episodes":[]}`)
	}))
	defer server.Close()
	t.Setenv(config.EnvAPIBaseURL, "")
	for _, operation := range []string{"logout", "install"} {
		t.Run(operation, func(t *testing.T) {
			t.Setenv(config.EnvConfigPath, filepath.Join(t.TempDir(), "config.json"))
			cfg := config.Default()
			cfg.APIBaseURL = server.URL
			cfg.Auth.SessionKey = "previous"
			writeSavedAuthConfig(t, config.Path(), cfg.APIBaseURL, cfg.Auth, nil)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			items := newMemoryStore()
			items.credentials["previous"] = Credentials{AccessToken: "old"}
			store := cancelOnDeleteStore{items, cancel}
			var err error
			if operation == "logout" {
				_, err = Logout(ctx, cfg, store)
			} else {
				_, err = Install(ctx, cfg, store, NewAPI(server.URL, server.Client()), Session{AccessToken: "candidate"})
			}
			if _, retained := items.credentials["previous"]; retained || err != nil || !errors.Is(ctx.Err(), context.Canceled) {
				t.Fatalf("previous credential cleanup failed during cancellation: %v", err)
			}
		})
	}
}
