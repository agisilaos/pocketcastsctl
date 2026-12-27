package authn

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// This opt-in test writes only synthetic values and removes both Keychain
// items before returning. It validates the real macOS `security` integration.
func TestLiveKeychainStoreRoundTrip(t *testing.T) {
	if os.Getenv("POCKETCASTS_KEYCHAIN_LIVE") != "1" {
		t.Skip("set POCKETCASTS_KEYCHAIN_LIVE=1 to test macOS Keychain")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	store := KeyringStore{}
	key := Session{AccountID: time.Now().UTC().Format(time.RFC3339Nano), Scope: "test"}.key("https://keychain-live.invalid")
	services := []string{keychainAccessService, keychainRefreshService}
	// Clean up independently of the Delete method under test.
	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		for _, service := range services {
			if err := keychainDelete(cleanupCtx, service, key); err != nil {
				t.Errorf("cleanup %s: %v", service, err)
			}
		}
	})
	testCredentialsRoundTrip(t, ctx, store, key)

	// Exercise long password lines on both reads, close to the write limit.
	want := Credentials{AccessToken: strings.Repeat("a", 2700), RefreshToken: strings.Repeat("r", 2700)}
	if err := store.Save(ctx, key, want); err != nil {
		t.Fatal(err)
	}
	got, err := store.Load(ctx, key)
	if err != nil {
		t.Fatal(err)
	}
	if got.AccessToken != want.AccessToken || got.RefreshToken != want.RefreshToken {
		t.Fatal("Keychain round trip changed synthetic token values")
	}
	for _, bad := range []Credentials{{"broken\naccess", "new"}, {"new", "broken\x00refresh"}} {
		if err := store.Save(ctx, key, bad); err == nil {
			t.Fatal("persisted an unreadable credential")
		}
		if got, err := store.Load(ctx, key); err != nil || got != want {
			t.Fatal("malformed input changed credentials")
		}
	}
	// Oversized values fail before invoking security. A refresh-write failure
	// preserves both old items; an access-write failure retains the rotated
	// refresh token alongside the old access token for the next process.
	if err := store.Save(ctx, key, Credentials{AccessToken: "new-access", RefreshToken: strings.Repeat("x", 4096)}); err == nil {
		t.Fatal("oversized refresh token was saved")
	}
	if got, err := store.Load(ctx, key); err != nil || got != want {
		t.Fatal("refresh-write failure changed credentials")
	}
	if err := store.Save(ctx, key, Credentials{AccessToken: strings.Repeat("x", 4096), RefreshToken: "rotated-refresh"}); err == nil {
		t.Fatal("oversized access token was saved")
	}
	if got, err := store.Load(ctx, key); err != nil || got.AccessToken != want.AccessToken || got.RefreshToken != "rotated-refresh" {
		t.Fatal("access-write failure lost rotated refresh token")
	}
	// An orphan refresh item cannot resolve a saved API session.
	if err := keychainDelete(ctx, keychainAccessService, key); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Load(ctx, key); !errors.Is(err, ErrSessionNotFound) {
		t.Fatalf("orphan refresh: %v", err)
	}

	if err := store.Delete(ctx, key); err != nil {
		t.Fatal(err)
	}
	// Load stops at a missing access item, so check both services directly.
	for _, service := range services {
		_, err := exec.CommandContext(ctx, "/usr/bin/security", "find-generic-password", "-s", service, "-a", key).Output()
		if err == nil {
			t.Errorf("%s item still present after Delete", service)
		} else if exit, ok := errors.AsType[*exec.ExitError](err); !ok || exit.ExitCode() != 44 || !keychainItemMissing(exit.Stderr) {
			t.Errorf("checking %s after Delete: %v", service, err)
		}
	}
}
