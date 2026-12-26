package app

import (
	"context"

	"pocketcastsctl/internal/authn"
	"pocketcastsctl/internal/config"
	"pocketcastsctl/internal/upnextcache"
	"pocketcastsctl/internal/upnextretry"
)

// RejectedEnvironmentHint explains how to replace a rejected process-only credential.
const RejectedEnvironmentHint = "Replace or unset " + config.EnvAccessToken + ", then run `pocketcastsctl auth verify --json`."

// VerifyAuth verifies the active API session without requiring a readable queue.
func (r Runtime) VerifyAuth(ctx context.Context, cfg config.Config) error {
	return probeUpNext(upnextcache.Live(ctx), cfg, authn.ManagerOptions{Store: r.Store}, upnextretry.Verification()).verificationError()
}
