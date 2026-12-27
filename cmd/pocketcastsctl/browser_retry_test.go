package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

type loadingMiss string

func (m loadingMiss) Error() string {
	return "No tab found in Google Chrome with URL containing: " + string(m)
}
func (loadingMiss) TabMissing() bool { return true }

type settledMiss int

func (m settledMiss) Error() string                    { return "No tab found in Google Chrome" }
func (m settledMiss) SameSettledTabs(other error) bool { return other == m }

func TestBrowserReadConfirmation(t *testing.T) {
	for _, tc := range []struct {
		name         string
		results      []error
		wantErr      bool
		milliseconds int
	}{
		{"connection refused", []error{errors.New("connection refused"), nil}, false, 150},
		{"stopped application", []error{errors.New("Application isn't running"), nil}, false, 150},
		{"stopped application curly apostrophe", []error{errors.New("Application isn’t running"), nil}, false, 150},
		{"unknown takes precedence over timeout", []error{errors.New("Unknown application timeout")}, true, 0},
		{"invalid browser", []error{errors.New("invalid browser options")}, true, 0},
		{"stable", []error{settledMiss(1), settledMiss(1)}, true, 15},
		{"appears", []error{settledMiss(1), nil}, false, 15},
		{"changed", []error{settledMiss(1), settledMiss(2), settledMiss(2), nil}, false, 465},
		{"loading", []error{settledMiss(1), errors.New("No tab found"), errors.New("No tab found"), nil}, false, 465},
		{"loading with parse in filter", []error{loadingMiss("sparse"), loadingMiss("sparse"), nil}, false, 450},
		{"changed to loading with parse in filter", []error{settledMiss(1), loadingMiss("sparse"), loadingMiss("sparse"), nil}, false, 465},
		{"script miss", []error{errors.New("No tab found"), errors.New("No tab found"), nil}, false, 450},
		{"permission", []error{settledMiss(1), errors.New("not authorized to send Apple events")}, true, 15},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				start := time.Now()
				calls := 0
				err := retryBrowserRead(context.Background(), func() error {
					if calls >= len(tc.results) {
						t.Fatal("extra retry")
					}
					result := tc.results[calls]
					calls++
					return result
				})
				if elapsed := time.Since(start); elapsed != time.Duration(tc.milliseconds)*time.Millisecond {
					t.Fatalf("elapsed=%s", elapsed)
				}
				if calls != len(tc.results) || (err != nil) != tc.wantErr {
					t.Fatalf("calls=%d err=%v", calls, err)
				}
				if err != nil && (!errors.Is(err, tc.results[calls-1]) || !strings.HasPrefix(err.Error(), fmt.Sprintf("after %d attempt(s):", calls))) {
					t.Fatalf("bad count: %v", err)
				}
			})
		})
	}
}

func TestBrowserReadCanceledBeforeFirstAttempt(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	err := retryBrowserRead(ctx, func() error {
		t.Fatal("canceled read called the browser")
		return nil
	})
	if !errors.Is(err, context.Canceled) || !strings.Contains(err.Error(), "after 0 attempt(s)") {
		t.Fatalf("expected cancellation with zero browser attempts, got %v", err)
	}
}

func TestBrowserReadCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls := 0
	err := retryBrowserRead(ctx, func() error {
		calls++
		cancel()
		return settledMiss(1)
	})
	if !errors.Is(err, context.Canceled) || calls != 1 {
		t.Fatalf("calls=%d err=%v", calls, err)
	}
}

func TestBrowserReadCancellationDuringWait(t *testing.T) {
	for _, tc := range []struct {
		name        string
		failure     error
		cancelAfter time.Duration
	}{
		{"settled tab confirmation", settledMiss(1), 5 * time.Millisecond},
		{"transient backoff", errors.New("connection refused"), 50 * time.Millisecond},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				start := time.Now()
				timer := time.AfterFunc(tc.cancelAfter, cancel)
				defer timer.Stop()
				calls := 0
				err := retryBrowserRead(ctx, func() error {
					calls++
					return tc.failure
				})
				if elapsed := time.Since(start); elapsed != tc.cancelAfter {
					t.Fatalf("returned after %s, canceled at %s", elapsed, tc.cancelAfter)
				}
				if calls != 1 || !errors.Is(err, context.Canceled) || !strings.Contains(err.Error(), "after 1 attempt(s)") {
					t.Fatalf("calls=%d err=%v", calls, err)
				}
			})
		})
	}
}
