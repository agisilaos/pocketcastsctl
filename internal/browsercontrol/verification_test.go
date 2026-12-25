package browsercontrol

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

func TestDiaVerificationTiming(t *testing.T) {
	for _, tc := range []struct {
		name          string
		states        []PlaybackState
		early, failed bool
	}{
		{"immediate", []PlaybackState{PlaybackStatePlaying}, true, false},
		{"delayed", []PlaybackState{PlaybackStatePaused, PlaybackStatePlaying}, true, false},
		{"transient loading", []PlaybackState{PlaybackStateLoading, PlaybackStateTransition, PlaybackStatePaused}, false, true},
		{"still loading", []PlaybackState{PlaybackStateLoading}, false, false},
		{"late", []PlaybackState{PlaybackStatePaused, PlaybackStatePaused, PlaybackStatePlaying}, false, false},
		{"unchanged", []PlaybackState{PlaybackStatePaused}, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				start := time.Now()
				reads := 0
				after, err := observePlayback(context.Background(), "Play", PlaybackStatePaused, func(context.Context) (PlaybackSnapshot, error) {
					state := tc.states[min(reads, len(tc.states)-1)]
					reads++
					return PlaybackSnapshot{State: state}, nil
				})
				if err != nil || reads > 3 || playbackActionApplied(ActionPlay, PlaybackStatePaused, after) == tc.failed {
					t.Fatalf("after=%s err=%v reads=%d", after, err, reads)
				}
				if elapsed := time.Since(start); (tc.early && elapsed > 200*time.Millisecond) || (!tc.early && elapsed != 500*time.Millisecond) {
					t.Fatalf("elapsed=%s", elapsed)
				}
			})
		})
	}
}

func TestDiaVerificationCancelAndFailure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
		defer cancel()
		calls := 0
		probeErr := errors.New("status unavailable")
		status := func(context.Context) (PlaybackSnapshot, error) { calls++; return PlaybackSnapshot{}, probeErr }
		if _, err := observePlayback(ctx, "Pause", PlaybackStatePlaying, status); !errors.Is(err, context.DeadlineExceeded) || calls != 1 {
			t.Fatalf("err=%v calls=%d", err, calls)
		}
		start := time.Now()
		if _, err := observePlayback(context.Background(), "Pause", PlaybackStatePlaying, status); !errors.Is(err, probeErr) || time.Since(start) != 500*time.Millisecond {
			t.Fatalf("err=%v elapsed=%s", err, time.Since(start))
		}
	})
}

func TestDiaVerificationWeakEvidence(t *testing.T) {
	if definiteChange(PlaybackStateUnknown, PlaybackStatePlaying, "Play") ||
		definiteChange(PlaybackStateTransition, PlaybackStatePaused, "Pause") ||
		definiteChange(PlaybackStatePlaying, PlaybackStatePaused, "Play") ||
		definiteChange(PlaybackStatePaused, PlaybackStateLoading, "Resume") {
		t.Fatal("ambiguous evidence accepted early")
	}
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		calls := 0
		after, err := observePlayback(context.Background(), "Play", PlaybackStatePaused, func(context.Context) (PlaybackSnapshot, error) {
			calls++
			if calls == 1 {
				time.Sleep(220 * time.Millisecond)
				return PlaybackSnapshot{}, errors.New("temporary")
			}
			return PlaybackSnapshot{State: PlaybackStatePlaying}, nil
		})
		if err != nil || calls != 2 || after != PlaybackStatePlaying || time.Since(start) != 500*time.Millisecond {
			t.Fatalf("calls=%d after=%s err=%v elapsed=%s", calls, after, err, time.Since(start))
		}
	})
}
