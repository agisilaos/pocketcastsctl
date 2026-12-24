package authn

import (
	"context"
	"encoding/base64"
	"os"
	"strings"
	"testing"
	"time"

	"pocketcastsctl/internal/config"
)

func BenchmarkSessionResolution(b *testing.B) {
	jwt := "x." + base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"account","email":"example@example.invalid","exp":4102444800}`)) + ".x"
	for _, tc := range []struct{ name, env, access string }{
		{"savedJWT", "", jwt}, {"savedOpaque", "", "opaque"}, {"environment", jwt, "unused"},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.Setenv(config.EnvAccessToken, tc.env)
			cfg := config.Default()
			cfg.Auth.SessionKey = strings.Repeat("a", 64)
			store := newMemoryStore()
			store.credentials[cfg.Auth.SessionKey] = Credentials{AccessToken: tc.access, RefreshToken: "fixture"}
			ctx := context.Background()
			want := tc.access
			if tc.env != "" {
				want = tc.env
			}
			b.ReportAllocs()
			for b.Loop() {
				m := NewManager(cfg, ManagerOptions{Store: store})
				if _, err := m.Snapshot(ctx); err != nil {
					b.Fatal(err)
				}
				if got, err := m.AccessToken(ctx); got != want || err != nil {
					b.Fatal("token resolution failed")
				}
			}
		})
	}
}

func BenchmarkLiveKeychainLoad(b *testing.B) {
	if os.Getenv("POCKETCASTS_KEYCHAIN_LIVE") != "1" {
		b.Skip("requires disposable macOS Keychain items")
	}
	for _, refresh := range []string{"", "fixture-refresh"} {
		name := "access"
		if refresh != "" {
			name = "pair"
		}
		b.Run(name, func(b *testing.B) {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			key := sessionKey("https://keychain-benchmark.invalid", Session{AccountID: time.Now().UTC().Format(time.RFC3339Nano), Scope: "test"})
			store := NewKeyringStore()
			want := Credentials{AccessToken: "fixture-access", RefreshToken: refresh}
			b.Cleanup(func() {
				cleanup, done := context.WithTimeout(context.Background(), 10*time.Second)
				defer done()
				if err := store.Delete(cleanup, key); err != nil {
					b.Error(err)
				}
			})
			if err := store.Save(ctx, key, want); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			for b.Loop() {
				if got, err := store.Load(ctx, key); got != want || err != nil {
					b.Fatalf("load mismatch: %v", err)
				}
			}
		})
	}
}
