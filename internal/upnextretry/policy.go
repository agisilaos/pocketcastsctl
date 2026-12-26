package upnextretry

import (
	"context"
	"time"

	"pocketcastsctl/internal/pocketcasts"
)

// Policy bounds a single Up Next operation, including credential lookup,
// waiting and retries. Token refresh is part of an attempt. Interactive
// commands start a fresh operation after waiting for the user's selection.
type Policy struct {
	Timeout   time.Duration
	Attempts  int
	BaseDelay time.Duration
}

const QueueTimeout = 15 * time.Second

func Queue() Policy {
	return Policy{Timeout: QueueTimeout, Attempts: 3, BaseDelay: 200 * time.Millisecond}
}

func LocalPlayback() Policy {
	return Policy{Timeout: 20 * time.Second, Attempts: 1}
}

func Dashboard() Policy {
	return Policy{Timeout: 6 * time.Second, Attempts: 1}
}

func VerifiedDashboard() Policy {
	return Policy{Timeout: 6 * time.Second, Attempts: 2, BaseDelay: 150 * time.Millisecond}
}

func Verification() Policy {
	return Policy{Timeout: 8 * time.Second, Attempts: 3, BaseDelay: 200 * time.Millisecond}
}

// Begin starts the shared budget before any preliminary credential work.
// A shorter parent deadline always wins. A zero timeout uses the parent.
func (p Policy) Begin(parent context.Context) (context.Context, context.CancelFunc) {
	if deadline, ok := parent.Deadline(); p.Timeout <= 0 || (ok && time.Until(deadline) <= p.Timeout) {
		return parent, func() {}
	}
	return context.WithTimeout(parent, p.Timeout)
}

// Fetch also bounds standalone reads with no preliminary credential work.
func (p Policy) Fetch(ctx context.Context, client *pocketcasts.Client, modified string) (pocketcasts.UpNextSnapshot, int, error) {
	ctx, cancel := p.Begin(ctx)
	defer cancel()
	return fetch(ctx, client, modified, p.Attempts, p.BaseDelay)
}
