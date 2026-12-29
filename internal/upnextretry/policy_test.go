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

func TestBeginPreservesCallerBudget(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		parent, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		for _, policy := range []Policy{{}, Queue()} {
			ctx, release := policy.Begin(parent)
			deadline, ok := ctx.Deadline()
			release()
			if !ok || time.Until(deadline) != time.Second || parent.Err() != nil {
				t.Fatalf("deadline=%v parent error=%v", deadline, parent.Err())
			}
		}
	})
}

func TestReadAfterPreliminaryWork(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		policy := Verification()
		ctx, cancel := policy.Begin(t.Context())
		defer cancel()
		time.Sleep(policy.Timeout - time.Second)
		calls := 0
		client := pocketcasts.New(pocketcasts.Options{HTTP: &http.Client{Transport: transport(func(*http.Request) (*http.Response, error) {
			calls++
			return response(429, "busy", "2"), nil
		})}})
		_, attempts, err := policy.Fetch(ctx, client, "0")
		if Status(err) != 429 || attempts != 1 || calls != 1 || ctx.Err() != nil {
			t.Fatalf("spent the budget again: attempts=%d calls=%d err=%v", attempts, calls, err)
		}
	})
}
