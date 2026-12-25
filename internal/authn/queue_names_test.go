//go:build darwin || linux

package authn

import (
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"pocketcastsctl/internal/config"
)

func TestQueueNamesReuseListCredential(t *testing.T) {
	const episode = "11111111-1111-4111-8111-111111111111"
	const show = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	for _, tc := range []struct {
		name, token string
		refreshes   int32
	}{
		{"crosses refresh threshold", "original", 0},
		{"after list replay", "rotated", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("XDG_CACHE_HOME", home)
			t.Setenv(config.EnvAccessToken, "")
			t.Setenv(config.EnvAPIBaseURL, "")
			path := filepath.Join(home, "config.json")
			t.Setenv(config.EnvConfigPath, path)
			var refreshes, batches atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/up_next/list":
					if tc.refreshes == 1 && r.Header.Get("Authorization") == "Bearer original" {
						w.WriteHeader(401)
						return
					}
					io.WriteString(w, `{"episodes":[{"uuid":"`+episode+`","podcast":"`+show+`","title":"Test"}]}`)
				case "/user/token":
					refreshes.Add(1)
					io.WriteString(w, `{"accessToken":"rotated","refreshToken":"replacement","expiresIn":61}`)
				case "/user/episodes":
					batches.Add(1)
					if r.Header.Get("Authorization") != "Bearer "+tc.token {
						t.Error("batch changed the successful listing credential")
					}
					io.WriteString(w, "\x12\x56\x0a\x24"+episode+"\x5a\x24"+show+"\x62\x08Acquired")
				default:
					t.Errorf("unexpected path %s", r.URL.Path)
				}
			}))
			defer server.Close()
			now := time.Now()
			cfg := config.Default()
			cfg.APIBaseURL = server.URL
			cfg.Auth = config.AuthConfig{SessionKey: "active", Scope: ScopeWebPlayer, ExpiresAt: now.Unix() + 61}
			writeSavedAuthConfig(t, path, server.URL, cfg.Auth, map[string]string{})
			store := newMemoryStore()
			store.credentials["active"] = Credentials{AccessToken: "original", RefreshToken: "refresh"}
			client, _ := NewPocketCastsClient(cfg, ManagerOptions{Store: store, HTTP: server.Client(), Now: func() time.Time { return now }})
			snapshot, err := client.UpNextList(t.Context(), "1")
			if err != nil {
				t.Fatal(err)
			}
			now = now.Add(2 * time.Second)
			for range 2 {
				if got := client.PodcastNames(t.Context(), snapshot.Episodes); got[show] != "Acquired" {
					t.Errorf("names: %v", got)
				}
			}
			if refreshes.Load() != tc.refreshes || store.saves != int(tc.refreshes) {
				t.Errorf("refreshes=%d saves=%d, want %d during list only", refreshes.Load(), store.saves, tc.refreshes)
			}
			if batches.Load() != 1 {
				t.Errorf("batches=%d, want one cold lookup and one hit", batches.Load())
			}
		})
	}
}
