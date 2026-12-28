package main

import (
	"context"
	"fmt"

	"pocketcastsctl/internal/authutil"
	"pocketcastsctl/internal/config"
	"pocketcastsctl/internal/pocketcasts"
	"pocketcastsctl/internal/upnextretry"
)

func fetchUpNextWithRetry(ctx context.Context, client *pocketcasts.Client, serverModified string) (pocketcasts.UpNextSnapshot, error) {
	snapshot, calls, err := upnextretry.Queue().Fetch(ctx, client, serverModified)
	if err != nil {
		return pocketcasts.UpNextSnapshot{}, fmt.Errorf("after %d attempt(s): %w", calls, err)
	}
	return snapshot, nil
}

func (cli invocation) loadCompleteQueue(ctx context.Context, cfg config.Config) (pocketcasts.UpNextSnapshot, error) {
	client := cli.newAuthenticatedClient(cfg)
	snapshot, err := fetchUpNextWithRetry(ctx, client, "0")
	if err != nil {
		return pocketcasts.UpNextSnapshot{}, fmt.Errorf("failed to fetch queue: %w", err)
	}
	if err := snapshot.RequireCompleteQueue(); err != nil {
		return pocketcasts.UpNextSnapshot{}, fmt.Errorf("failed to parse queue: %w", err)
	}
	return snapshot, nil
}

func (cli commandHost) printQueueReadError(command string, err error) {
	cli.errf("%s: %v\n", command, err)
	if authutil.IsUnauthorizedError(err) {
		cli.printAuthRecoveryHint()
	}
}
