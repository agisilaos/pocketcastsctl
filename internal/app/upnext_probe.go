package app

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"pocketcastsctl/internal/authn"
	"pocketcastsctl/internal/pocketcasts"
	"pocketcastsctl/internal/upnextretry"
)

// One probe holds both the request outcome and the credential metadata from the
// manager that performed it. Queue parsing does not determine authentication.
type upNextProbeResult struct {
	snapshot pocketcasts.UpNextSnapshot
	auth     NowAuthStatus
	err      error
}

func (check AuthCheck) probe(ctx context.Context, policy upnextretry.Policy) upNextProbeResult {
	ctx, cancel := policy.Begin(ctx)
	defer cancel()
	var result upNextProbeResult
	if err := ctx.Err(); err != nil {
		result.auth = authStatusFromSession(authn.ResolvedSession{}, err)
		result.err = classifyUpNextError(err)
		return result
	}
	session, loadErr := check.Snapshot(ctx)
	if loadErr != nil {
		if ctx.Err() != nil {
			loadErr = ctx.Err()
		}
		result.auth = authStatusFromSession(session, loadErr)
		result.err = classifyUpNextError(loadErr)
		return result
	}

	snapshot, _, err := policy.Fetch(ctx, check.client, "0")
	result.snapshot = snapshot
	result.err = classifyUpNextError(err)
	// AccessToken or a 401 replay may have rotated the session. Snapshot reads
	// the same manager's cached state, without another credential-store lookup.
	session, loadErr = check.Snapshot(ctx)
	result.auth = authStatusFromSession(session, loadErr)
	return result
}

func classifyUpNextError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, authn.ErrNotConfigured) || upnextretry.Status(err) == http.StatusUnauthorized {
		return Wrap(KindUnauthorized, "", err)
	}
	return Wrap(KindTransient, "", err)
}

func (result upNextProbeResult) verificationError() error {
	return Wrap(KindOf(result.err), "auth verify", result.err)
}

func authStatusFromSession(session authn.ResolvedSession, err error) NowAuthStatus {
	if errors.Is(err, authn.ErrNotConfigured) {
		return NowAuthStatus{Status: AuthMissing}
	}
	if err != nil {
		return NowAuthStatus{Status: AuthUnavailable, Error: err.Error()}
	}
	auth := NowAuthStatus{Status: AuthConfigured, AuthorizationExists: true}
	auth.Source = session.Source
	auth.Method = session.Method
	if session.ExpiresAt > 0 {
		auth.TokenExpiryKnown = true
		auth.TokenExpiryUnix = session.ExpiresAt
	}
	return auth
}

func (result upNextProbeResult) authStatus(verify bool) NowAuthStatus {
	auth := result.auth
	if !verify || !auth.AuthorizationExists {
		return auth
	}
	switch KindOf(result.err) {
	case "":
		auth.Status = AuthVerified
	case KindUnauthorized:
		auth.Status = AuthUnauthorized
	default:
		auth.Status = AuthUnverified
	}
	if result.err != nil {
		auth.Error = result.verificationError().Error()
	}
	return auth
}

func (result upNextProbeResult) queueStatus() NowQueueStatus {
	if result.err != nil {
		if errors.Is(result.err, authn.ErrNotConfigured) {
			return NowQueueStatus{Status: QueueUnauthorized, Error: "API authentication is not configured"}
		}
		if KindOf(result.err) == KindUnauthorized {
			return NowQueueStatus{Status: QueueUnauthorized, Error: "API returned 401 Unauthorized"}
		}
		return NowQueueStatus{Status: QueueUnavailable, Error: result.err.Error()}
	}
	// A diagnostic parse may recover unrelated metadata. Only a complete
	// queue establishes membership, the first occurrence or a known empty list.
	if result.snapshot.RequireCompleteQueue() != nil {
		return NowQueueStatus{Status: QueueUnavailable, Error: "failed to parse queue"}
	}
	if len(result.snapshot.Episodes) == 0 {
		return NowQueueStatus{Status: QueueEmpty}
	}
	return NowQueueStatus{
		Status:          QueueReady,
		Total:           len(result.snapshot.Episodes),
		NextTitle:       strings.TrimSpace(result.snapshot.Episodes[0].Title),
		InProgressCount: countInProgress(result.snapshot),
	}
}

// Count each queued episode once. Sync metadata can include unrelated IDs.
func countInProgress(snapshot pocketcasts.UpNextSnapshot) int {
	if len(snapshot.Progress) == 0 {
		return 0
	}
	seen := make(map[string]struct{}, min(len(snapshot.Progress), len(snapshot.Episodes)))
	for _, ep := range snapshot.Episodes {
		id := ep.EpisodeKey()
		if snapshot.Progress[id].State != pocketcasts.ProgressSaved {
			continue
		}
		seen[id] = struct{}{}
		if len(seen) == len(snapshot.Progress) {
			break
		}
	}
	return len(seen)
}
