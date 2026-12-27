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
			if err := api.verify(context.Background(), Session{AccessToken: "candidate-token"}); err != nil {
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

func TestAuthResponseTrailers(t *testing.T) {
	for _, tc := range []struct {
		name    string
		status  int
		trailer string
		reject  bool
	}{
		{"partial", http.StatusOK, "Content-Range", true},
		{"other", http.StatusOK, "X-Trace", false},
		{"created", http.StatusCreated, "X-Trace", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Trailer", tc.trailer)
				w.WriteHeader(tc.status)
				switch r.URL.Path {
				case "/user/login_pocket_casts", "/user/token":
					_, _ = w.Write([]byte(`{"accessToken":"fixture"}`))
				case "/up_next/list":
					_, _ = w.Write([]byte(`{"episodes":[]}`))
				default:
					t.Errorf("unexpected request %s", r.URL.Path)
				}
				// net/http omits Content-Range from ordinary declared trailers.
				w.Header().Set(http.TrailerPrefix+tc.trailer, "bytes 0-19/100")
			}))
			defer srv.Close()
			api := NewAPI(srv.URL, srv.Client())
			login, loginErr := api.Login(t.Context(), "test@example.com", "fixture")
			refresh, refreshErr := api.refresh(t.Context(), Session{RefreshToken: "fixture"})
			candidate, candidateErr := api.Validate(t.Context(), Session{AccessToken: "fixture"})
			for _, result := range []struct {
				name    string
				session Session
				err     error
			}{{"login", login, loginErr}, {"refresh", refresh, refreshErr}, {"validate", candidate, candidateErr}} {
				if (result.err != nil) != tc.reject || (result.session.AccessToken == "") != tc.reject {
					t.Errorf("%s: error %v, token present %t, want rejection %t", result.name, result.err, result.session.AccessToken != "", tc.reject)
				}
			}
		})
	}
}
