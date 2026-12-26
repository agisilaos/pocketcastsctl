package retryafter

import (
	"errors"
	"net/http"
	"testing"
	"testing/synctest"
	"time"
)

func TestServerClockAndBudget(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		now := time.Now().UTC()
		for _, tc := range []struct {
			name               string
			skew, wait, budget int
			want               time.Duration
			ok                 bool
		}{
			{"local clock ahead", -60, 3, 10, 3 * time.Second, true},
			{"local clock behind", 60, 3, 10, 0, false},
			{"at deadline", -60, 10, 10, 0, false},
			{"past", 0, -1, 10, 200 * time.Millisecond, true},
		} {
			server := now.Add(time.Duration(tc.skew) * time.Second)
			header := make(http.Header)
			header.Set("Date", server.Format(http.TimeFormat))
			header.Set("Retry-After", server.Add(time.Duration(tc.wait)*time.Second).Format(http.TimeFormat))
			original := errors.New("rate limited")
			wrapped := Wrap(original, header)
			delay, ok := Delay(wrapped, 200*time.Millisecond, now.Add(time.Duration(tc.budget)*time.Second))
			if delay != tc.want || ok != tc.ok || !errors.Is(wrapped, original) || wrapped.Error() != original.Error() {
				t.Errorf("%s: delay=%v ok=%t error=%v", tc.name, delay, ok, wrapped)
			}
		}
	})
}

func TestPreserveRetryDecision(t *testing.T) {
	for _, tc := range []struct {
		name   string
		values []string
		want   time.Duration
		retry  bool
	}{
		{"absent", nil, time.Second, true},
		{"zero", []string{"0"}, time.Second, true},
		{"server delay", []string{"3"}, 3 * time.Second, true},
		{"ambiguous", []string{"0", "3"}, 0, false},
		{"invalid", []string{"-1"}, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			header := http.Header{}
			for _, value := range tc.values {
				header.Add("Retry-After", value)
			}
			original := Wrap(errors.New("original"), header)
			cause := errors.New("replacement")
			preserved := Preserve(original, cause)
			delay, ok := Delay(preserved, time.Second, time.Time{})
			if !errors.Is(preserved, cause) || delay != tc.want || ok != tc.retry {
				t.Fatalf("error=%v delay=%v retry=%t", preserved, delay, ok)
			}
		})
	}
}
