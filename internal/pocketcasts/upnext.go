package pocketcasts

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"

	"pocketcastsctl/internal/retryafter"
	"pocketcastsctl/internal/upnextcache"
)

// UpNextSnapshot is one observation of Up Next. Episodes retains queue order
// and repeated occurrences; Progress contains played seconds by episode UUID.
// ParseError distinguishes an unknown or invalid response from a recognized
// empty queue. Raw remains available even when the response cannot be parsed.
type UpNextSnapshot struct {
	Episodes   []UpNextEpisode
	Progress   map[string]int
	Raw        []byte
	ParseError error
}

type upNextListRequest struct {
	Model          string `json:"model"`
	ServerModified string `json:"serverModified"`
	ShowPlayStatus bool   `json:"showPlayStatus"`
	Version        int    `json:"version"`
}

// UpNextList fetches and parses the queue, keeping Web Player protocol fields
// private. The returned error reports request failures; response parsing failures
// are recorded in the snapshot so raw output and auth verification remain usable.
func (c *Client) UpNextList(ctx context.Context, serverModified string) (UpNextSnapshot, error) {
	req := upNextListRequest{
		Model:          "webplayer",
		ServerModified: serverModified,
		ShowPlayStatus: true,
		Version:        2,
	}
	b, err := json.Marshal(req)
	if err != nil {
		return UpNextSnapshot{}, err
	}

	httpReq, err := c.newRequest(ctx, http.MethodPost, "/up_next/list", bytes.NewReader(b))
	if err != nil {
		return UpNextSnapshot{}, terminalError{err}
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json")

	// A jar or custom transport may change account headers after lookup.
	var cached []byte
	var fill *upnextcache.Fill
	if c.http.Jar == nil && c.http.Transport == nil {
		cached, fill = upnextcache.Lookup(httpReq, serverModified)
	}
	if cached != nil {
		if err := ctx.Err(); err != nil {
			return UpNextSnapshot{}, err
		}
		return parseUpNextSnapshot(cached), nil
	}
	if fill != nil {
		defer fill.Close()
	}
	resp, refreshed, err := c.do(httpReq)
	failure := func(err error) error {
		if refreshed {
			return terminalError{err}
		}
		return err
	}
	if err != nil {
		return UpNextSnapshot{}, failure(err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		// A truncated diagnostic body must not turn a permanent rejection
		// into a retryable transport error.
		if err != nil {
			body = nil
		}
		return UpNextSnapshot{}, failure(retryafter.Wrap(NewHTTPError(resp.StatusCode, string(body)), resp.Header))
	}
	if err != nil {
		return UpNextSnapshot{}, failure(err)
	}
	snapshot, explicit := parseQueueResponse(body)
	if fill != nil && explicit && snapshot.ParseError == nil {
		fill.Save(resp, body)
	}
	return snapshot, nil
}
