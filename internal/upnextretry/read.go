// Package upnextretry retries only Up Next list reads. Authentication,
// cache access, and each individual request remain owned by the client.
package upnextretry

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"syscall"
	"time"

	"pocketcastsctl/internal/authn"
	"pocketcastsctl/internal/pocketcasts"
	"pocketcastsctl/internal/retryafter"
)

// fetch returns the actual number of list attempts, excluding token refresh.
func fetch(ctx context.Context, client *pocketcasts.Client, modified string, attempts int, base time.Duration) (pocketcasts.UpNextSnapshot, int, error) {
	calls := 0
	var saved time.Duration
	for {
		if err := ctx.Err(); err != nil {
			return pocketcasts.UpNextSnapshot{}, calls, err
		}
		calls++
		snapshot, err := client.UpNextList(ctx, modified)
		if cause := ctx.Err(); cause != nil {
			// Cancellation stops the read, but cannot undo a credential write.
			if _, applied := errors.AsType[*authn.PartialPersistenceError](err); applied {
				return pocketcasts.UpNextSnapshot{}, calls, fmt.Errorf("%w: %w", cause, err)
			}
			return pocketcasts.UpNextSnapshot{}, calls, retryafter.Preserve(err, cause)
		}
		if err == nil || calls >= attempts {
			return snapshot, calls, err
		}
		decision := classifyRetry(err)
		if decision == noRetry {
			return snapshot, calls, err
		}
		delay := base + saved
		saved = 0
		// Probe once quickly for a broken connection. Return the saved
		// time to the last wait so slow recoveries still get the full window.
		if calls == 1 && decision == retryDisconnect {
			delay = min(delay, 25*time.Millisecond)
			saved = base - delay
		}
		deadline, _ := ctx.Deadline()
		delay, ok := retryafter.Delay(err, delay, deadline)
		if !ok {
			return snapshot, calls, err
		}
		select {
		case <-ctx.Done():
			return pocketcasts.UpNextSnapshot{}, calls, ctx.Err()
		case <-time.After(delay):
		}
		base *= 2
	}
}

func Status(err error) int {
	var statusErr interface{ HTTPStatusCode() int }
	if errors.As(err, &statusErr) {
		return statusErr.HTTPStatusCode()
	}
	return 0
}

func disconnected(err error) bool {
	return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, syscall.EPIPE)
}

type retryDecision uint8

const (
	noRetry retryDecision = iota
	retryNormally
	retryDisconnect
)

func Retryable(err error) bool { return classifyRetry(err) != noRetry }

func classifyRetry(err error) retryDecision {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, authn.ErrNotConfigured) ||
		errors.Is(err, authn.ErrCredentialUnavailable) || errors.Is(err, authn.ErrSessionChanged) {
		return noRetry
	}
	// A second request could hide a partially saved rotation.
	if _, applied := errors.AsType[*authn.PartialPersistenceError](err); applied {
		return noRetry
	}
	var terminal interface{ StopUpNextRetry() bool }
	if errors.As(err, &terminal) && terminal.StopUpNextRetry() {
		return noRetry
	}
	if status := Status(err); status != 0 {
		if status == http.StatusRequestTimeout || status == http.StatusTooManyRequests || status >= 500 && status <= 599 {
			return retryNormally
		}
		return noRetry
	}
	if disconnected(err) {
		return retryDisconnect
	}
	if networkErr, ok := errors.AsType[net.Error](err); ok && (networkErr.Timeout() || networkErr.Temporary()) {
		return retryNormally
	}
	return noRetry
}
