package main

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"pocketcastsctl/internal/config"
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

// Reject redirects before net/http can replay the list POST or include a
// sensitive Location in an error. Preserve HTTP errors for auth refresh.
type completeQueueTransport struct{}

func (completeQueueTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := http.DefaultTransport.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 400 && (resp.StatusCode != http.StatusOK || len(resp.Header.Values("Content-Range")) != 0) {
		resp.Body.Close()
		return nil, fmt.Errorf("expected a complete response without redirects (HTTP %d)", resp.StatusCode)
	}
	return resp, nil
}

// Partial lists cannot establish a unique playback choice or a safe reorder.
func newCompleteQueueClient(cfg config.Config) *pocketcasts.Client {
	client, _ := newAuthenticatedClientWithHTTP(cfg, &http.Client{Timeout: queueAPIOperationTimeout, Transport: completeQueueTransport{}})
	return client
}
