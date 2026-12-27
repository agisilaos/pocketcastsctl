//go:build darwin || linux

package pocketcasts

import (
	"context"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"pocketcastsctl/internal/config"
	"pocketcastsctl/internal/upnextcache"
)

func displayContext(t *testing.T) context.Context {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", home)
	t.Setenv("POCKETCASTS_UP_NEXT_CACHE", "1")
	t.Setenv(config.EnvAccessToken, "")
	return upnextcache.ReadOnly(context.Background(), config.Config{}, upnextcache.Dashboard)
}

func TestUpNextOnlyReusesExplicitLists(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		requests   int32
	}{
		{"empty", `{"episodes":[]}`, 1},
		{"nested", `{"up_next":{"episodes":[{"uuid":"a1111111-1111-1111-1111-111111111111","title":"A"},{"uuid":"a1111111-1111-1111-1111-111111111111","title":"A"}]}}`, 1},
		{"metadata only", `{"data":[{"uuid":"a1111111-1111-1111-1111-111111111111","title":"A"}]}`, 2},
		{"malformed", `{"episodes":[{}]}`, 2},
		{"duplicate queue", `{"episodes":[],"episodes":[]}`, 2},
		{"two queues", `{"episodes":[],"up_next":{"episodes":[]}}`, 2},
		{"broken JSON", `{"episodes":`, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := displayContext(t)
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { calls.Add(1); fmt.Fprint(w, tc.body) }))
			defer server.Close()
			client := New(Options{BaseURL: server.URL, TokenSource: &rotatingTokenSource{accessToken: "valid"}})
			for range 2 {
				s, err := client.UpNextList(ctx, "0")
				if err != nil || s.RawResponse() != tc.body {
					t.Fatalf("raw response not preserved: %v", err)
				}
				if tc.name == "nested" && len(s.Episodes) != 2 {
					t.Fatal("lost duplicate")
				}
			}
			if calls.Load() != tc.requests {
				t.Fatalf("got %d requests", calls.Load())
			}
		})
	}
}

func TestUpNextCacheCannotBypassTokenResolutionOrReuseReplay(t *testing.T) {
	ctx := displayContext(t)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("Authorization") != "Bearer fresh-token" {
			w.WriteHeader(401)
			return
		}
		fmt.Fprint(w, `{"episodes":[]}`)
	}))
	defer server.Close()
	source := &rotatingTokenSource{accessToken: "old"}
	client := New(Options{BaseURL: server.URL, TokenSource: source})
	for _, want := range []int32{2, 3, 3} {
		if _, err := client.UpNextList(ctx, "0"); err != nil || calls.Load() != want {
			t.Fatalf("requests=%d want %d err=%v", calls.Load(), want, err)
		}
	}
	source.accessToken = "old"
	if _, err := client.UpNextList(ctx, "0"); err != nil || calls.Load() != 5 {
		t.Fatal("replay saved under rejected credential")
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := client.UpNextList(canceled, "0"); err == nil {
		t.Fatal("ignored cancellation")
	}
}

func TestClientCookieJarAlwaysFetches(t *testing.T) {
	ctx := displayContext(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie("account")
		if err != nil {
			t.Error(err)
			return
		}
		fmt.Fprintf(w, `{"episodes":[{"uuid":"11111111-1111-4111-8111-111111111111","title":"%s"}]}`, cookie.Value)
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	jar, _ := cookiejar.New(nil)
	c := New(Options{BaseURL: srv.URL, HTTP: &http.Client{Jar: jar}, TokenSource: &rotatingTokenSource{accessToken: "shared"}})
	for _, account := range []string{"alice", "bob"} {
		jar.SetCookies(u, []*http.Cookie{{Name: "account", Value: account}})
		s, err := c.UpNextList(ctx, "0")
		if err != nil || len(s.Episodes) != 1 || s.Episodes[0].Title != account {
			t.Fatal("reused another cookie session")
		}
	}
}

func TestUpNextListingReusesFillValidation(t *testing.T) {
	ctx := displayContext(t)
	// Use the alias so the cache fill validates membership before the first listing.
	const row = `{"episode_uuid":"a1111111-1111-1111-1111-111111111111","title":"A"}`
	body := `{"episodes":[` + strings.Repeat(row+",", 44) + row + `]}`
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		fmt.Fprint(w, body)
	}))
	defer server.Close()
	client := New(Options{BaseURL: server.URL, TokenSource: &rotatingTokenSource{accessToken: "valid"}})
	s, err := client.UpNextList(ctx, "0")
	if err != nil || len(s.Episodes) != 45 {
		t.Fatalf("first read: %d episodes, %v", len(s.Episodes), err)
	}
	// The cache fill has already validated this response. Listing it should
	// not allocate another JSON tree.
	allocs := testing.AllocsPerRun(5, func() {
		if err := s.RequireCompleteQueue(); err != nil {
			t.Fatal(err)
		}
	})
	if _, err := client.UpNextList(ctx, "0"); err != nil || calls.Load() != 1 {
		t.Fatalf("cache hit: requests=%d err=%v", calls.Load(), err)
	}
	t.Logf("validation after fill: %.0f allocations", allocs)
	if allocs > 1 {
		t.Fatalf("listing rebuilt the queue after cache fill: %.0f allocations", allocs)
	}
}

func TestFillValidationIsBoundToQueueMembership(t *testing.T) {
	ctx := displayContext(t)
	const body = `{"episodes":[{"episode_uuid":"a1111111-1111-1111-1111-111111111111","title":"A"},{"episode_uuid":"b2222222-2222-2222-2222-222222222222","title":"B"}]}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, body)
	}))
	defer server.Close()
	client := New(Options{BaseURL: server.URL, TokenSource: &rotatingTokenSource{accessToken: "valid"}})
	s, err := client.UpNextList(ctx, "0")
	if err != nil || len(s.Episodes) != 2 || s.RequireCompleteQueue() != nil {
		t.Fatalf("initial listing: %v, %v", err, s.ParseError)
	}
	if s.validated == nil {
		t.Fatal("cache fill did not retain validated membership")
	}
	changed := s
	changed.Episodes = changed.Episodes[:1]
	if changed.RequireCompleteQueue() == nil {
		t.Error("shortened queue inherited validation")
	}
	changed = s
	changed.Episodes = []UpNextEpisode{s.Episodes[1], s.Episodes[0]}
	if changed.RequireCompleteQueue() == nil {
		t.Error("reordered queue inherited validation")
	}
	changed = s
	changed.ParseError = ErrIncompleteQueue
	if changed.RequireCompleteQueue() == nil {
		t.Error("parse failure inherited validation")
	}
	s.Episodes[0].UUID = s.Episodes[1].UUID
	if s.RequireCompleteQueue() == nil {
		t.Error("changed identity inherited validation")
	}
}

type podcastAccountTransport string

func (account podcastAccountTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	out := req.Clone(req.Context())
	out.AddCookie(&http.Cookie{Name: "account", Value: string(account)})
	return http.DefaultTransport.RoundTrip(out)
}

func TestPodcastNamesBypassMutableAccountHeaders(t *testing.T) {
	const show = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	const episode = "11111111-1111-4111-8111-111111111111"
	for _, mode := range []string{"jar", "custom transport"} {
		t.Run(mode, func(t *testing.T) {
			ctx := displayContext(t)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				cookie, err := r.Cookie("account")
				if err != nil {
					t.Error(err)
					return
				}
				// EpisodesResponse with uuid (1), podcast_uuid (11), podcast_title (12).
				fmt.Fprintf(w, "\x12\x52\x0a\x24%s\x5a\x24%s\x62\x04%s", episode, show, cookie.Value)
			}))
			defer server.Close()
			hc := &http.Client{}
			if mode == "jar" {
				hc.Jar, _ = cookiejar.New(nil)
			}
			client := New(Options{BaseURL: server.URL, HTTP: hc, Headers: map[string]string{"Authorization": "Bearer shared"}})
			u, _ := url.Parse(server.URL)
			for _, account := range []string{"Anna", "Beth"} {
				if hc.Jar != nil {
					hc.Jar.SetCookies(u, []*http.Cookie{{Name: "account", Value: account}})
				} else {
					hc.Transport = podcastAccountTransport(account)
				}
				got := client.PodcastNames(ctx, []UpNextEpisode{{Podcast: show, UUID: episode}})
				if got[show] != account {
					t.Fatalf("got %q for %s", got[show], account)
				}
			}
		})
	}
}
