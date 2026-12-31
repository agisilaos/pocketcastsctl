package authn

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"pocketcastsctl/internal/authutil"
	"pocketcastsctl/internal/config"
)

func TestSnapshotResolvesOnlyNonSecretMetadata(t *testing.T) {
	token := "x." + base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"token-account","email":"Token@Example.com","exp":100}`)) + ".y"
	for _, test := range []struct {
		name        string
		environment string
		saved       bool
		legacy      bool
		want        Source
		method      string
	}{
		{"environment", token, true, true, SourceEnvironment, "environment"},
		{"saved", "", true, true, SourceKeychain, "password"},
		{"legacy", "", false, true, SourceLegacy, "legacy-config"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv(config.EnvAccessToken, test.environment)
			cfg := config.Default()
			if test.saved {
				cfg.Auth = config.AuthConfig{SessionKey: "active", AccountID: "stale-account", Email: "stale@example.com", Method: "password", Scope: ScopeWebPlayer, ExpiresAt: 200}
			}
			if test.legacy {
				cfg.APIHeaders["Authorization"] = "Bearer " + token
			}
			store := newMemoryStore()
			store.credentials["active"] = Credentials{AccessToken: token, RefreshToken: "refresh-secret"}
			manager := NewManager(cfg, ManagerOptions{Store: store, Now: func() time.Time { return time.Unix(1000, 0) }, HTTP: &http.Client{Transport: snapshotNoNetwork{t}}})
			snapshot, err := manager.Snapshot(context.Background())
			if err != nil || snapshot.Source != test.want || snapshot.AccountID != "token-account" || snapshot.Email != "token@example.com" || snapshot.ExpiresAt != 100 || snapshot.Method != test.method {
				t.Fatalf("snapshot=%+v error=%v", snapshot, err)
			}
			wantScope := ""
			if test.want == SourceKeychain {
				wantScope = ScopeWebPlayer
			}
			if snapshot.Scope != wantScope {
				t.Fatalf("scope=%q, want %q", snapshot.Scope, wantScope)
			}
			second, err := manager.Snapshot(context.Background())
			if err != nil || second != snapshot || store.saves != 0 {
				t.Fatalf("local snapshot changed state: %+v, %v", second, err)
			}
			raw, err := json.Marshal(snapshot)
			if err != nil {
				t.Fatal(err)
			}
			for _, output := range []string{string(raw), fmt.Sprintf("%+v", snapshot)} {
				for _, secret := range []string{token, "refresh-secret", "AccessToken", "RefreshToken"} {
					if strings.Contains(output, secret) {
						t.Fatalf("snapshot exposed secret material: %s", output)
					}
				}
			}
		})
	}
}

type snapshotNoNetwork struct{ t *testing.T }

func (transport snapshotNoNetwork) RoundTrip(*http.Request) (*http.Response, error) {
	transport.t.Error("Snapshot performed network I/O")
	return nil, errors.New("unexpected network operation")
}

// Return raw credentials to exercise Manager's invariant even when a Store
// violates its contract by successfully loading an empty access token.
type snapshotCredentialStore struct {
	Store
	credentials Credentials
	loadErr     error
	loads       int
}

func (store *snapshotCredentialStore) Load(context.Context, string) (Credentials, error) {
	store.loads++
	return store.credentials, store.loadErr
}

func TestSnapshotFailsClosedWithoutCredentials(t *testing.T) {
	t.Setenv(config.EnvAccessToken, "")
	for _, test := range []struct {
		name        string
		saved       bool
		credentials Credentials
		loadErr     error
		want        error
	}{
		{name: "not configured", want: ErrNotConfigured},
		{name: "inaccessible", saved: true, loadErr: errors.New("Keychain locked"), want: ErrCredentialUnavailable},
		{name: "empty successful load", saved: true, want: ErrCredentialUnavailable},
		{name: "refresh only", saved: true, credentials: Credentials{RefreshToken: "refresh-secret"}, want: ErrCredentialUnavailable},
		{name: "whitespace access", saved: true, credentials: Credentials{AccessToken: "  \t "}, want: ErrCredentialUnavailable},
	} {
		t.Run(test.name, func(t *testing.T) {
			cfg := config.Default()
			store := &snapshotCredentialStore{Store: newMemoryStore(), credentials: test.credentials, loadErr: test.loadErr}
			if test.saved {
				cfg.Auth = config.AuthConfig{SessionKey: "active", Email: "saved@example.com"}
				cfg.APIHeaders["Authorization"] = "Bearer dormant-legacy-secret"
			}
			manager := NewManager(cfg, ManagerOptions{Store: store})
			for attempt := 0; attempt < 2; attempt++ {
				snapshot, err := manager.Snapshot(context.Background())
				if !errors.Is(err, test.want) || snapshot != (ResolvedSession{Source: SourceNone}) {
					t.Fatalf("snapshot=%+v error=%v", snapshot, err)
				}
				token, err := manager.AccessToken(context.Background())
				if token != "" || !errors.Is(err, test.want) {
					t.Fatalf("token source returned credentials after snapshot failure: %v", err)
				}
			}
			wantLoads := 0
			if test.saved {
				wantLoads = 1
			}
			if store.loads != wantLoads {
				t.Fatalf("credential loads=%d, want %d", store.loads, wantLoads)
			}
		})
	}
}

func TestResolvedAccessTokenNeverStartsCredentialLookup(t *testing.T) {
	t.Setenv(config.EnvAccessToken, "")
	cfg := config.Default()
	cfg.Auth.SessionKey = "saved"
	store := &snapshotCredentialStore{Store: newMemoryStore(), credentials: Credentials{AccessToken: "fixture"}}
	manager := NewManager(cfg, ManagerOptions{Store: store})

	if token, err := manager.ResolvedAccessToken(t.Context()); !errors.Is(err, ErrNotConfigured) || token != "" || store.loads != 0 {
		t.Fatal("optional read initiated resolution or returned a token before lookup")
	}
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := manager.Snapshot(canceled); !errors.Is(err, context.Canceled) || store.loads != 0 {
		t.Fatal("canceled first observation loaded credentials")
	}
	if _, err := manager.Snapshot(t.Context()); err != nil {
		t.Fatal(err)
	}
	if token, err := manager.ResolvedAccessToken(canceled); !errors.Is(err, context.Canceled) || token != "" {
		t.Fatal("canceled caller received credentials")
	}
	if token, err := manager.ResolvedAccessToken(t.Context()); err != nil || token != "fixture" || store.loads != 1 {
		t.Fatal("optional read did not reuse the completed lookup")
	}
}

func TestConflictingLegacyCredentialsFailBeforeUse(t *testing.T) {
	t.Setenv(config.EnvAccessToken, "")
	cfg := config.Default()
	cfg.APIHeaders = map[string]string{
		"Authorization":   "Bearer first-secret",
		" authorization ": "bearer second-secret",
	}
	if authutil.ConfiguredSource(cfg) != authutil.SourceConflict {
		t.Fatal("configured source did not report ambiguous legacy credentials")
	}
	client, manager := NewPocketCastsClient(cfg, ManagerOptions{Store: newMemoryStore(), HTTP: &http.Client{Transport: snapshotNoNetwork{t}}})
	snapshot, err := manager.Snapshot(t.Context())
	var conflict *authutil.ConflictingAuthorizationError
	if !errors.As(err, &conflict) || snapshot != (ResolvedSession{Source: SourceNone}) || strings.Contains(err.Error(), "-secret") {
		t.Error("conflicting headers selected a session or exposed a credential during preflight")
	}
	if token, err := manager.ResolvedAccessToken(t.Context()); !errors.As(err, &conflict) || token != "" {
		t.Error("optional request obtained one of two conflicting credentials")
	}
	if _, err := client.UpNextList(t.Context(), "0"); !errors.As(err, &conflict) {
		t.Error("expected a typed conflict before requesting the queue")
	}
}

func TestLegacyHeaderAliasesRespectSourcePrecedence(t *testing.T) {
	for _, tt := range []struct {
		name, env, key, alias string
		want                  Source
		token                 string
	}{
		{"environment wins", "override", "saved", "different", SourceEnvironment, "override"},
		{"Keychain wins", "", "saved", "different", SourceKeychain, "saved-token"},
		{"equivalent", "", "", " bearer legacy  ", SourceLegacy, "legacy"},
		{"blank alias", "", "", "   ", SourceLegacy, "legacy"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv(config.EnvAccessToken, tt.env)
			cfg := config.Default()
			cfg.APIHeaders = map[string]string{"Authorization": "Bearer legacy", " AUTHORIZATION ": tt.alias}
			cfg.Auth.SessionKey = tt.key
			store := newMemoryStore()
			store.credentials["saved"] = Credentials{AccessToken: "saved-token"}
			manager := NewManager(cfg, ManagerOptions{Store: store})
			token, err := manager.AccessToken(t.Context())
			if err != nil || token != tt.token || authutil.ConfiguredSource(cfg) != tt.want {
				t.Fatalf("unexpected credential selection, want source %q, err=%v", tt.want, err)
			}
			session, err := manager.Snapshot(t.Context())
			if err != nil || session.Source != tt.want {
				t.Fatalf("snapshot source %q, want %q, err=%v", session.Source, tt.want, err)
			}
		})
	}
}

func TestPlaybackScopeRequiresConsistentSavedSession(t *testing.T) {
	token := "x." + base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"listener"}`)) + ".y"
	cfg := config.Default()
	session := Session{AccessToken: token, AccountID: "listener", Scope: ScopeWebPlayer}
	key := session.key(cfg.APIBaseURL)
	cfg.Auth = savedMetadata(key, session)
	for _, tc := range []struct {
		name, env, credential string
		want                  string
	}{
		{"matched", "", token, key}, {"override", token, token, ""}, {"opaque", "", "opaque", ""}, {"other", "", "x." + base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"other"}`)) + ".y", ""}, {"issuer", "", token, ""}, {"saved label", "", token, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := cfg
			if tc.name == "issuer" {
				c.APIBaseURL = "https://other.invalid"
			}
			if tc.name == "saved label" {
				c.Auth.AccountID = "other"
			}
			t.Setenv(config.EnvAccessToken, tc.env)
			store := newMemoryStore()
			store.credentials[key] = Credentials{AccessToken: tc.credential}
			manager := NewManager(c, ManagerOptions{Store: store})
			if manager.PlaybackScope(t.Context()) != "" {
				t.Fatal("unresolved credentials were trusted")
			}
			if _, err := manager.AccessToken(t.Context()); err != nil {
				t.Fatal(err)
			}
			if manager.PlaybackScope(t.Context()) != tc.want {
				t.Fatal("wrong playback scope")
			}
		})
	}
}
