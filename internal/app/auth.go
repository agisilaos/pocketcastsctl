package app

import (
	"context"

	"pocketcastsctl/internal/authn"
	"pocketcastsctl/internal/config"
	"pocketcastsctl/internal/pocketcasts"
	"pocketcastsctl/internal/upnextcache"
	"pocketcastsctl/internal/upnextretry"
)

// RejectedEnvironmentHint explains how to replace a rejected process-only credential.
const RejectedEnvironmentHint = "Replace or unset " + config.EnvAccessToken + ", then run `pocketcastsctl auth verify --json`."

// AuthCheck pairs a local session snapshot with its immediate API check.
// Start a new check after user input or a configuration reload.
type AuthCheck struct {
	client  *pocketcasts.Client
	manager *authn.Manager
}

func (r Runtime) NewAuthCheck(cfg config.Config) AuthCheck {
	return newAuthCheck(cfg, authn.ManagerOptions{Store: r.Store})
}

func newAuthCheck(cfg config.Config, opts authn.ManagerOptions) AuthCheck {
	client, manager := authn.NewPocketCastsClient(cfg, opts)
	return AuthCheck{client: client, manager: manager}
}

func (check AuthCheck) Snapshot(ctx context.Context) (authn.ResolvedSession, error) {
	return check.manager.Snapshot(ctx)
}

func (check AuthCheck) Verify(ctx context.Context) error {
	return check.probe(upnextcache.Live(ctx), upnextretry.Verification()).verificationError()
}

// VerifyAuth verifies the active API session without requiring a readable queue.
func (r Runtime) VerifyAuth(ctx context.Context, cfg config.Config) error {
	return r.NewAuthCheck(cfg).Verify(ctx)
}
