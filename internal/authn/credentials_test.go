package authn

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"pocketcastsctl/internal/config"
)

// Exercise the same token-only persistence contract in memory and in Keychain.
// The native invocation is opt-in, uses a unique key, and always cleans it up.
func testCredentialsRoundTrip(t *testing.T, ctx context.Context, store Store, key string) {
	t.Helper()
	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := store.Delete(cleanupCtx, key); err != nil {
			t.Errorf("cleanup: %v", err)
		}
	})
	for _, input := range []Credentials{
		{AccessToken: " Bearer synthetic-access ", RefreshToken: " synthetic-refresh "},
		{AccessToken: "synthetic-access-only"},
	} {
		if err := store.Save(ctx, key, input); err != nil {
			t.Fatal(err)
		}
		got, err := store.Load(ctx, key)
		if err != nil || got != input.normalized() {
			t.Fatalf("credentials round trip changed values: error=%v", err)
		}
	}
	if err := store.Save(ctx, key, Credentials{RefreshToken: "orphan-refresh"}); err == nil {
		t.Fatal("saved credentials without access")
	}
	got, err := store.Load(ctx, key)
	if err != nil || got.AccessToken != "synthetic-access-only" || got.RefreshToken != "" {
		t.Fatal("invalid save mutated credentials")
	}
	if err := store.Delete(ctx, key); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Load(ctx, key); !errors.Is(err, ErrSessionNotFound) {
		t.Fatalf("missing credentials: %v", err)
	}
}

func TestMemoryStoreCredentialsContract(t *testing.T) {
	testCredentialsRoundTrip(t, context.Background(), newMemoryStore(), strings.Repeat("a", 64))
}

func TestManagerReconstructsSavedSession(t *testing.T) {
	t.Setenv(config.EnvAccessToken, "")
	cfg := config.Default()
	cfg.Auth = config.AuthConfig{SessionKey: "active", AccountID: "saved-account", Email: "Saved@Example.com", Method: "password", Scope: ScopeWebPlayer, ExpiresAt: 4102444800}
	for _, jwt := range []bool{false, true} {
		t.Run(map[bool]string{false: "opaque", true: "jwt"}[jwt], func(t *testing.T) {
			token := "opaque-access"
			wantID, wantEmail, wantExpiry := "saved-account", "saved@example.com", int64(4102444800)
			if jwt {
				token = "x." + base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"token-account","email":"token@example.com","exp":4202444800}`)) + ".y"
				wantID, wantEmail, wantExpiry = "token-account", "token@example.com", 4202444800
			}
			store := newMemoryStore()
			if err := store.Save(context.Background(), "active", Credentials{AccessToken: token, RefreshToken: "refresh"}); err != nil {
				t.Fatal(err)
			}
			session, err := NewManager(cfg, ManagerOptions{Store: store}).Snapshot(context.Background())
			if err != nil || session.Source != SourceKeychain || session.AccountID != wantID || session.Email != wantEmail || session.ExpiresAt != wantExpiry || session.Method != "password" || session.Scope != ScopeWebPlayer {
				t.Fatalf("reconstructed metadata mismatch: source=%s error=%v", session.Source, err)
			}
		})
	}
}

func TestManagerRefreshPersistenceRecovery(t *testing.T) {
	t.Setenv(config.EnvAccessToken, "")
	t.Setenv(config.EnvAPIBaseURL, "")
	for _, metadataFailure := range []bool{false, true} {
		t.Run(map[bool]string{false: "credential save fails", true: "metadata save fails"}[metadataFailure], func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_ = json.NewEncoder(w).Encode(map[string]any{"accessToken": "new-access", "refreshToken": "new-refresh", "expiresIn": 3600})
			}))
			defer server.Close()
			path := filepath.Join(t.TempDir(), "config.json")
			t.Setenv(config.EnvConfigPath, path)
			cfg := config.Default()
			cfg.APIBaseURL = server.URL
			cfg.Auth = config.AuthConfig{SessionKey: "active", Email: "saved@example.com", Method: "password", Scope: ScopeWebPlayer}
			writeSavedAuthConfig(t, path, server.URL, cfg.Auth, map[string]string{})
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			store := newMemoryStore()
			old := Credentials{AccessToken: "old-access", RefreshToken: "old-refresh"}
			store.credentials["active"] = old
			if metadataFailure {
				// Force UpdateAuth to fail after issuer validation and credential saving.
				dir := filepath.Dir(path)
				if err := os.Chmod(dir, 0o500); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
			} else {
				store.saveErr = errors.New("credential write failed")
			}
			manager := NewManager(cfg, ManagerOptions{Store: store, HTTP: server.Client(), Now: func() time.Time { return time.Unix(100, 0) }})
			_, refreshErr := manager.ForceRefresh(context.Background())
			if refreshErr == nil {
				t.Fatal("refresh succeeded despite persistence failure")
			}
			var partial *PartialPersistenceError
			if errors.As(refreshErr, &partial) != metadataFailure || (metadataFailure && partial.Outcome != RefreshMetadataFailed) {
				t.Fatalf("unexpected refresh persistence outcome: %v", refreshErr)
			}
			snapshot, err := manager.Snapshot(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			want := old
			if metadataFailure {
				want = Credentials{AccessToken: "new-access", RefreshToken: "new-refresh"}
			}
			if snapshot.Source != SourceKeychain || manager.resolution.session.credentials() != want || store.credentials["active"] != want {
				t.Fatal("refresh persistence failure lost recoverable credentials")
			}
			after, err := os.ReadFile(path)
			if err != nil || string(after) != string(before) {
				t.Fatal("failed metadata update changed saved config")
			}
			// A fresh manager must use the original metadata even after credential rotation.
			reloadedManager := NewManager(cfg, ManagerOptions{Store: store})
			reloaded, err := reloadedManager.Snapshot(context.Background())
			if err != nil || reloadedManager.resolution.session.credentials() != want || reloaded.Email != cfg.Auth.Email || reloaded.Method != cfg.Auth.Method || reloaded.Scope != cfg.Auth.Scope {
				t.Fatal("fresh manager could not reconstruct recoverable session")
			}
		})
	}
}

func TestInstallStoreFailureRollsBackOnlyNewKey(t *testing.T) {
	t.Setenv(config.EnvAccessToken, "")
	t.Setenv(config.EnvAPIBaseURL, "")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{"episodes":[]}`)) }))
	defer server.Close()
	candidate := Session{AccessToken: "candidate", RefreshToken: "refresh", AccountID: "account", Scope: ScopeWebPlayer}
	for _, sameKey := range []bool{false, true} {
		t.Run(map[bool]string{false: "new account", true: "same account"}[sameKey], func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.json")
			t.Setenv(config.EnvConfigPath, path)
			key := candidate.key(server.URL)
			oldKey := "old"
			if sameKey {
				oldKey = key
			}
			cfg := config.Default()
			cfg.APIBaseURL = server.URL
			cfg.Auth.SessionKey = oldKey
			writeSavedAuthConfig(t, path, server.URL, cfg.Auth, map[string]string{})
			store := newMemoryStore()
			store.credentials[oldKey] = Credentials{AccessToken: "old-access"}
			store.saveErr = errors.New("write failed")
			updated, err := Install(context.Background(), cfg, store, NewAPI(server.URL, server.Client()), candidate)
			if err == nil || updated.Auth.SessionKey != oldKey || store.credentials[oldKey].AccessToken != "old-access" {
				t.Fatal("store failure lost active session")
			}
			if sameKey && len(store.deletes) != 0 {
				t.Fatal("deleted same-account credentials after save failure")
			}
			if !sameKey && (len(store.deletes) != 1 || store.deletes[0] != key) {
				t.Fatal("new credential key was not cleaned up")
			}
		})
	}
}

func TestLogoutCleanupFailureLeavesConfigDisabled(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	t.Setenv(config.EnvConfigPath, path)
	cfg := config.Default()
	cfg.Auth.SessionKey = "active"
	writeSavedAuthConfig(t, path, cfg.APIBaseURL, cfg.Auth, map[string]string{"Authorization": "Bearer legacy"})
	store := newMemoryStore()
	store.credentials["active"] = Credentials{AccessToken: "access"}
	store.deleteErr = errors.New("Keychain locked")
	updated, err := Logout(context.Background(), cfg, store)
	var partial *PartialPersistenceError
	if !errors.As(err, &partial) || partial.Outcome != LogoutCleanupFailed || !errors.Is(err, store.deleteErr) {
		t.Fatalf("unexpected logout persistence outcome: %v", err)
	}
	if updated.Auth.SessionKey != "" || len(updated.APIHeaders) != 0 || store.credentials["active"].AccessToken != "access" {
		t.Fatal("logout cleanup failure did not leave config disabled")
	}
	loaded, err := config.Load()
	if err != nil || loaded.Auth.SessionKey != "" || len(loaded.APIHeaders) != 0 {
		t.Fatal("logout disabled only in memory")
	}
}

func TestInstallCleanupFailureLeavesNewSessionActive(t *testing.T) {
	t.Setenv(config.EnvAccessToken, "")
	t.Setenv(config.EnvAPIBaseURL, "")
	t.Setenv(config.EnvConfigPath, filepath.Join(t.TempDir(), "config.json"))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"episodes":[]}`))
	}))
	defer server.Close()
	cfg := config.Default()
	cfg.APIBaseURL = server.URL
	cfg.Auth.SessionKey = "previous"
	writeSavedAuthConfig(t, config.Path(), server.URL, cfg.Auth, nil)
	store := newMemoryStore()
	store.credentials["previous"] = Credentials{AccessToken: "original"}
	store.deleteErr = errors.New("Keychain locked")
	candidate := Session{AccessToken: "candidate", AccountID: "replacement"}
	updated, err := Install(t.Context(), cfg, store, NewAPI(server.URL, server.Client()), candidate)
	var partial *PartialPersistenceError
	if !errors.As(err, &partial) || partial.Outcome != InstallCleanupFailed || !errors.Is(err, store.deleteErr) {
		t.Fatalf("unexpected replacement outcome: %v", err)
	}
	saved, err := config.Load()
	if err != nil || saved.Auth != updated.Auth || saved.Auth.AccountID != "replacement" {
		t.Fatalf("expected the new saved account, err=%v", err)
	}
	token, err := NewManager(saved, ManagerOptions{Store: store}).AccessToken(t.Context())
	if err != nil || token != "candidate" || store.credentials["previous"].AccessToken != "original" {
		t.Fatal("expected the new active credential and inactive original")
	}
}

// A failed rename and a failed directory sync both return errors. Only the
// former permits rolling back the candidate, and neither permits deleting
// the previous credentials.
type failedPublication struct {
	config.SessionWriter
	state config.Publication
}

func (w failedPublication) UpdateAuth(_ string, auth config.AuthConfig) (config.Config, config.Publication, error) {
	if w.state == config.NotPublished {
		return config.Config{}, w.state, errors.New("rename failed")
	}
	return config.Config{Auth: auth}, w.state, config.ErrDurabilityUncertain
}

func (w failedPublication) ClearAuth() (config.Config, config.Publication, error) {
	return w.UpdateAuth("", config.AuthConfig{})
}

func TestLogoutDisablesConfigBeforeDeletingKeychainSession(t *testing.T) {
	t.Setenv(config.EnvConfigPath, filepath.Join(t.TempDir(), "config.json"))
	cfg := config.Default()
	cfg.Auth.SessionKey = "old"
	writeSavedAuthConfig(t, config.Path(), cfg.APIBaseURL, cfg.Auth, nil)
	store := newMemoryStore()
	store.credentials["old"] = Credentials{AccessToken: "old-access"}

	got, err := config.WithSessionWrite(t.Context(), config.Config{}, func(current config.Config, writer config.SessionWriter) (config.Config, error) {
		return logoutLocked(t.Context(), current, failedPublication{SessionWriter: writer, state: config.NotPublished}, store)
	})
	if err == nil || !strings.Contains(err.Error(), "save logged-out config") {
		t.Fatalf("want logout publication failure, got %v", err)
	}
	if got.Auth.SessionKey != "old" || len(store.deletes) != 0 || store.credentials["old"].AccessToken != "old-access" {
		t.Fatal("failed publication lost the active session")
	}
}

func installWithFailedPublication(t *testing.T, cfg config.Config, store Store, candidate Session, state config.Publication) (config.Config, error) {
	t.Helper()
	t.Setenv(config.EnvConfigPath, filepath.Join(t.TempDir(), "config.json"))
	return config.WithSessionWrite(t.Context(), cfg, func(_ config.Config, writer config.SessionWriter) (config.Config, error) {
		publication := failedPublication{SessionWriter: writer, state: state}
		return installValidated(t.Context(), cfg, publication, store, cfg.APIBaseURL, cfg.Auth.SessionKey, candidate)
	})
}

func TestInstallCleanupRespectsPublicationBoundary(t *testing.T) {
	cfg := config.Default()
	cfg.Auth.SessionKey = "previous"
	candidate := Session{AccessToken: "fixture", AccountID: "different"}
	key := candidate.key(cfg.APIBaseURL)
	for _, tc := range []struct {
		name   string
		state  config.Publication
		active string
	}{
		{"before rename", config.NotPublished, cfg.Auth.SessionKey},
		{"after rename", config.PublishedUnconfirmed, key},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := newMemoryStore()
			store.credentials[cfg.Auth.SessionKey] = Credentials{AccessToken: "previous"}
			got, err := installWithFailedPublication(t, cfg, store, candidate, tc.state)
			if err == nil || got.Auth.SessionKey != tc.active {
				t.Fatalf("unexpected active session or error after metadata failure: %v", err)
			}
			_, retained := store.credentials[key]
			if retained != (tc.active == key) || store.credentials[cfg.Auth.SessionKey].AccessToken != "previous" {
				t.Fatal("candidate rollback or previous credential retention violated the publication boundary")
			}
			partial, applied := errors.AsType[*PartialPersistenceError](err)
			if applied != retained || (applied && partial.Outcome != InstallDurabilityUncertain) {
				t.Fatalf("unexpected partial persistence: %v", err)
			}
		})
	}
}

func TestInstallProtectsExistingCandidateOnFailure(t *testing.T) {
	cfg := config.Default()
	cfg.Auth.SessionKey = "previous"
	candidate := Session{AccessToken: "replacement", RefreshToken: "rotated", AccountID: "shared"}
	key := candidate.key(cfg.APIBaseURL)
	old := Credentials{AccessToken: "original", RefreshToken: "original-refresh"}
	previous := Credentials{AccessToken: "previous"}
	for _, failure := range []string{"unreadable", "interrupted", "before rename"} {
		t.Run(failure, func(t *testing.T) {
			items := newMemoryStore()
			items.credentials[key] = old
			items.credentials[cfg.Auth.SessionKey] = previous
			var store Store = items
			want := old
			switch failure {
			case "unreadable":
				items.loadErr = errors.New("access denied")
			case "interrupted":
				store = interruptedPairStore{items}
				want.RefreshToken = candidate.RefreshToken
			case "before rename":
				want = candidate.credentials()
			}
			got, err := installWithFailedPublication(t, cfg, store, candidate, config.NotPublished)
			if err == nil || got.Auth != cfg.Auth || items.credentials[cfg.Auth.SessionKey] != previous {
				t.Fatalf("failed install changed the active profile: %v", err)
			}
			if items.loadErr != nil && (!errors.Is(err, items.loadErr) || items.saves != 0) {
				t.Fatalf("install did not stop on unreadable credentials: %v", err)
			}
			if failure == "interrupted" {
				partial, ok := errors.AsType[*PartialPersistenceError](err)
				if !errors.Is(err, context.Canceled) || !ok || partial.Outcome != InstallCredentialsIncomplete {
					t.Fatalf("lost interruption: %v", err)
				}
			}
			if failure == "before rename" {
				partial, ok := errors.AsType[*PartialPersistenceError](err)
				if !ok || partial.Outcome != InstallMetadataFailed || strings.Contains(err.Error(), "session installed") {
					t.Fatalf("missing or misleading shared metadata outcome: %v", err)
				}
			}
			if items.credentials[key] != want || len(items.deletes) != 0 {
				t.Fatal("rollback damaged the shared candidate")
			}
		})
	}
}
