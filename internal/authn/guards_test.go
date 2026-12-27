package authn

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"pocketcastsctl/internal/authutil"
	"pocketcastsctl/internal/config"
)

func TestCredentialCommandKeyIsExact(t *testing.T) {
	key := strings.Repeat("a", 64)
	for _, bad := range []string{" " + key, key + "\n", key + "\x00", strings.ToUpper(key), "\n" + key, "", key[:63]} {
		if validateCredentialKey(bad) == nil {
			t.Errorf("accepted invalid command key %q", bad)
		}
	}
}

func TestExchangeRefusesRedirectAndOversize(t *testing.T) {
	for _, test := range []string{"redirect", "oversize"} {
		t.Run(test, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/user/login_pocket_casts" {
					t.Error("credential request followed redirect")
				}
				if test == "redirect" && r.URL.Path == "/user/login_pocket_casts" {
					http.Redirect(w, r, "/other?secret=hidden", http.StatusTemporaryRedirect)
					return
				}
				_, _ = w.Write([]byte(`{"accessToken":"fixture"}`))
				if test == "oversize" {
					_, _ = w.Write([]byte(strings.Repeat(" ", 1<<20)))
				}
			}))
			defer server.Close()
			session, err := NewAPI(server.URL, server.Client()).Login(context.Background(), "a@example.invalid", "test")
			if err == nil || session != (Session{}) || strings.Contains(err.Error(), "hidden") {
				t.Fatal("unsafe exchange result")
			}
		})
	}
}

func TestCancelledSessionWait(t *testing.T) {
	t.Setenv(config.EnvAccessToken, "test")
	m := NewManager(config.Default(), ManagerOptions{})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if token, err := m.AccessToken(ctx); token != "" || !errors.Is(err, context.Canceled) {
		t.Error("cancelled access returned a token or a non-cancellation error")
	}
}

type promptStore struct {
	Store
	started chan struct{}
	release chan struct{}
}

func (s promptStore) Load(ctx context.Context, key string) (Credentials, error) {
	close(s.started)
	select {
	case <-ctx.Done():
		return Credentials{}, ctx.Err()
	case <-s.release:
		return Credentials{AccessToken: "fixture"}, nil
	}
}

func TestWaiterCanCancelDuringKeychainPrompt(t *testing.T) {
	t.Setenv(config.EnvAccessToken, "")
	cfg := config.Default()
	cfg.Auth.SessionKey = "fixture"
	store := promptStore{newMemoryStore(), make(chan struct{}), make(chan struct{})}
	m := NewManager(cfg, ManagerOptions{Store: store})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	owner := make(chan error, 1)
	go func() { _, err := m.AccessToken(ctx); owner <- err }()
	select {
	case <-store.started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	wait, stop := context.WithTimeout(ctx, 25*time.Millisecond)
	defer stop()
	_, err := m.Snapshot(wait)
	close(store.release)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("waiter error: %v", err)
	}
	if err := <-owner; err != nil {
		t.Fatalf("owner error: %v", err)
	}
	if token, err := m.AccessToken(ctx); err != nil || token != "fixture" {
		t.Fatal("cancelled waiter changed owner state")
	}
}

func TestAuthenticationRequestBoundaries(t *testing.T) {
	for _, op := range []string{"verify", "refresh", "login"} {
		for _, scenario := range []string{"redirect", "misrouted", "partial", "denied"} {
			t.Run(op+"/"+scenario, func(t *testing.T) {
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.URL.Path == "/unintended" {
						t.Error("credential reached unintended route")
					}
					switch scenario {
					case "redirect":
						if r.URL.Path != "/unintended" {
							http.Redirect(w, r, "/unintended", 308)
							return
						}
					case "partial":
						w.WriteHeader(206)
					case "denied":
						w.WriteHeader(401)
					}
					_, _ = w.Write([]byte(`{"accessToken":"fixture","error":"private-diagnostic"}`))
				}))
				defer srv.Close()
				base := srv.URL
				if scenario == "misrouted" {
					base += "/unintended?private-diagnostic="
				}
				api := NewAPI(base, srv.Client())
				ctx := context.Background()
				session := Session{AccessToken: "fixture", RefreshToken: "refresh"}
				var err error
				switch op {
				case "login":
					_, err = api.Login(ctx, "user@example.invalid", "test")
				case "refresh":
					_, err = api.refresh(ctx, session)
				case "verify":
					err = api.verify(ctx, session)
				}
				if err == nil || strings.Contains(err.Error(), "private-diagnostic") {
					t.Error("expected sanitized authentication failure")
				}
				if srv.Client().CheckRedirect != nil {
					t.Error("modified caller HTTP client")
				}
			})
		}
	}
}

func TestCancelledProbeRetainsResolvedMetadata(t *testing.T) {
	t.Setenv(config.EnvAccessToken, "fixture")
	m := NewManager(config.Config{}, ManagerOptions{})
	want, err := m.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got, err := m.Snapshot(ctx); err != nil || got != want {
		t.Fatal("cancellation lost previously resolved metadata")
	}
	if token, err := m.AccessToken(ctx); token != "" || !errors.Is(err, context.Canceled) {
		t.Fatal("cancelled caller received credentials")
	}
}

func TestNegativeSavedExpiryStillRequiresRefresh(t *testing.T) {
	t.Setenv(config.EnvAccessToken, "")
	cfg := config.Default()
	cfg.Auth.SessionKey = "fixture"
	t.Setenv(config.EnvConfigPath, t.TempDir()+"/config.json")
	cfg.Auth.ExpiresAt = -1
	store := newMemoryStore()
	store.credentials["fixture"] = Credentials{AccessToken: "expired", RefreshToken: "fixture"}
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/user/token" {
			t.Errorf("unexpected refresh request: %s %s", r.Method, r.URL.Path)
		}
		calls.Add(1)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()
	cfg.APIBaseURL = srv.URL
	writeSavedAuthConfig(t, config.Path(), srv.URL, cfg.Auth, nil)
	m := NewManager(cfg, ManagerOptions{Store: store, HTTP: srv.Client()})
	token, err := m.AccessToken(t.Context())
	if token != "" || !authutil.IsUnauthorizedError(err) || calls.Load() != 1 {
		t.Fatalf("token present=%t, refresh calls=%d, error=%v, want no token and one rejected refresh", token != "", calls.Load(), err)
	}
}

type cancellingReader struct {
	BrowserReader
	cancel context.CancelFunc
}

func (r cancellingReader) Read(context.Context, string, string) ([]string, []string, error) {
	r.cancel()
	return []string{`{"accessToken":"fixture"}`}, nil, nil
}

func TestBrowserCancellationDiscardsCandidates(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	got, _, err := BrowserCandidates(ctx, cancellingReader{cancel: cancel}, "chrome", "Default", time.Now())
	if len(got) != 0 || !errors.Is(err, context.Canceled) {
		t.Fatal("returned candidate after cancellation")
	}
}

func TestRejectOverflowingLifetime(t *testing.T) {
	for _, duration := range []string{"1e30", `"99999999999999999999999"`} {
		if _, err := decodeTokenResponse([]byte(`{"accessToken":"fixture","expiresIn":`+duration+"}"), time.Now()); err == nil {
			t.Errorf("accepted lifetime %s", duration)
		}
	}
}

func TestRefreshRejectsChangedAccount(t *testing.T) {
	for _, body := range []string{
		`{"accessToken":"new","userId":"different"}`,
		`{"accessToken":"x.eyJzdWIiOiJkaWZmZXJlbnQifQ.x","userId":"original"}`,
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(body))
		}))
		got, err := NewAPI(srv.URL, srv.Client()).refresh(context.Background(), Session{AccountID: "original", RefreshToken: "fixture"})
		srv.Close()
		if !errors.Is(err, ErrSessionChanged) || got != (Session{}) {
			t.Error("refresh accepted conflicting account identity")
		}
	}
}

type interruptedStore struct {
	Store
	cancel context.CancelFunc
}

func (s interruptedStore) Save(ctx context.Context, key string, c Credentials) error {
	if err := s.Store.Save(ctx, key, c); err != nil {
		return err
	}
	s.cancel()
	return ctx.Err()
}
func (s interruptedStore) Delete(ctx context.Context, key string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, ok := ctx.Deadline(); !ok {
		return errors.New("unbounded cleanup")
	}
	return s.Store.Delete(ctx, key)
}

func TestCancelledInstallRemovesUnreferencedCredentials(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	store := newMemoryStore()
	t.Setenv(config.EnvConfigPath, t.TempDir()+"/config.json")
	_, err := config.WithSessionWrite(ctx, config.Default(), func(current config.Config, writer config.SessionWriter) (config.Config, error) {
		return installValidated(ctx, current, writer, interruptedStore{store, cancel}, "https://example.invalid", "", Session{AccessToken: "fixture", RefreshToken: "fixture"})
	})
	if !errors.Is(err, context.Canceled) || len(store.credentials) != 0 {
		t.Fatal("cancelled installation left credentials behind")
	}
}

func TestRefreshChecksSavedCredentialsBeforeExchange(t *testing.T) {
	t.Setenv(config.EnvAccessToken, "")
	t.Setenv(config.EnvAPIBaseURL, "")
	t.Setenv(config.EnvConfigPath, t.TempDir()+"/config.json")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Error("submitted a superseded refresh token")
		w.WriteHeader(401)
	}))
	defer srv.Close()
	cfg := config.Default()
	cfg.APIBaseURL = srv.URL
	cfg.Auth.SessionKey = "fixture"
	writeSavedAuthConfig(t, config.Path(), srv.URL, cfg.Auth, nil)
	store := newMemoryStore()
	store.credentials["fixture"] = Credentials{"original", "refresh"}
	m := NewManager(cfg, ManagerOptions{Store: store, HTTP: srv.Client()})
	ctx := context.Background()
	if _, err := m.Snapshot(ctx); err != nil {
		t.Fatal(err)
	}
	store.credentials["fixture"] = Credentials{"original", "replacement"}
	if token, err := m.ForceRefresh(ctx); token != "" || !errors.Is(err, ErrSessionChanged) {
		t.Fatal("did not detect replacement")
	}
}
