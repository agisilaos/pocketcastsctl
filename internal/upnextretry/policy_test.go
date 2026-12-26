package upnextretry

import (
	"context"
	"net/http"
	"testing"
	"testing/synctest"
	"time"

	"pocketcastsctl/internal/pocketcasts"
)

func TestReadBudgetsByOperation(t *testing.T) {
	for _, tc := range []struct {
		name     string
		policy   Policy
		timeout  time.Duration
		attempts int
		elapsed  time.Duration
	}{
		{"queue", Queue(), 15 * time.Second, 3, 600 * time.Millisecond},
		{"local", LocalPlayback(), 20 * time.Second, 1, 0},
		{"dashboard", Dashboard(), 6 * time.Second, 1, 0},
		{"verified dashboard", VerifiedDashboard(), 6 * time.Second, 2, 150 * time.Millisecond},
		{"verification", Verification(), 8 * time.Second, 3, 600 * time.Millisecond},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				start := time.Now()
				calls := 0
				client := pocketcasts.New(pocketcasts.Options{HTTP: &http.Client{Transport: transport(func(req *http.Request) (*http.Response, error) {
					calls++
					if end, ok := req.Context().Deadline(); !ok || !end.Equal(start.Add(tc.timeout)) {
						t.Errorf("attempt %d deadline = %v, want %v", calls, end, start.Add(tc.timeout))
					}
					return response(503, "busy"), nil
				})}})
				_, attempts, err := tc.policy.Fetch(context.Background(), client, "0")
				if Status(err) != 503 || attempts != tc.attempts || calls != attempts || time.Since(start) != tc.elapsed {
					t.Errorf("read budget: %d calls, %d attempts, %v elapsed, err=%v", calls, attempts, time.Since(start), err)
				}
			})
		})
	}
}
