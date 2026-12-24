package authn

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// A fresh shell simulates security -i. Never point the production store at
// a configurable helper or put real credentials in these scripts.
func TestKeychainReadProtocol(t *testing.T) {
	const access = `printf 'password: "pocketcastsctl-base64-v1:YWNjZXNz"\n' >&2
`
	const refresh = `printf 'password: "pocketcastsctl-base64-v1:cmVmcmVzaA=="\n' >&2
`
	const missing = `printf 'security: item not found\nfind-generic-password: returned -25300\n' >&2
exit 44
`
	const denied = `printf 'security: sensitive-diagnostic\nfind-generic-password: returned -25293\n' >&2
exit 51
`
	const readAccess = `read -r line && [ "$line" = "find-generic-password -s pocketcastsctl.api-session.v1.access -a $1 -g" ] || exit 3
`
	const readRefresh = `read -r line && [ "$line" = "find-generic-password -s pocketcastsctl.api-session.v1.refresh -a $1 -g" ] || exit 4
`
	pair := access + readRefresh + refresh
	for _, tc := range []struct {
		name, reply string
		want        Credentials
		missing     bool
	}{
		{"both", pair, Credentials{"access", "refresh"}, false},
		{"access only", access + readRefresh + missing, Credentials{"access", ""}, false},
		{"missing access", missing, Credentials{}, true},
		{"denied access", denied, Credentials{}, false},
		{"denied refresh", access + readRefresh + denied, Credentials{}, false},
		{"empty refresh", access + readRefresh + `printf 'password: "pocketcastsctl-base64-v1:"\n' >&2`, Credentials{}, false},
		{"blank refresh", access + readRefresh + `printf 'password: "pocketcastsctl-base64-v1:IA=="\n' >&2`, Credentials{}, false},
		{"control in access", strings.Replace(pair, "YWNjZXNz", "YQpi", 1), Credentials{}, false},
		{"bad status", pair + "exit 1", Credentials{}, false},
		{"extra reply", pair + refresh, Credentials{}, false},
		{"truncated", access + readRefresh, Credentials{}, false},
		{"malformed", access + readRefresh + `printf 'password: "pocketcastsctl-base64-v1:!sensitive-diagnostic!"\n' >&2`, Credentials{}, false},
		{"ambiguous absence", access + readRefresh + `printf 'security: item not found\n' >&2; exit 44`, Credentials{}, false},
		{"unsupported", `printf 'password: "sensitive-diagnostic"\n' >&2`, Credentials{}, false},
		{"oversize", `printf '%09000d\n' 0 >&2`, Credentials{}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			key := strings.Repeat("a", 64)
			cmd := exec.CommandContext(ctx, "/bin/sh", "-c", readAccess+tc.reply, "test", key)
			got, err := readKeychainPair(ctx, key, cmd)
			if ctx.Err() != nil || got != tc.want || (err == nil) != (tc.want.AccessToken != "") || errors.Is(err, ErrSessionNotFound) != tc.missing {
				t.Fatal("unexpected credential result or error category")
			}
			if err != nil && strings.Contains(err.Error(), "sensitive-diagnostic") {
				t.Fatal("leaked helper output")
			}
		})
	}
}

func TestKeychainPromptDeadline(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", "read -r line; exec /bin/sleep 10")
	start := time.Now()
	got, err := readKeychainPair(ctx, strings.Repeat("b", 64), cmd)
	if !errors.Is(err, context.DeadlineExceeded) || got != (Credentials{}) || time.Since(start) > 3*time.Second {
		t.Fatal("blocked helper did not respect deadline")
	}
}
