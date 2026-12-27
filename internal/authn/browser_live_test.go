package authn

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

var liveBrowserHome = os.Getenv("HOME")

// Use the original browser profile only for cookie discovery. Restore the
// test home before verification can invalidate display caches.
func liveBrowserCandidates(t *testing.T, ctx context.Context, browser string) ([]BrowserCandidate, []string, error) {
	defer t.Setenv("HOME", os.Getenv("HOME"))
	t.Setenv("HOME", liveBrowserHome)
	return BrowserCandidates(ctx, NewSweetCookieReader(), browser, "", time.Now())
}

// TestLiveBrowserSession is an opt-in, non-persisting smoke test. It decrypts
// only Pocket Casts' auth cookie, validates it, and never prints token material.
//
// Run once per supported browser before merge:
//
//	POCKETCASTS_LIVE_BROWSER=dia go test ./internal/authn -run TestLiveBrowserSession -count=1
func TestLiveBrowserSession(t *testing.T) {
	browser := strings.ToLower(strings.TrimSpace(os.Getenv("POCKETCASTS_LIVE_BROWSER")))
	if browser == "" {
		t.Skip("set POCKETCASTS_LIVE_BROWSER to chrome, dia, or safari")
	}
	if !SupportedBrowser(browser) {
		t.Fatalf("unsupported live browser %q", browser)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	candidates, warnings, err := liveBrowserCandidates(t, ctx, browser)
	if err != nil {
		t.Fatalf("read %s Pocket Casts session: %v", browser, err)
	}
	if len(candidates) == 0 {
		for _, warning := range warnings {
			t.Logf("browser warning: %s", redactLivePath(warning))
		}
		t.Fatalf("no decodable Pocket Casts session found in %s (%d warning(s))", browser, len(warnings))
	}
	valid, rejected := ValidBrowserCandidates(ctx, NewAPI("", nil), candidates)
	if len(valid) == 0 {
		t.Fatalf("no valid Pocket Casts session found in %s (%d candidate(s), %d rejected)", browser, len(candidates), len(rejected))
	}
}

// This opt-in probe expects a client error for deliberately malformed JSON.
// The response cannot establish whether authorization ran before parsing.
func TestLiveWebPlayerScopeMatrix(t *testing.T) {
	browser := strings.ToLower(strings.TrimSpace(os.Getenv("POCKETCASTS_SCOPE_LIVE_BROWSER")))
	if browser == "" {
		t.Skip("set POCKETCASTS_SCOPE_LIVE_BROWSER to a signed-in browser")
	}
	if !SupportedBrowser(browser) {
		t.Fatalf("unsupported live browser %q", browser)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	candidates, _, err := liveBrowserCandidates(t, ctx, browser)
	if err != nil || len(candidates) == 0 {
		t.Fatalf("read %s Pocket Casts session: candidates=%d error=%v", browser, len(candidates), err)
	}
	valid, _ := ValidBrowserCandidates(ctx, NewAPI("", nil), candidates)
	if len(valid) == 0 {
		t.Fatalf("no valid Pocket Casts session found in %s", browser)
	}

	for _, route := range []string{"/up_next/play_next", "/up_next/remove"} {
		t.Run(route, func(t *testing.T) {
			if err := probeAuthenticatedRoute(ctx, "https://api.pocketcasts.com"+route, valid[0].Session.AccessToken); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestRouteProbeStatus(t *testing.T) {
	for _, tc := range []struct {
		status int
		want   string
	}{
		{http.StatusBadRequest, ""},
		{http.StatusUnprocessableEntity, ""},
		{http.StatusUnauthorized, "rejected"},
		{http.StatusForbidden, "rejected"},
		{http.StatusNotFound, "inconclusive"},
		{http.StatusTooManyRequests, "inconclusive"},
		{http.StatusServiceUnavailable, "inconclusive"},
		{http.StatusOK, "inconclusive"},
		{http.StatusFound, "inconclusive"},
	} {
		t.Run(http.StatusText(tc.status), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/" {
					t.Error("followed a redirect instead of checking the original route")
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				if tc.status == http.StatusFound {
					w.Header().Set("Location", "/other")
				}
				w.WriteHeader(tc.status)
			}))
			defer server.Close()
			err := probeAuthenticatedRoute(t.Context(), server.URL, "fixture")
			if tc.want == "" {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("HTTP %d: got %v, want %q", tc.status, err, tc.want)
			}
		})
	}
}

func probeAuthenticatedRoute(ctx context.Context, endpoint, accessToken string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewBufferString("{"))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	client := http.Client{
		Timeout:       15 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	switch resp.StatusCode {
	case http.StatusBadRequest, http.StatusUnprocessableEntity:
		return nil
	case http.StatusUnauthorized, http.StatusForbidden:
		return fmt.Errorf("route probe rejected (HTTP %d)", resp.StatusCode)
	default:
		return fmt.Errorf("route probe inconclusive (HTTP %d)", resp.StatusCode)
	}
}

func redactLivePath(message string) string {
	if liveBrowserHome == "" {
		return message
	}
	return strings.ReplaceAll(message, liveBrowserHome, "~")
}
