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
				if err != nil && !strings.Contains(err.Error(), fmt.Sprintf("after %d attempt(s)", calls)) {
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

func TestBrowserFastConfirmationDoesNotChangeAPIRetries(t *testing.T) {
	calls := 0
	err := retryTransient(context.Background(), 3, time.Millisecond, func() error {
		calls++
		if calls == 3 {
			return nil
		}
		return settledMiss(1)
	})
	if err != nil || calls != 3 {
		t.Fatalf("calls=%d err=%v", calls, err)
	}
}
