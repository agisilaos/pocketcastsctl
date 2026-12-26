//go:build darwin || linux

package authn

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"pocketcastsctl/internal/config"
	"pocketcastsctl/internal/upnextcache"
)

func TestDisplayCacheRequiresActiveSavedCredential(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", home)
	t.Setenv("POCKETCASTS_UP_NEXT_CACHE", "1")
	t.Setenv(config.EnvAccessToken, "")
	t.Setenv(config.EnvConfigPath, filepath.Join(home, "config.json"))
	t.Setenv(config.EnvAPIBaseURL, "")
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/user/token" {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		calls.Add(1)
		fmt.Fprint(w, `{"episodes":[]}`)
	}))
	defer server.Close()
	store := newMemoryStore()
	store.credentials["current"] = Credentials{AccessToken: "saved", RefreshToken: "refresh"}
	cfg := config.Config{APIBaseURL: server.URL, Auth: config.AuthConfig{SessionKey: "current"}}
	writeSavedAuthConfig(t, config.Path(), server.URL, cfg.Auth, nil)
	check := func(want error, requests int32) {
		t.Helper()
		client, _ := NewPocketCastsClient(cfg, ManagerOptions{Store: store})
		_, err := client.UpNextList(upnextcache.ReadOnly(context.Background(), cfg, upnextcache.Dashboard), "0")
		if !errors.Is(err, want) || calls.Load() != requests {
			t.Fatalf("requests=%d, error=%v", calls.Load(), err)
		}
	}
	check(nil, 1)
	// A refresh precheck followed by a failed network exchange changes
	// neither the credentials nor the active metadata.
	manager := NewManager(cfg, ManagerOptions{Store: store, HTTP: server.Client()})
	if _, err := manager.ForceRefresh(t.Context()); err == nil {
		t.Fatal("expected refresh exchange failure")
	}
	check(nil, 1)
	store.loadErr = errors.New("locked")
	check(ErrCredentialUnavailable, 1)
	store.loadErr = nil
	store.credentials["current"] = Credentials{AccessToken: "saved"}
	cfg.Auth.ExpiresAt = time.Now().Unix() - 10
	check(nil, 2)
	check(nil, 3)
	cfg.Auth.ExpiresAt = 0
	store.credentials["current"] = Credentials{AccessToken: "replacement"}
	check(nil, 4)
	check(nil, 4)
	if _, err := Logout(context.Background(), cfg, store); err != nil {
		t.Fatal(err)
	}
	check(ErrCredentialUnavailable, 4)
	// Reinstalling even the same credential must not resurrect the old display.
	store.credentials["current"] = Credentials{AccessToken: "replacement"}
	check(nil, 5)
}
