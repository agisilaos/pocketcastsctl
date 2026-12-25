package pocketcasts

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"pocketcastsctl/internal/retryafter"
	"pocketcastsctl/internal/upnextcache"
)

// ErrIncompleteQueue marks a response that cannot establish queue positions.
var ErrIncompleteQueue = errors.New("expected a complete response from Up Next")

// UpNextSnapshot is one observation of Up Next. Episodes retains queue order
// and repeated occurrences; Progress maps normalized episode UUIDs to played seconds.
// ParseError distinguishes an unknown or invalid response from a recognized
// empty queue. Raw remains available even when the response cannot be parsed.
// Treat returned snapshots and their slices and maps as immutable, including
// after copying. RequireCompleteQueue may reuse the original validation result.
type UpNextSnapshot struct {
	Episodes   []UpNextEpisode
	Progress   map[string]int
	Raw        []byte
	ParseError error

	// A cache fill checks the same immutable snapshot the listing receives.
	// This flag is never persisted or inherited by a later cache read.
	validated bool
}

// EpisodeKey matches progress independently of the UUID spelling in output.
func (ep UpNextEpisode) EpisodeKey() string { return uuidKey(ep.UUID) }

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
	// Only the list endpoint requires a full HTTP 200. A token exchange
	// during a 401 replay has its own success and refresh rules.
	if resp.StatusCode != http.StatusOK || len(resp.Header.Values("Content-Range")) != 0 || len(resp.Trailer.Values("Content-Range")) != 0 {
		return UpNextSnapshot{Raw: body, ParseError: ErrIncompleteQueue}, nil
	}
	snapshot := parseUpNextSnapshot(body)
	if fill != nil && snapshot.RequireCompleteQueue() == nil {
		snapshot.validated = true
		fill.Save(resp, body)
	}
	return snapshot, nil
}
