package pocketcasts

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"pocketcastsctl/internal/retryafter"
	"pocketcastsctl/internal/testenv"
)

func TestMain(m *testing.M) { testenv.RunWithPrivateCache(m) }

type rotatingTokenSource struct {
	accessToken string
	refreshes   int
}

type failingRefreshTokenSource struct{ err error }

func (s failingRefreshTokenSource) AccessToken(context.Context) (string, error) {
	return "stale-token", nil
}

func (s failingRefreshTokenSource) ForceRefresh(context.Context) (string, error) {
	return "", s.err
}

func (s *rotatingTokenSource) AccessToken(context.Context) (string, error) {
	return s.accessToken, nil
}

func (s *rotatingTokenSource) ForceRefresh(context.Context) (string, error) {
	s.refreshes++
	s.accessToken = "fresh-token"
	return s.accessToken, nil
}

func TestNewAppliesDefaultsAndClonesHeaders(t *testing.T) {
	opts := Options{Headers: map[string]string{" Authorization ": "Bearer abc", "": "x"}}
	c := New(opts)
	if len(opts.Headers) != 2 || opts.Headers[" Authorization "] != "Bearer abc" || opts.Headers[""] != "x" {
		t.Fatal("New modified the caller's headers")
	}
	opts.Headers["Authorization"] = "Bearer changed"
	if c.baseURL != "https://api.pocketcasts.com" {
		t.Fatalf("baseURL = %q, want default", c.baseURL)
	}
	if c.http == nil {
		t.Fatalf("http client should not be nil")
	}
	if got := c.headers.Get("Authorization"); got != "Bearer abc" {
		t.Fatalf("Authorization header = %q, want Bearer abc", got)
	}
	if _, ok := c.headers[""]; ok {
		t.Fatalf("expected empty header key to be dropped")
	}
}

func TestUpNextMutationsRequests(t *testing.T) {
	seen := make([]map[string]any, 0, 2)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]any
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Errorf("decode payload: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		seen = append(seen, payload)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	c := New(Options{BaseURL: srv.URL, HTTP: srv.Client()})
	_, err := c.UpNextPlayNext(context.Background(), UpNextEpisode{UUID: "u-1", Title: "Ep"}, "7")
	if err != nil {
		t.Fatalf("UpNextPlayNext error: %v", err)
	}
	_, err = c.UpNextRemove(context.Background(), []string{"u-1", "u-2"}, "8")
	if err != nil {
		t.Fatalf("UpNextRemove error: %v", err)
	}
	if len(seen) != 2 {
		t.Fatalf("seen payload count = %d, want 2", len(seen))
	}
	if got := seen[0]["version"]; got != float64(2) {
		t.Fatalf("play_next version = %v, want 2", got)
	}
	if got := seen[1]["version"]; got != float64(2) {
		t.Fatalf("remove version = %v, want 2", got)
	}
}

func TestClientRefreshesOnceAfterUnauthorizedAndReplaysBody(t *testing.T) {
	var mu sync.Mutex
	var bodies [][]byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read request body: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if len(body) == 0 {
			t.Error("request body was empty")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		mu.Lock()
		bodies = append(bodies, body)
		first := len(bodies) == 1
		mu.Unlock()
		if first {
			if got := r.Header.Get("Authorization"); got != "Bearer stale-token" {
				t.Error("unexpected first Authorization header")
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if got := r.Header.Get("Authorization"); got != "Bearer fresh-token" {
			t.Error("unexpected retry Authorization header")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_, _ = w.Write([]byte(`{"episodes":[]}`))
	}))
	defer server.Close()

	source := &rotatingTokenSource{accessToken: "stale-token"}
	client := New(Options{BaseURL: server.URL, HTTP: server.Client(), TokenSource: source})
	if _, err := client.UpNextList(context.Background(), "0"); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(bodies) != 2 || source.refreshes != 1 {
		t.Fatalf("requests=%d refreshes=%d", len(bodies), source.refreshes)
	}
	if !bytes.Equal(bodies[0], bodies[1]) {
		t.Fatal("request body changed during replay")
	}
}

func TestClientSurfacesRefreshFailureAfterUnauthorized(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()

	refreshErr := errors.New("refresh network unavailable")
	client := New(Options{
		BaseURL:     server.URL,
		HTTP:        server.Client(),
		TokenSource: failingRefreshTokenSource{err: refreshErr},
	})
	_, err := client.UpNextList(context.Background(), "0")
	if !errors.Is(err, refreshErr) {
		t.Fatalf("error=%v, want refresh failure", err)
	}
	var statusErr interface{ HTTPStatusCode() int }
	if errors.As(err, &statusErr) {
		t.Fatalf("refresh failure was incorrectly reported as HTTP %d", statusErr.HTTPStatusCode())
	}
}

func TestUpNextErrorsDoNotEchoServerDiagnostics(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "3")
		http.Error(w, "rejected "+r.Header.Get("Authorization")+"\nextra diagnostic", http.StatusForbidden)
	}))
	defer server.Close()
	client := New(Options{BaseURL: server.URL, HTTP: server.Client(), Headers: map[string]string{"Authorization": "Bearer synthetic-marker"}})
	for _, operation := range []string{"list", "add", "remove"} {
		t.Run(operation, func(t *testing.T) {
			var err error
			switch operation {
			case "list":
				_, err = client.UpNextList(t.Context(), "0")
			case "add":
				_, err = client.UpNextPlayNext(t.Context(), UpNextEpisode{UUID: "fixture"}, "0")
			case "remove":
				_, err = client.UpNextRemove(t.Context(), []string{"fixture"}, "0")
			}
			rejection, ok := errors.AsType[*HTTPError](err)
			if !ok || rejection.Status != http.StatusForbidden {
				t.Fatal("expected a typed HTTP 403")
			}
			if rejection.Message != "" || err.Error() != "http 403: Forbidden" {
				t.Error("server response body exposed in HTTP error")
			}
			if operation == "list" {
				if delay, ok := retryafter.Delay(err, 0, time.Time{}); !ok || delay != 3*time.Second {
					t.Error("lost retry delay")
				}
			}
		})
	}
}

func TestRequestHeaderIsolation(t *testing.T) {
	c := New(Options{Headers: map[string]string{" x-extra ": "alpha", "Accept": "custom", "Origin": "  "}})
	first, err := c.newJSONRequest(t.Context(), "/one", nil)
	if err != nil {
		t.Fatal(err)
	}
	if first.Header.Get("Accept") != "application/json" || first.Header.Get("Content-Type") != "application/json" {
		t.Fatal("missing JSON defaults")
	}
	first.Header["X-Extra"][0] = "changed"
	first.Header.Del("Origin")
	second, err := c.baseRequest(t.Context(), "/two", nil)
	if err != nil {
		t.Fatal(err)
	}
	if second.Header.Get("X-Extra") != "alpha" || second.Header.Get("Accept") != "custom" || second.Header.Get("Origin") != "https://pocketcasts.com" {
		t.Fatal("request mutated header template")
	}
}
