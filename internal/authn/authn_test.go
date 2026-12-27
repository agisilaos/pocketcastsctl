package authn

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/steipete/sweetcookie"

	"pocketcastsctl/internal/config"
	"pocketcastsctl/internal/pocketcasts"
	"pocketcastsctl/internal/testenv"
)

func TestMain(m *testing.M) {
	for _, key := range []string{config.EnvAccessToken, config.EnvAPIBaseURL} {
		if err := os.Unsetenv(key); err != nil {
			panic(err)
		}
	}
	testenv.RunWithPrivateCache(m)
}

type memoryStore struct {
	credentials map[string]Credentials
	saves       int
	deletes     []string
	loadErr     error
	saveErr     error
	deleteErr   error
}

func newMemoryStore() *memoryStore {
	return &memoryStore{credentials: map[string]Credentials{}}
}

func writeSavedAuthConfig(t *testing.T, path, apiBaseURL string, auth config.AuthConfig, headers map[string]string) {
	t.Helper()
	doc := map[string]any{
		"browser":      "chrome",
		"browser_app":  "",
		"url_contains": "pocketcasts.com",
		"api_base_url": apiBaseURL,
		"api_headers":  headers,
		"auth":         auth,
	}
	b, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(b, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
}

func (s *memoryStore) Load(_ context.Context, key string) (Credentials, error) {
	if s.loadErr != nil {
		return Credentials{}, s.loadErr
	}
	credentials, ok := s.credentials[key]
	if !ok {
		return Credentials{}, ErrSessionNotFound
	}
	credentials = credentials.normalized()
	if credentials.AccessToken == "" {
		return Credentials{}, errors.New("API session in Keychain has no access token")
	}
	return credentials, nil
}

func (s *memoryStore) Save(_ context.Context, key string, credentials Credentials) error {
	if s.saveErr != nil {
		return s.saveErr
	}
	credentials = credentials.normalized()
	if credentials.AccessToken == "" {
		return errors.New("cannot store an API session without an access token")
	}
	s.credentials[key] = credentials
	s.saves++
	return nil
}

func (s *memoryStore) Delete(_ context.Context, key string) error {
	if s.deleteErr != nil {
		return s.deleteErr
	}
	delete(s.credentials, key)
	s.deletes = append(s.deletes, key)
	return nil
}

func TestUnauthorizedFixturePreservesCallerCache(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("display cache invalidation is disabled on this platform")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", home)
	root, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	if rel, err := filepath.Rel(home, root); err != nil || !filepath.IsLocal(rel) {
		t.Fatal("refusing to seed a cache root outside the test home")
	}
	dir := filepath.Join(root, "pocketcastsctl-upnext-v1")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for _, slot := range []string{"list", "now"} {
		if err := os.WriteFile(filepath.Join(dir, slot), []byte("caller"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.v",
		"-test.run=^TestSavedAccessOnlyRejectionRetainsUnauthorizedStatus$")
	if out, err := cmd.CombinedOutput(); err != nil || !bytes.Contains(out, []byte("--- PASS: TestSavedAccessOnly")) {
		t.Fatalf("unauthorized fixture failed: %v", err)
	}
	for _, slot := range []string{"list", "now"} {
		if data, err := os.ReadFile(filepath.Join(dir, slot)); err != nil || string(data) != "caller" {
			t.Errorf("unauthorized fixture changed caller cache slot %s", slot)
		}
	}
}

func TestManagerFixturesIgnoreInheritedToken(t *testing.T) {
	const token = "caller-token-sentinel"
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.v",
		"-test.run=^TestManager(DoesNotFallBackToPlaintextWhenKeychainSessionFails|ProactivelyRefreshesAndPersistsRotation|RefusesRefreshAgainstTemporaryAPIBase)$")
	cmd.Env = append(os.Environ(), config.EnvAccessToken+"="+token, config.EnvAPIBaseURL+"=")
	out, err := cmd.CombinedOutput()
	if bytes.Contains(out, []byte(token)) {
		t.Fatal("manager fixtures printed the inherited token")
	}
	if err != nil || bytes.Count(out, []byte("--- PASS: TestManager")) != 3 {
		t.Fatalf("expected all three manager fixtures to pass: %v", err)
	}
}

func TestManagerDoesNotFallBackToPlaintextWhenKeychainSessionFails(t *testing.T) {
	store := newMemoryStore()
	store.loadErr = errors.New("Keychain is locked")
	cfg := config.Default()
	cfg.Auth.SessionKey = strings.Repeat("a", 64)
	cfg.APIHeaders["Authorization"] = "Bearer stale-legacy-token"

	manager := NewManager(cfg, ManagerOptions{Store: store})
	if token, err := manager.AccessToken(context.Background()); token != "" || !errors.Is(err, ErrCredentialUnavailable) {
		t.Fatalf("token present=%t error=%v, want unavailable Keychain error", token != "", err)
	}
	if snapshot, _ := manager.Snapshot(context.Background()); snapshot.Source != SourceNone {
		t.Fatalf("source=%q, want none", snapshot.Source)
	}
}

func TestManagerCredentialPrecedence(t *testing.T) {
	store := newMemoryStore()
	store.credentials["active"] = Credentials{AccessToken: "keychain-token"}
	cfg := config.Default()
	cfg.Auth.SessionKey = "active"
	cfg.APIHeaders["Authorization"] = "Bearer legacy-token"

	t.Setenv(config.EnvAccessToken, "environment-token")
	manager := NewManager(cfg, ManagerOptions{Store: store})
	token, err := manager.AccessToken(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if token != "environment-token" {
		t.Fatalf("token = %q, want environment token", token)
	}
	snapshot, _ := manager.Snapshot(context.Background())
	if snapshot.Source != SourceEnvironment {
		t.Fatalf("source = %q, want environment", snapshot.Source)
	}

	t.Setenv(config.EnvAccessToken, "")
	manager = NewManager(cfg, ManagerOptions{Store: store})
	token, err = manager.AccessToken(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if token != "keychain-token" {
		t.Fatalf("token = %q, want keychain token", token)
	}
	snapshot, _ = manager.Snapshot(context.Background())
	if snapshot.Source != SourceKeychain {
		t.Fatalf("source = %q, want keychain", snapshot.Source)
	}

	cfg.Auth = config.AuthConfig{}
	manager = NewManager(cfg, ManagerOptions{Store: store})
	token, err = manager.AccessToken(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if token != "legacy-token" {
		t.Fatalf("legacy fallback = %q, want legacy token", token)
	}
	snapshot, _ = manager.Snapshot(context.Background())
	if snapshot.Source != SourceLegacy {
		t.Fatalf("source = %q, want legacy", snapshot.Source)
	}
}

func TestNeedsAccountConfirmationTreatsUnknownAsDifferent(t *testing.T) {
	tests := []struct {
		name      string
		currentID string
		email     string
		candidate Session
		want      bool
	}{
		{name: "same id", currentID: "account-1", candidate: Session{AccountID: "account-1"}, want: false},
		{name: "different id", currentID: "account-1", candidate: Session{AccountID: "account-2"}, want: true},
		{name: "same email", email: "Person@Example.com", candidate: Session{Email: "person@example.com"}, want: false},
		{name: "unknown candidate", currentID: "account-1", candidate: Session{}, want: true},
		{name: "unknown current", candidate: Session{AccountID: "account-1"}, want: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := NeedsAccountConfirmation(tt.currentID, tt.email, tt.candidate); got != tt.want {
				t.Fatalf("NeedsAccountConfirmation() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestManagerProactivelyRefreshesAndPersistsRotation(t *testing.T) {
	var refreshCalls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/user/token" {
			t.Errorf("path = %q", r.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		refreshCalls++
		_ = json.NewEncoder(w).Encode(map[string]any{
			"accessToken":  "new-access",
			"refreshToken": "new-refresh",
			"expiresIn":    3600,
			"tokenType":    "Bearer",
		})
	}))
	defer server.Close()

	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", home)
	configPath := filepath.Join(home, "config.json")
	t.Setenv(config.EnvConfigPath, configPath)
	store := newMemoryStore()
	store.credentials["active"] = Credentials{
		AccessToken:  "old-access",
		RefreshToken: "old-refresh",
	}
	now := time.Unix(1_750_000_000, 0)
	cfg := config.Default()
	cfg.APIBaseURL = server.URL
	cfg.Auth = config.AuthConfig{SessionKey: "active", Scope: ScopeWebPlayer, ExpiresAt: now.Add(30 * time.Second).Unix()}
	writeSavedAuthConfig(t, configPath, server.URL, cfg.Auth, map[string]string{})
	manager := NewManager(cfg, ManagerOptions{Store: store, HTTP: server.Client(), Now: func() time.Time { return now }})

	token, err := manager.AccessToken(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if token != "new-access" || refreshCalls != 1 {
		t.Fatalf("expected rotated access token after one refresh, refresh calls = %d", refreshCalls)
	}
	if got := store.credentials["active"].RefreshToken; got != "new-refresh" {
		t.Fatal("rotated refresh token was not stored")
	}
	saved, err := config.LoadSaved()
	if err != nil {
		t.Fatal(err)
	}
	if saved.Auth == nil || saved.Auth.SessionKey != "active" {
		t.Fatal("refresh did not preserve the active session key")
	}
	if want := now.Add(time.Hour).Unix(); saved.Auth.ExpiresAt != want {
		t.Fatalf("saved expiry = %d, want %d", saved.Auth.ExpiresAt, want)
	}
}

func TestSavedAccessOnlyRejectionRetainsUnauthorizedStatus(t *testing.T) {
	t.Setenv(config.EnvAccessToken, "")
	t.Setenv(config.EnvAPIBaseURL, "")
	t.Setenv(config.EnvConfigPath, filepath.Join(t.TempDir(), "config.json"))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/up_next/list" {
			t.Errorf("unexpected refresh request: %s", r.URL.Path)
		}
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()
	writeSavedAuthConfig(t, config.Path(), server.URL, config.AuthConfig{SessionKey: "active"}, nil)
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	store := newMemoryStore()
	store.credentials["active"] = Credentials{AccessToken: "fixture"}
	client, _ := NewPocketCastsClient(cfg, ManagerOptions{Store: store, HTTP: server.Client()})
	_, err = client.UpNextList(context.Background(), "0")
	var rejection *pocketcasts.HTTPError
	if !errors.As(err, &rejection) || rejection.Status != http.StatusUnauthorized || store.saves != 0 {
		t.Fatalf("want HTTP 401 without credential writes, got error=%v saves=%d", err, store.saves)
	}
}

func TestManagerRefusesRefreshAgainstTemporaryAPIBase(t *testing.T) {
	var refreshCalls int
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		refreshCalls++
	}))
	defer server.Close()

	configPath := filepath.Join(t.TempDir(), "config.json")
	t.Setenv(config.EnvConfigPath, configPath)
	writeSavedAuthConfig(t, configPath, config.Default().APIBaseURL, config.AuthConfig{SessionKey: "active"}, map[string]string{})
	t.Setenv(config.EnvAPIBaseURL, server.URL)
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	store := newMemoryStore()
	store.credentials["active"] = Credentials{AccessToken: "old-access", RefreshToken: "old-refresh"}
	cfg.Auth.ExpiresAt = time.Now().Add(-time.Minute).Unix()
	manager := NewManager(cfg, ManagerOptions{Store: store, HTTP: server.Client()})

	if _, err := manager.AccessToken(context.Background()); !errors.Is(err, config.ErrAPIBaseURLOverride) {
		t.Fatalf("AccessToken error = %v, want ErrAPIBaseURLOverride", err)
	}
	if refreshCalls != 0 || store.saves != 0 {
		t.Fatalf("refreshCalls=%d saves=%d", refreshCalls, store.saves)
	}
}

func TestAPIValidateRefreshesRejectedCandidate(t *testing.T) {
	var refreshCalls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/up_next/list":
			if r.Header.Get("Authorization") == "Bearer stale-access" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte(`{"episodes":[]}`))
		case "/user/token":
			refreshCalls++
			_ = json.NewEncoder(w).Encode(map[string]any{
				"accessToken":  "fresh-access",
				"refreshToken": "rotated-refresh",
				"expiresIn":    3600,
			})
		default:
			t.Errorf("unexpected path %q", r.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer server.Close()

	validated, err := NewAPI(server.URL, server.Client()).Validate(context.Background(), Session{
		AccessToken:  "stale-access",
		RefreshToken: "old-refresh",
		Scope:        ScopeWebPlayer,
		Method:       "browser-dia",
	})
	if err != nil {
		t.Fatal(err)
	}
	if validated.AccessToken != "fresh-access" || validated.RefreshToken != "rotated-refresh" {
		t.Fatal("validated session was not rotated")
	}
	if refreshCalls != 1 || validated.Method != "browser-dia" {
		t.Fatalf("refresh calls=%d method=%q", refreshCalls, validated.Method)
	}
}

func TestAPIValidateDoesNotRefreshAfterServerFailure(t *testing.T) {
	var refreshCalls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/up_next/list":
			w.WriteHeader(http.StatusInternalServerError)
		case "/user/token":
			refreshCalls++
			w.WriteHeader(http.StatusOK)
		default:
			t.Errorf("unexpected path %q", r.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer server.Close()

	_, err := NewAPI(server.URL, server.Client()).Validate(context.Background(), Session{
		AccessToken:  "access",
		RefreshToken: "refresh",
		Scope:        ScopeWebPlayer,
	})
	if err == nil || refreshCalls != 0 {
		t.Fatalf("error=%v refresh calls=%d, want server error without refresh", err, refreshCalls)
	}
}

func TestInstallValidatesBeforeReplacingActiveSession(t *testing.T) {
	store := newMemoryStore()
	store.credentials["old"] = Credentials{AccessToken: "old-access"}
	cfg := config.Default()
	cfg.Auth.SessionKey = "old"
	cfg.APIHeaders["Authorization"] = "Bearer legacy"
	configPath := filepath.Join(t.TempDir(), "config.json")
	t.Setenv(config.EnvConfigPath, configPath)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer candidate" {
			t.Error("unexpected Authorization header")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"episodes":[]}`))
	}))
	defer server.Close()
	cfg.APIBaseURL = server.URL
	writeSavedAuthConfig(t, configPath, server.URL, cfg.Auth, cfg.APIHeaders)

	updated, err := Install(context.Background(), cfg, store, NewAPI(server.URL, server.Client()), Session{
		AccessToken:  "candidate",
		RefreshToken: "refresh",
		Scope:        ScopeWebPlayer,
		Method:       "password",
		Email:        "person@example.com",
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Auth.SessionKey == "" || updated.Auth.SessionKey == "old" {
		t.Fatalf("new session key = %q", updated.Auth.SessionKey)
	}
	if _, ok := store.credentials["old"]; ok {
		t.Fatal("old session was not removed after replacement")
	}
	if _, ok := updated.APIHeaders["Authorization"]; ok {
		t.Fatal("legacy Authorization header survived successful install")
	}
	saved, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	manager := NewManager(saved, ManagerOptions{Store: store})
	reloaded, err := manager.Snapshot(context.Background())
	token, tokenErr := manager.AccessToken(context.Background())
	if err != nil || tokenErr != nil || reloaded.Source != SourceKeychain || token != "candidate" || store.credentials[updated.Auth.SessionKey].RefreshToken != "refresh" || reloaded.Email != "person@example.com" || reloaded.Method != "password" || reloaded.Scope != ScopeWebPlayer {
		t.Fatal("installed session could not be reconstructed in a new process")
	}
}

func TestSessionKeyIsStableAndScoped(t *testing.T) {
	base := Session{AccountID: "account-1", Scope: ScopeWebPlayer}
	key := base.key("https://api.pocketcasts.com/")
	if len(key) != 64 || key != base.key("https://api.pocketcasts.com") {
		t.Fatalf("key=%q is not a stable SHA-256 key", key)
	}
	if key == base.key("https://other.example") {
		t.Fatal("API base URL did not scope the credential key")
	}
	other := Session{AccountID: "account-2", Scope: ScopeWebPlayer}
	if key == other.key("https://api.pocketcasts.com") {
		t.Fatal("account identity did not scope the credential key")
	}
}

func TestInstallMetadataFailureKeepsSameAccountCredentialUsable(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"episodes":[]}`))
	}))
	defer server.Close()
	candidate := Session{AccessToken: "new-access", AccountID: "account-1", Scope: ScopeWebPlayer}
	key := candidate.key(server.URL)
	store := newMemoryStore()
	store.credentials[key] = Credentials{AccessToken: "old-access"}
	cfg := config.Default()
	cfg.APIBaseURL = server.URL
	cfg.Auth = config.AuthConfig{SessionKey: key, AccountID: "account-1", Scope: ScopeWebPlayer}
	configDir := t.TempDir()
	configPath := filepath.Join(configDir, "config.json")
	t.Setenv(config.EnvConfigPath, configPath)
	writeSavedAuthConfig(t, configPath, server.URL, cfg.Auth, map[string]string{})
	if err := os.Chmod(configDir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(configDir, 0o700) })

	updated, err := Install(context.Background(), cfg, store, NewAPI(server.URL, server.Client()), candidate)
	var partial *PartialPersistenceError
	if !errors.As(err, &partial) || partial.Outcome != InstallMetadataFailed || !strings.Contains(err.Error(), "session installed") {
		t.Fatalf("updated=%+v error=%v", updated.Auth, err)
	}
	if got := store.credentials[key].AccessToken; got != "new-access" {
		t.Fatalf("stored access token=%q, want validated replacement", got)
	}
	if len(store.deletes) != 0 {
		t.Fatalf("active credential was deleted after metadata failure: %v", store.deletes)
	}
}

func TestInstallFailurePreservesActiveSession(t *testing.T) {
	store := newMemoryStore()
	store.credentials["old"] = Credentials{AccessToken: "old-access"}
	cfg := config.Default()
	cfg.Auth.SessionKey = "old"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"unauthorized"}`))
	}))
	defer server.Close()
	cfg.APIBaseURL = server.URL
	configPath := filepath.Join(t.TempDir(), "config.json")
	t.Setenv(config.EnvConfigPath, configPath)
	writeSavedAuthConfig(t, configPath, server.URL, cfg.Auth, map[string]string{})

	_, err := Install(context.Background(), cfg, store, NewAPI(server.URL, server.Client()), Session{AccessToken: "rejected"})
	if err == nil {
		t.Fatal("Install succeeded with a rejected token")
	}
	if got := store.credentials["old"].AccessToken; got != "old-access" {
		t.Fatalf("old token = %q", got)
	}
	if store.saves != 0 || len(store.deletes) != 0 {
		t.Fatalf("store mutated before validation: saves=%d deletes=%v", store.saves, store.deletes)
	}
}

func TestLogoutPreservesCredentialsOnConfigReadFailure(t *testing.T) {
	store := newMemoryStore()
	store.credentials["old"] = Credentials{AccessToken: "old-access"}
	cfg := config.Default()
	cfg.Auth.SessionKey = "old"

	t.Setenv(config.EnvConfigPath, t.TempDir())
	if _, err := Logout(t.Context(), cfg, store); !errors.Is(err, syscall.EISDIR) {
		t.Fatalf("want config read failure, got %v", err)
	}
	if _, ok := store.credentials["old"]; !ok {
		t.Fatal("config read failure lost the saved credentials")
	}
	if len(store.deletes) != 0 {
		t.Fatalf("delete calls=%v, want none", store.deletes)
	}
}

func TestLogoutClearsSavedSessionUnderTemporaryAPIBase(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.json")
	t.Setenv(config.EnvConfigPath, configPath)
	writeSavedAuthConfig(t, configPath, config.Default().APIBaseURL, config.AuthConfig{SessionKey: "old"}, map[string]string{"Authorization": "Bearer legacy"})
	t.Setenv(config.EnvAPIBaseURL, "https://temporary.example")
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	store := newMemoryStore()
	store.credentials["old"] = Credentials{AccessToken: "old-access"}

	if _, err := Logout(context.Background(), cfg, store); err != nil {
		t.Fatal(err)
	}
	if _, ok := store.credentials["old"]; ok {
		t.Fatal("logout retained the saved Keychain session")
	}
	b, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "auth") || strings.Contains(strings.ToLower(string(b)), "authorization") {
		t.Fatalf("logout retained saved auth data: %s", b)
	}
}

type fixtureBrowserReader struct {
	profiles []string
	values   map[string][]string
}

func (r fixtureBrowserReader) Profiles(string) ([]string, error) { return r.profiles, nil }
func (r fixtureBrowserReader) Read(_ context.Context, _, profile string) ([]string, []string, error) {
	values, ok := r.values[profile]
	if !ok {
		return nil, nil, errors.New("profile unavailable")
	}
	return values, nil, nil
}

func TestBrowserCandidatesFixturesForAllSupportedBrowsers(t *testing.T) {
	cookie := url.PathEscape(`{"accessToken":"fixture-access","refreshToken":"fixture-refresh","expiresIn":3600,"tokenType":"Bearer"}`)
	for _, browser := range []string{"chrome", "dia", "safari"} {
		t.Run(browser, func(t *testing.T) {
			profile := "Default"
			if browser == "safari" {
				profile = ""
			}
			reader := fixtureBrowserReader{profiles: []string{profile}, values: map[string][]string{profile: {cookie}}}
			candidates, warnings, err := BrowserCandidates(context.Background(), reader, browser, "", time.Unix(100, 0))
			if err != nil {
				t.Fatal(err)
			}
			if len(warnings) != 0 || len(candidates) != 1 {
				t.Fatalf("candidates=%d warnings=%v", len(candidates), warnings)
			}
			if got := candidates[0].Session.Method; got != "browser-"+browser {
				t.Fatalf("method = %q", got)
			}
		})
	}
}

func TestSweetCookieReaderMapsEverySupportedBrowserExplicitly(t *testing.T) {
	want := map[string]sweetcookie.Browser{
		"chrome": sweetcookie.BrowserChrome,
		"dia":    sweetcookie.BrowserDia,
		"safari": sweetcookie.BrowserSafari,
	}
	for browser, source := range want {
		t.Run(browser, func(t *testing.T) {
			reader := &SweetCookieReader{get: func(_ context.Context, opts sweetcookie.Options) (sweetcookie.Result, error) {
				if len(opts.Browsers) != 1 || opts.Browsers[0] != source {
					t.Fatalf("browser options = %v, want %s", opts.Browsers, source)
				}
				if opts.URL != pocketCastsCookieURL || len(opts.Names) != 1 || opts.Names[0] != "auth" {
					t.Fatalf("cookie filter was not exact: %+v", opts)
				}
				return sweetcookie.Result{Cookies: []sweetcookie.Cookie{{Name: "auth", Value: "fixture"}}}, nil
			}}
			values, _, err := reader.Read(context.Background(), browser, "")
			if err != nil {
				t.Fatal(err)
			}
			if len(values) != 1 || values[0] != "fixture" {
				t.Fatalf("values = %v", values)
			}
		})
	}
}

func TestBrowserCandidatesRetainMultipleProfiles(t *testing.T) {
	cookie := url.PathEscape(`{"accessToken":"fixture-access","refreshToken":"fixture-refresh"}`)
	reader := fixtureBrowserReader{
		profiles: []string{"Default", "Profile 1"},
		values: map[string][]string{
			"Default":   {cookie},
			"Profile 1": {cookie},
		},
	}
	candidates, _, err := BrowserCandidates(context.Background(), reader, "dia", "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(candidates) != 2 {
		t.Fatalf("candidate count = %d, want 2", len(candidates))
	}
}

func TestDecodeBrowserCookieRejectsMissingToken(t *testing.T) {
	_, err := DecodeBrowserCookie(url.PathEscape(`{"refreshToken":"only-refresh"}`), time.Now())
	if err == nil || !strings.Contains(err.Error(), "access token") {
		t.Fatalf("error = %v", err)
	}
}

func TestBrowserRecoveryHintIsActionableWithoutRawPaths(t *testing.T) {
	tests := []struct {
		browser  string
		warning  string
		contains string
	}{
		{browser: "safari", warning: "open /Users/person/Library/Cookies: operation not permitted", contains: "Full Disk Access"},
		{browser: "chrome", warning: `sweetcookie: chrome profile "Default" not found`, contains: "install Chrome"},
		{browser: "dia", warning: "macOS keychain read failed", contains: "allow Keychain access"},
	}
	for _, tt := range tests {
		hint := BrowserRecoveryHint(tt.browser, []string{tt.warning})
		if !strings.Contains(hint, tt.contains) {
			t.Fatalf("hint = %q, want %q", hint, tt.contains)
		}
		if strings.Contains(hint, "/Users/person") {
			t.Fatalf("raw path leaked into hint: %q", hint)
		}
	}
}
