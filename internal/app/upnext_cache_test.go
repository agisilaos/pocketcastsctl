//go:build darwin || linux

package app

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"pocketcastsctl/internal/authn"
	"pocketcastsctl/internal/config"
	"pocketcastsctl/internal/upnextcache"
)

func TestVerificationIgnoresDisplayPermission(t *testing.T) {
	for _, mode := range []string{"verify", "dashboard", "candidate"} {
		t.Run(mode, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("XDG_CACHE_HOME", home)
			t.Setenv(config.EnvAccessToken, "fixture")
			t.Setenv("POCKETCASTS_UP_NEXT_CACHE", "1")
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if calls.Add(1) > 1 {
					w.WriteHeader(401)
					return
				}
				fmt.Fprint(w, `{"episodes":[]}`)
			}))
			defer server.Close()
			cfg := config.Config{APIBaseURL: server.URL}
			ctx := upnextcache.ReadOnly(context.Background(), cfg, upnextcache.Dashboard)
			for range 2 {
				_, q := collectNowAPIStatus(ctx, cfg, NowOptions{}, authn.ManagerOptions{})
				if q.Status != "empty" || calls.Load() != 1 {
					t.Fatal("fixture did not warm the display")
				}
			}
			switch mode {
			case "verify":
				if (Runtime{}).VerifyAuth(ctx, cfg) == nil {
					t.Error("verified using display data")
				}
			case "dashboard":
				a, _ := collectNowAPIStatus(ctx, cfg, NowOptions{VerifyAuth: true}, authn.ManagerOptions{})
				if a.Status != "unauthorized" {
					t.Errorf("auth=%s", a.Status)
				}
			case "candidate":
				if _, err := authn.NewAPI(server.URL, nil).Validate(ctx, authn.Session{AccessToken: "fixture"}); err == nil {
					t.Error("accepted a rejected candidate")
				}
			}
			if calls.Load() != 2 {
				t.Error("verification skipped the server")
			}
		})
	}
}
