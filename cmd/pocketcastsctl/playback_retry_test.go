package main

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"testing/synctest"
	"time"

	"pocketcastsctl/internal/browsercontrol"
)

type playbackMiss bool

func (m playbackMiss) Error() string        { return "missing control" }
func (m playbackMiss) ControlMissing() bool { return bool(m) }

func TestPlaybackStartDecisions(t *testing.T) {
	permission := errors.New("Apple Events denied")
	verification := &browsercontrol.ActionNotAppliedError{Application: "Dia", Label: "Play", State: browsercontrol.PlaybackStatePaused}
	for _, tc := range []struct {
		name     string
		first    error
		attempts int
	}{
		{"success", nil, 1},
		{"confirmed miss", playbackMiss(true), 2},
		{"wrapped miss", fmt.Errorf("Play: %w", playbackMiss(true)), 2},
		{"ambiguous reply", playbackMiss(false), 1},
		{"permission denied", permission, 1},
		{"timeout after dispatch", context.DeadlineExceeded, 1},
		{"failed verification", verification, 1},
		{"miss text alone", errors.New("missing control"), 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				start := time.Now()
				calls := 0
				err := retryPlaybackStart(context.Background(), func(context.Context) error {
					calls++
					if calls == 1 {
						return tc.first
					}
					return nil
				})
				want := tc.first
				if tc.attempts == 2 {
					want = nil
				}
				if calls != tc.attempts || err != want || time.Since(start) != 0 {
					t.Fatalf("calls=%d err=%v elapsed=%s", calls, err, time.Since(start))
				}
			})
		})
	}
}

func TestPlaybackStartBackoff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		// First retry is immediate. Poll every 10 ms until 300 ms, then double up to 300 ms.
		want := []int{0, 0}
		for ms := 10; ms <= 300; ms += 10 {
			want = append(want, ms)
		}
		want = append(want, 320, 360, 440, 600, 900, 1200)
		calls := 0
		err := retryPlaybackStart(context.Background(), func(context.Context) error {
			if calls >= len(want) {
				t.Fatal("extra Play attempt")
			}
			if elapsed := time.Since(start); elapsed != time.Duration(want[calls])*time.Millisecond {
				t.Fatalf("attempt %d at %s, want %dms", calls+1, elapsed, want[calls])
			}
			calls++
			if calls == len(want) {
				return nil
			}
			return playbackMiss(true)
		})
		if err != nil || calls != len(want) {
			t.Fatalf("calls=%d err=%v", calls, err)
		}
	})
}

func TestPlaybackStartCancellation(t *testing.T) {
	for _, tc := range []struct {
		name     string
		after    time.Duration
		attempts int
	}{
		{"before start", 0, 0},
		{"during backoff", 5 * time.Millisecond, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				if tc.after == 0 {
					cancel()
				} else {
					time.AfterFunc(tc.after, cancel)
				}
				start := time.Now()
				calls := 0
				err := retryPlaybackStart(ctx, func(context.Context) error { calls++; return playbackMiss(true) })
				if !errors.Is(err, context.Canceled) || calls != tc.attempts || time.Since(start) != tc.after {
					t.Fatalf("calls=%d err=%v elapsed=%s", calls, err, time.Since(start))
				}
			})
		})
	}
}

func TestPlaybackStartDeadline(t *testing.T) {
	for _, tc := range []struct {
		name         string
		parent, want time.Duration
	}{
		{"parent", 15 * time.Millisecond, 15 * time.Millisecond},
		{"startup", time.Minute, 10 * time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				start := time.Now()
				ctx, cancel := context.WithTimeout(context.Background(), tc.parent)
				defer cancel()
				calls := 0
				err := retryPlaybackStart(ctx, func(attempt context.Context) error {
					calls++
					deadline, ok := attempt.Deadline()
					if !ok || !deadline.Equal(start.Add(tc.want)) || time.Since(start) >= tc.want {
						t.Fatalf("attempt %d at %s with deadline %s", calls, time.Since(start), deadline.Sub(start))
					}
					return playbackMiss(true)
				})
				if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) != tc.want || calls < 3 {
					t.Fatalf("calls=%d err=%v elapsed=%s", calls, err, time.Since(start))
				}
			})
		})
	}
}

func TestPlaybackStartCancellationBeforeImmediateRetry(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls := 0
	err := retryPlaybackStart(ctx, func(context.Context) error {
		calls++
		cancel()
		return playbackMiss(true)
	})
	if calls != 1 || !errors.Is(err, context.Canceled) {
		t.Fatalf("calls=%d err=%v", calls, err)
	}
}
