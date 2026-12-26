package upnextretry

import (
	"context"
	"errors"
	"testing"

	"pocketcastsctl/internal/authn"
	"pocketcastsctl/internal/pocketcasts"
)

type interruptedRefresh struct {
	pocketcasts.TokenSource
	cancel context.CancelFunc
}

func (source interruptedRefresh) AccessToken(context.Context) (string, error) {
	source.cancel()
	return "", &authn.PartialPersistenceError{Outcome: authn.RefreshMetadataFailed, Err: errors.New("metadata unavailable")}
}

func TestCancellationPreservesAppliedRefresh(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	client := pocketcasts.New(pocketcasts.Options{TokenSource: interruptedRefresh{cancel: cancel}})
	_, calls, err := fetch(ctx, client, "0", 3, 0)
	partial, ok := errors.AsType[*authn.PartialPersistenceError](err)
	if calls != 1 || !errors.Is(err, context.Canceled) || !ok || partial.Outcome != authn.RefreshMetadataFailed {
		t.Fatalf("expected cancellation and an applied refresh after one attempt, calls=%d err=%v", calls, err)
	}
}

func TestPartialRefreshCannotTriggerListRetry(t *testing.T) {
	// A store operation may time out before the request's own deadline.
	err := &authn.PartialPersistenceError{Outcome: authn.RefreshMetadataFailed, Err: context.DeadlineExceeded}
	if Retryable(err) {
		t.Fatal("an applied rotation must be reported even if its cause is retryable")
	}
}
