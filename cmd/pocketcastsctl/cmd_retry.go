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

func retryBrowserRead(ctx context.Context, read func() error) error {
	return retryPolicy{attempts: 3, baseDelay: 150 * time.Millisecond, confirmTabs: true}.run(ctx, read)
}

func retryTransient(ctx context.Context, attempts int, baseDelay time.Duration, fn func() error) error {
	if baseDelay <= 0 {
		baseDelay = 100 * time.Millisecond
	}
	return retryPolicy{attempts: max(1, attempts), baseDelay: baseDelay}.run(ctx, fn)
}

type retryPolicy struct {
	attempts    int
	baseDelay   time.Duration
	confirmTabs bool
}

func (p retryPolicy) run(ctx context.Context, fn func() error) error {
	var err error
	var first settledTabMissEvidence
	calls := 0
	delay := p.baseDelay
	for {
		if err = ctx.Err(); err != nil {
			break
		}
		calls++
		err = fn()
		if p.confirmTabs && ctx.Err() != nil {
			err = ctx.Err()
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
		if calls == 1 && p.confirmTabs && errors.As(err, &first) {
			// A changed inventory starts the normal retry sequence with
			// its original budget, including the final delayed attempt.
			if err = waitRetry(ctx, 15*time.Millisecond); err != nil {
				break
			}
			continue
		}
		p.attempts--
		if p.attempts == 0 || !isRetryableTransientError(err) {
			break
		}
		if err = waitRetry(ctx, delay); err != nil {
			break
		}
		delay *= 2
	}
	return fmt.Errorf("after %d attempt(s): %w", max(1, calls), err)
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
	if err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	// A native miss includes the user-supplied filter, which may itself
	// contain words like "parse" or "unknown".
	var miss interface{ TabMissing() bool }
	if errors.As(err, &miss) {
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
