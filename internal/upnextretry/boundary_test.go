package upnextretry

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"pocketcastsctl/internal/pocketcasts"
	"pocketcastsctl/internal/testenv"
)

func TestMain(m *testing.M) { testenv.RunWithPrivateCache(m) }

func TestNoRedirectedQueuePOST(t *testing.T) {
	for _, op := range []string{"list", "add", "remove"} {
		t.Run(op, func(t *testing.T) {
			var requests, mutations atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Query().Get("secret") != "" {
					mutations.Add(1)
					w.WriteHeader(503)
					return
				}
				requests.Add(1)
				http.Redirect(w, r, "/up_next/remove?secret=hidden", http.StatusTemporaryRedirect)
			}))
			defer server.Close()
			client := pocketcasts.New(pocketcasts.Options{BaseURL: server.URL, HTTP: server.Client()})
			var err error
			switch op {
			case "list":
				_, _, err = fetch(context.Background(), client, "0", 3, time.Millisecond)
			case "add":
				_, err = client.UpNextPlayNext(context.Background(), pocketcasts.UpNextEpisode{}, "0")
			case "remove":
				_, err = client.UpNextRemove(context.Background(), []string{"fixture"}, "0")
			}
			if err == nil || strings.Contains(err.Error(), "hidden") || requests.Load() != 1 || mutations.Load() != 0 || server.Client().CheckRedirect != nil {
				t.Fatalf("requests=%d redirected writes=%d error=%v", requests.Load(), mutations.Load(), err)
			}
		})
	}
}

type tokens struct {
	refreshes int
	failure   error
}

func (*tokens) AccessToken(context.Context) (string, error) { return "original", nil }
func (s *tokens) ForceRefresh(context.Context) (string, error) {
	s.refreshes++
	return "new", s.failure
}

func TestRefreshIsNotAListRetry(t *testing.T) {
	for _, tc := range []struct {
		name                string
		failure             error
		hint                string
		requests, refreshes int
	}{
		{"failed refresh", pocketcasts.NewHTTPError(503, ""), "", 1, 1},
		{"delayed unauthorized", nil, "120", 1, 0},
		{"failed replay", nil, "", 2, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := &tokens{failure: tc.failure}
			n := 0
			rt := transport(func(r *http.Request) (*http.Response, error) {
				n++
				if r.Header.Get("Authorization") == "Bearer new" {
					return response(503, ""), nil
				}
				res := response(401, "")
				if tc.hint != "" {
					res.Header.Set("Retry-After", tc.hint)
				}
				return res, nil
			})
			client := pocketcasts.New(pocketcasts.Options{TokenSource: source, HTTP: &http.Client{Transport: rt}})
			_, attempts, err := fetch(context.Background(), client, "0", 3, time.Millisecond)
			if err == nil || n != tc.requests || attempts != 1 || source.refreshes != tc.refreshes || (tc.failure != nil && !errors.Is(err, tc.failure)) {
				t.Fatalf("requests=%d attempts=%d refreshes=%d err=%v", n, attempts, source.refreshes, err)
			}
		})
	}
}

func TestNoTransportReplayOfMutation(t *testing.T) {
	for _, code := range []int{0, 429, 503} {
		calls := 0
		rt := transport(func(r *http.Request) (*http.Response, error) {
			calls++
			if r.GetBody != nil {
				t.Error("transport can replay mutation body")
			}
			if code == 0 {
				return nil, io.EOF
			}
			return response(code, "timeout"), nil
		})
		client := pocketcasts.New(pocketcasts.Options{HTTP: &http.Client{Transport: rt}, Headers: map[string]string{"Idempotency-Key": "fixture"}})
		_, err := client.UpNextRemove(context.Background(), []string{"fixture"}, "0")
		if err == nil || calls != 1 {
			t.Fatalf("calls=%d err=%v", calls, err)
		}
	}
}
