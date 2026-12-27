package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"pocketcastsctl/internal/authn"
	"pocketcastsctl/internal/config"
)

func TestCollectNowSnapshotSharesOneRequest(t *testing.T) {
	t.Setenv(config.EnvAccessToken, "token")
	t.Setenv(config.EnvConfigPath, filepath.Join(t.TempDir(), "config.json"))
	for _, verify := range []bool{false, true} {
		t.Run(fmt.Sprint(verify), func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if calls.Add(1) > 1 {
					w.WriteHeader(http.StatusUnauthorized)
					return
				}
				_, _ = io.WriteString(w, `{"episodes":[{"uuid":"94c87775-4f63-42db-9684-e3b1b5fbac08","title":" First "},{"uuid":"94c87775-4f63-42db-9684-e3b1b5fbac08","title":"Repeated"}],"episodeSync":[{"uuid":"94c87775-4f63-42db-9684-e3b1b5fbac08","playedUpTo":12}]}`)
			}))
			defer server.Close()
			cfg := config.Config{APIBaseURL: server.URL, Browser: "unsupported-test-browser"}
			snapshot := (Runtime{}).CollectNowSnapshot(context.Background(), cfg, NowOptions{VerifyAuth: verify})
			wantAuth := AuthConfigured
			if verify {
				wantAuth = "verified"
			}
			if snapshot.Auth.Status != wantAuth || snapshot.Queue.Status != "ready" || calls.Load() != 1 {
				t.Fatalf("snapshot=%+v calls=%d", snapshot, calls.Load())
			}
			if snapshot.Queue.Total != 2 || snapshot.Queue.NextTitle != "First" || snapshot.Queue.InProgressCount != 1 {
				t.Fatalf("queue occurrence/progress contract changed: %+v", snapshot.Queue)
			}
			if !snapshot.Auth.AuthorizationExists || snapshot.Auth.Source != "environment" || snapshot.Auth.Method != "environment" {
				t.Fatalf("credential metadata changed: %+v", snapshot.Auth)
			}
		})
	}
}

func TestCollectNowSnapshotRejectsAmbiguousOrMissingQueue(t *testing.T) {
	t.Setenv(config.EnvAccessToken, "token")
	t.Setenv(config.EnvConfigPath, filepath.Join(t.TempDir(), "config.json"))
	const episode = `{"uuid":"94c87775-4f63-42db-9684-e3b1b5fbac08","title":"First"}`
	for _, tc := range []struct{ name, body string }{
		{"conflicting queues", `{"episodes":[` + episode + `],"up_next":{"episodes":[]}}`},
		{"metadata only", `{"episodeSync":[` + episode + `]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				calls.Add(1)
				_, _ = io.WriteString(w, tc.body)
			}))
			defer server.Close()

			cfg := config.Config{APIBaseURL: server.URL, Browser: "unsupported-test-browser"}
			snapshot := (Runtime{}).CollectNowSnapshot(context.Background(), cfg, NowOptions{VerifyAuth: true})
			if snapshot.Auth.Status != "verified" || calls.Load() != 1 {
				t.Errorf("auth=%+v calls=%d, want verified with one request", snapshot.Auth, calls.Load())
			}
			want := NowQueueStatus{Status: "unavailable", Error: "failed to parse queue"}
			if snapshot.Queue != want {
				t.Errorf("queue=%+v, want %+v", snapshot.Queue, want)
			}
			for _, action := range snapshot.Actions {
				if strings.Contains(action, " pick ") {
					t.Errorf("unexpected playback suggestion for unavailable queue: %s", action)
				}
			}
		})
	}
}

func TestNowProbeRetryBudget(t *testing.T) {
	t.Setenv(config.EnvAccessToken, "token")
	for _, verify := range []bool{false, true} {
		for _, recover := range []bool{false, true} {
			t.Run(fmt.Sprintf("verify=%v/recover=%v", verify, recover), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					start := time.Now()
					calls := 0
					httpClient := &http.Client{Transport: probeTransport(func(*http.Request) (*http.Response, error) {
						calls++
						if recover && calls == 2 {
							return probeResponse(200, `{"episodes":[]}`), nil
						}
						return probeResponse(503, "unavailable"), nil
					})}
					auth, queue := collectNowAPIStatus(context.Background(), config.Config{}, NowOptions{VerifyAuth: verify}, authn.ManagerOptions{HTTP: httpClient})
					wantCalls, wantAuth, wantQueue := 1, AuthConfigured, QueueUnavailable
					wantElapsed := time.Duration(0)
					if verify {
						wantElapsed = 150 * time.Millisecond
						wantCalls, wantAuth = 2, "unverified"
						if recover {
							wantAuth, wantQueue = "verified", "empty"
						}
					}
					if calls != wantCalls || auth.Status != wantAuth || queue.Status != wantQueue {
						t.Fatalf("calls=%d auth=%+v queue=%+v", calls, auth, queue)
					}
					if elapsed := time.Since(start); elapsed != wantElapsed {
						t.Fatalf("elapsed=%v, want %v", elapsed, wantElapsed)
					}
				})
			})
		}
	}
}

type probeStore struct {
	load func(context.Context) (authn.Credentials, error)
	save func(context.Context, authn.Credentials) error
}

func (store probeStore) Load(ctx context.Context, _ string) (authn.Credentials, error) {
	return store.load(ctx)
}

func (store probeStore) Save(ctx context.Context, _ string, session authn.Credentials) error {
	return store.save(ctx, session)
}

func (store probeStore) Delete(context.Context, string) error { return errors.New("unexpected delete") }

func TestNowProbeUsesOneManagerThroughRefresh(t *testing.T) {
	t.Setenv(config.EnvAccessToken, "")
	t.Setenv(config.EnvAPIBaseURL, "")
	for _, proactive := range []bool{false, true} {
		for _, verify := range []bool{false, true} {
			t.Run(fmt.Sprintf("proactive=%v/verify=%v", proactive, verify), func(t *testing.T) {
				t.Setenv(config.EnvConfigPath, filepath.Join(t.TempDir(), "config.json"))
				now := time.Now()
				expires := now.Add(time.Hour).Unix()
				if proactive {
					expires = now.Add(-time.Hour).Unix()
				}
				cfg := config.Config{
					APIBaseURL: "https://api.example.test",
					Auth:       config.AuthConfig{SessionKey: strings.Repeat("a", 64), Method: "password", ExpiresAt: expires},
					APIHeaders: map[string]string{"Authorization": "Bearer unused-legacy-token"},
				}
				raw, err := json.Marshal(cfg)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(config.Path(), raw, 0o600); err != nil {
					t.Fatal(err)
				}
				loads, saves, refreshes, requests := 0, 0, 0, 0
				store := probeStore{
					load: func(context.Context) (authn.Credentials, error) {
						loads++
						// Match Keychain: it returns tokens, not configuration metadata.
						return authn.Credentials{AccessToken: "old-access", RefreshToken: "old-refresh"}, nil
					},
					save: func(_ context.Context, session authn.Credentials) error {
						saves++
						if session.AccessToken != "fresh-access" || session.RefreshToken != "fresh-refresh" {
							t.Fatalf("unexpected saved rotation")
						}
						return nil
					},
				}
				httpClient := &http.Client{Transport: probeTransport(func(request *http.Request) (*http.Response, error) {
					switch request.URL.Path {
					case "/user/token":
						refreshes++
						return probeResponse(200, `{"accessToken":"fresh-access","refreshToken":"fresh-refresh","expiresIn":7200}`), nil
					case "/up_next/list":
						requests++
						if request.Header.Get("Authorization") == "Bearer old-access" {
							return probeResponse(401, "rejected"), nil
						}
						if request.Header.Get("Authorization") != "Bearer fresh-access" {
							t.Fatal("unexpected credential")
						}
						return probeResponse(200, `{"episodes":[]}`), nil
					default:
						t.Fatalf("unexpected request %s", request.URL)
						return nil, errors.New("unexpected request")
					}
				})}
				auth, queue := collectNowAPIStatus(context.Background(), cfg, NowOptions{VerifyAuth: verify}, authn.ManagerOptions{Store: store, HTTP: httpClient, Now: func() time.Time { return now }})
				wantAuth, wantRequests := AuthConfigured, 2
				if verify {
					wantAuth = "verified"
				}
				if proactive {
					wantRequests = 1
				}
				// One initial load and rechecks before exchange and persistence.
				// Both probes still share one manager and one token exchange.
				if loads != 3 || saves != 1 || refreshes != 1 || requests != wantRequests || auth.Status != wantAuth || queue.Status != "empty" {
					t.Fatalf("loads=%d saves=%d refreshes=%d requests=%d auth=%+v queue=%+v", loads, saves, refreshes, requests, auth, queue)
				}
				if auth.Source != "keychain" || auth.Method != "password" || !auth.TokenExpiryKnown || auth.TokenExpiryUnix != now.Add(2*time.Hour).Unix() {
					t.Fatalf("metadata does not reflect the refreshed session: %+v", auth)
				}
			})
		}
	}
}

func TestNowProbeCredentialLoadFailureDoesNotFallBack(t *testing.T) {
	t.Setenv(config.EnvAccessToken, "")
	for _, loadErr := range []error{errors.New("Keychain unavailable"), nil} {
		loads, requests := 0, 0
		store := probeStore{load: func(context.Context) (authn.Credentials, error) {
			loads++
			return authn.Credentials{}, loadErr
		}}
		client := &http.Client{Transport: probeTransport(func(*http.Request) (*http.Response, error) {
			requests++
			return probeResponse(200, `{"episodes":[]}`), nil
		})}
		cfg := config.Config{Auth: config.AuthConfig{SessionKey: "active"}, APIHeaders: map[string]string{"Authorization": "Bearer legacy-token"}}
		auth, queue := collectNowAPIStatus(context.Background(), cfg, NowOptions{VerifyAuth: true}, authn.ManagerOptions{Store: store, HTTP: client})
		if loads != 1 || requests != 0 || auth.Status != "unavailable" || auth.AuthorizationExists || queue.Status != "unavailable" || auth.Error == "" {
			t.Fatalf("loads=%d requests=%d auth=%+v queue=%+v", loads, requests, auth, queue)
		}
	}
}

func TestNowProbeRefreshFailuresKeepStructuredClassification(t *testing.T) {
	t.Setenv(config.EnvAccessToken, "")
	for _, status := range []int{401, 403, 429, 503} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			t.Setenv(config.EnvConfigPath, filepath.Join(t.TempDir(), "config.json"))
			cfg := config.Config{APIBaseURL: "https://api.example.test", Auth: config.AuthConfig{SessionKey: "active"}}
			raw, err := json.Marshal(cfg)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(config.Path(), raw, 0o600); err != nil {
				t.Fatal(err)
			}
			loads, refreshes, requests := 0, 0, 0
			store := probeStore{load: func(context.Context) (authn.Credentials, error) {
				loads++
				return authn.Credentials{AccessToken: "old-access", RefreshToken: "old-refresh"}, nil
			}}
			client := &http.Client{Transport: probeTransport(func(request *http.Request) (*http.Response, error) {
				if request.URL.Path == "/user/token" {
					refreshes++
					return probeResponse(status, `{"error":"refresh failed"}`), nil
				}
				requests++
				return probeResponse(401, "rejected"), nil
			})}
			auth, queue := collectNowAPIStatus(context.Background(), cfg, NowOptions{VerifyAuth: true}, authn.ManagerOptions{Store: store, HTTP: client})
			wantAuth, wantQueue, wantCalls := AuthUnverified, QueueUnavailable, 1
			if status == 401 {
				wantAuth, wantQueue = "unauthorized", "unauthorized"
			}
			// Even a transient token endpoint error must not replay rotation.
			if loads != 1+wantCalls || refreshes != wantCalls || requests != wantCalls || auth.Status != wantAuth || queue.Status != wantQueue {
				t.Fatalf("loads=%d refreshes=%d requests=%d auth=%+v queue=%+v", loads, refreshes, requests, auth, queue)
			}
			if !strings.HasPrefix(auth.Error, "auth verify: ") || (status != 401 && !strings.Contains(queue.Error, fmt.Sprintf("http %d", status))) {
				t.Fatalf("error contract changed: auth=%+v queue=%+v", auth, queue)
			}
		})
	}
}
