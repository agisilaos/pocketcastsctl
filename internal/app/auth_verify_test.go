package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"pocketcastsctl/internal/config"
	"pocketcastsctl/internal/upnextretry"
)

func missingCredentialConfig(t *testing.T) config.Config {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Error("missing credentials must prevent an API request")
		w.WriteHeader(http.StatusUnauthorized)
	}))
	t.Cleanup(server.Close)
	return config.Config{APIBaseURL: server.URL}
}

func TestVerifyAuthMissingHeader(t *testing.T) {
	err := (Runtime{}).VerifyAuth(context.Background(), missingCredentialConfig(t))
	if KindOf(err) != KindUnauthorized {
		t.Fatalf("kind = %q, want %q", KindOf(err), KindUnauthorized)
	}
}

func upNextResponseConfig(t *testing.T, status int, body string) config.Config {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return config.Config{
		APIBaseURL: srv.URL,
		APIHeaders: map[string]string{"Authorization": "Bearer token"},
	}
}

func TestVerifyAuthResponse(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		want   ErrorKind
	}{
		{"ready", http.StatusOK, `{"up_next":{"episodes":[{"uuid":"94c87775-4f63-42db-9684-e3b1b5fbac08","title":"Ep"}]}}`, ""},
		{"empty", http.StatusOK, `{"episodes":[]}`, ""},
		{"unknown shape", http.StatusOK, `{"unexpected":[]}`, ""},
		{"invalid JSON", http.StatusOK, "not JSON", ""},
		{"unauthorized", http.StatusUnauthorized, "unauthorized", KindUnauthorized},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := upNextResponseConfig(t, tc.status, tc.body)
			err := (Runtime{}).VerifyAuth(context.Background(), cfg)
			if KindOf(err) != tc.want || (err == nil) != (tc.want == "") {
				t.Fatalf("kind = %q, want %q (err=%v)", KindOf(err), tc.want, err)
			}
		})
	}
}

func TestVerifyAuthTransient(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		// Put the retry beyond the verification deadline so we classify the first 500.
		w.Header().Set("Retry-After", "60")
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("boom"))
	}))
	defer srv.Close()

	cfg := config.Config{
		APIBaseURL: srv.URL,
		APIHeaders: map[string]string{"Authorization": "Bearer token"},
	}
	err := (Runtime{}).VerifyAuth(context.Background(), cfg)
	if got := calls.Load(); got != 1 {
		t.Fatalf("verification made %d requests, want 1", got)
	}
	if status := upnextretry.Status(err); status != http.StatusInternalServerError {
		t.Fatalf("HTTP status = %d, want 500 (err=%v)", status, err)
	}
	if KindOf(err) != KindTransient {
		t.Fatalf("kind = %q, want %q (err=%v)", KindOf(err), KindTransient, err)
	}
}
