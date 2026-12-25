package main

import (
	"context"
	"fmt"
	"time"

	"pocketcastsctl/internal/pocketcasts"
	"pocketcastsctl/internal/upnextretry"
)

func fetchUpNextWithRetry(ctx context.Context, client *pocketcasts.Client, serverModified string) (pocketcasts.UpNextSnapshot, error) {
	snapshot, calls, err := upnextretry.Fetch(ctx, client, serverModified, 3, 200*time.Millisecond)
	if err != nil {
		return pocketcasts.UpNextSnapshot{}, fmt.Errorf("after %d attempt(s): %w", max(1, calls), err)
	}
	return snapshot, nil
}
