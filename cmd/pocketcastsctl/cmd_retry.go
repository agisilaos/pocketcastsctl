package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// A browser can distinguish a stable absence from a loading tab.
// Never infer that distinction from script output or network errors.
type settledTabMissEvidence interface {
	SameSettledTabs(error) bool
}

// Only idempotent observations share this deadline and retry budget.
func readBrowser[T any](read func(context.Context) (T, error)) (T, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var value T
	err := retryBrowserRead(ctx, func() error {
		var err error
		value, err = read(ctx)
		return err
	})
	if err != nil {
		var zero T
		return zero, err
	}
	return value, nil
}

func retryBrowserRead(ctx context.Context, read func() error) error {
	var err error
	var first settledTabMissEvidence
	calls := 0
	attempts := 3
	delay := 150 * time.Millisecond
	for {
		if err = ctx.Err(); err != nil {
			break
		}
		calls++
		err = read()
		if cause := ctx.Err(); cause != nil {
			err = cause
			break
		}
		if err == nil {
			return nil
		}
		if first != nil {
			if first.SameSettledTabs(err) {
				break
			}
			first = nil
		}
		if calls == 1 && errors.As(err, &first) {
			// A changed inventory starts the normal retry sequence with
			// its original budget, including the final delayed attempt.
			if err = waitRetry(ctx, 15*time.Millisecond); err != nil {
				break
			}
			continue
		}
		attempts--
		if attempts == 0 || !isRetryableTransientError(err) {
			break
		}
		if err = waitRetry(ctx, delay); err != nil {
			break
		}
		delay *= 2
	}
	return fmt.Errorf("after %d attempt(s): %w", calls, err)
}

func waitRetry(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return ctx.Err()
	}
}

func isRetryableTransientError(err error) bool {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	// A native miss includes the user-supplied filter, which may itself
	// contain words like "parse" or "unknown".
	if miss, ok := errors.AsType[tabMissingError](err); ok {
		return miss.TabMissing()
	}
	s := strings.ToLower(err.Error())

	nonRetry := []string{
		"invalid browser",
		"usage:",
		"unknown ",
		"parse",
		"not authorized to send apple events",
		"not allowed assistive access",
	}
	for _, token := range nonRetry {
		if strings.Contains(s, token) {
			return false
		}
	}

	retry := []string{
		"timeout",
		"tempor",
		"connection reset",
		"connection refused",
		"broken pipe",
		"eof",
		"no tab found",
		"application isn't running",
		"application isn’t running",
	}
	for _, token := range retry {
		if strings.Contains(s, token) {
			return true
		}
	}
	return false
}

func (cli commandHost) printAuthRecoveryHint() {
	if environmentTokenActive() {
		fmt.Fprintln(cli.stderr, "next:", rejectedEnvironmentHint)
		return
	}
	fmt.Fprintln(cli.stderr, "next: run `pocketcastsctl auth login` or import a fresh browser session")
}
