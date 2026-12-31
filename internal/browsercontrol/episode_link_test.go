package browsercontrol

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"pocketcastsctl/internal/pocketcasts"
)

type shareReply func(*http.Request) (*http.Response, error)

func (f shareReply) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func redirect(page string) *http.Response {
	return &http.Response{StatusCode: http.StatusFound, Header: http.Header{"Location": {page}}, Body: http.NoBody}
}

func TestResolveEpisodePage(t *testing.T) {
	const id = "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
	const show = "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb"
	const page = "https://pocketcasts.com/podcast/a-show/" + show + "/the-episode/" + id
	ep := pocketcasts.UpNextEpisode{UUID: id, Podcast: show}
	for _, tc := range []struct {
		name, location string
		status         int
		ok             bool
	}{
		{"public", page, 302, true},
		{"not found", page, 404, false},
		{"no redirect", page, 200, false},
		{"missing", "", 302, false},
		{"wrong podcast", strings.Replace(page, show, id, 1), 302, false},
		{"wrong episode", strings.Replace(page, id, show, 1), 302, false},
		{"other host", strings.Replace(page, ".com/", ".com.example.org/", 1), 302, false},
		{"insecure", strings.Replace(page, "https", "http", 1), 302, false},
		{"bare", "https://pocketcasts.com/episode/" + id, 302, false},
		{"query", page + "?unexpected", 302, false},
		{"traversal", strings.Replace(page, "a-show", "..", 1), 302, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			got, err := resolveEpisodePage(t.Context(), ep, shareReply(func(r *http.Request) (*http.Response, error) {
				calls++
				if r.Method != "HEAD" || r.URL.String() != "https://pca.st/episode/"+id || len(r.Header) != 0 {
					t.Fatal("expected anonymous share request")
				}
				if _, ok := r.Context().Deadline(); !ok {
					t.Fatal("missing deadline")
				}
				resp := redirect(tc.location)
				resp.StatusCode = tc.status
				return resp, nil
			}))
			if calls != 1 || (err == nil) != tc.ok || (tc.ok && got != page) || (!tc.ok && got != "") {
				t.Fatalf("calls=%d got %q err %v", calls, got, err)
			}
		})
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := resolveEpisodePage(ctx, ep, shareReply(func(r *http.Request) (*http.Response, error) { return nil, r.Context().Err() })); err == nil {
		t.Fatal("ignored cancellation")
	}
}
