package app

import (
	"context"

	"pocketcastsctl/internal/authn"
	"pocketcastsctl/internal/config"
	"pocketcastsctl/internal/upnextcache"
	"pocketcastsctl/internal/upnextretry"
)

// VerifyAuth verifies the active API session without requiring a readable queue.
func (r Runtime) VerifyAuth(ctx context.Context, cfg config.Config) error {
	return probeUpNext(upnextcache.Live(ctx), cfg, authn.ManagerOptions{Store: r.Store}, upnextretry.Verification()).verificationError()
}
