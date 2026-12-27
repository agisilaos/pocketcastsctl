package authn

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"pocketcastsctl/internal/authutil"
)

func TestAPIVerifyDoesNotDependOnQueueParsing(t *testing.T) {
	for _, raw := range []string{`{"episodes":[]}`, `{"unexpected":[]}`, `not JSON`} {
		t.Run(raw, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/up_next/list" || r.Header.Get("Authorization") != "Bearer candidate-token" {
					t.Errorf("unexpected verification request: %s", r.URL.Path)
				}
				_, _ = w.Write([]byte(raw))
			}))
			defer srv.Close()
			api := NewAPI(srv.URL, srv.Client())
			if err := api.Verify(context.Background(), Session{AccessToken: "candidate-token"}); err != nil {
				t.Fatalf("successful API request failed auth verification: %v", err)
			}
		})
	}
}

func TestCandidateHonorsRetryAfterOnUnauthorized(t *testing.T) {
	for _, hint := range []string{"30", "0", "invalid"} {
		t.Run(hint, func(t *testing.T) {
			var checks, exchanges atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/up_next/list":
					checks.Add(1)
					w.Header().Set("Retry-After", hint)
					http.Error(w, "private diagnostic", http.StatusUnauthorized)
				case "/user/token":
					exchanges.Add(1)
					http.Error(w, "unexpected refresh", http.StatusBadRequest)
				default:
					t.Errorf("unexpected request %s", r.URL.Path)
				}
			}))
			defer srv.Close()
			_, err := NewAPI(srv.URL, srv.Client()).Validate(t.Context(), Session{AccessToken: "candidate", RefreshToken: "refresh"})
			if checks.Load() != 1 || exchanges.Load() != 0 || !authutil.IsUnauthorizedError(err) || strings.Contains(err.Error(), "private diagnostic") {
				t.Fatalf("checks=%d exchanges=%d error=%v, want one sanitized rejection without refresh", checks.Load(), exchanges.Load(), err)
			}
		})
	}
}
