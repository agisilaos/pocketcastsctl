package pocketcasts

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sync"

	"pocketcastsctl/internal/retryafter"
	"pocketcastsctl/internal/upnextcache"
)

// ErrIncompleteQueue marks a response that cannot establish queue positions.
var ErrIncompleteQueue = errors.New("expected a complete response from Up Next")

// ProgressState describes evidence from the tolerant Up Next reader.
// Automatic continuation has stricter requirements. See ContinueProgress.
type ProgressState uint8

const (
	ProgressMissing ProgressState = iota // no positive saved position
	ProgressSaved
	ProgressConflict // positive positions disagree
)

type EpisodeProgress struct {
	State   ProgressState
	Seconds int
}

// ResumeSeconds skips a disputed position when starting local playback.
func (p EpisodeProgress) ResumeSeconds() int {
	if p.State == ProgressSaved {
		return p.Seconds
	}
	return 0
}

// UpNextSnapshot is one observation of Up Next. Episodes keeps repeated
// occurrences in order. Progress is keyed by normalized episode UUID.
// ParseError distinguishes an unreadable response from a known empty queue.
// Treat the slices and maps as read-only, including after copying.
type UpNextSnapshot struct {
	Episodes   []UpNextEpisode
	Progress   map[string]EpisodeProgress
	ParseError error

	// Keep the response private so callers cannot change the bytes behind
	// a validated list. The reader or a cache fill can verify membership.
	raw       []byte
	validated *queueMembership
}

// RawResponse returns the original response even if queue parsing failed.
func (s UpNextSnapshot) RawResponse() string { return string(s.raw) }

// EpisodeKey matches progress independently of the UUID spelling in output.
func (ep UpNextEpisode) EpisodeKey() string { return uuidKey(ep.UUID) }

type upNextListRequest struct {
	Model          string `json:"model"`
	ServerModified string `json:"serverModified"`
	ShowPlayStatus bool   `json:"showPlayStatus"`
	Version        int    `json:"version"`
}

func encodeListRequest(serverModified string) ([]byte, error) {
	return json.Marshal(upNextListRequest{
		Model:          "webplayer",
		ServerModified: serverModified,
		ShowPlayStatus: true,
		Version:        2,
	})
}

// Only cache the constant full-list request. Each POST owns its reader.
var fullListPayload = sync.OnceValues(func() ([]byte, error) { return encodeListRequest("0") })

func listPayload(modified string) ([]byte, error) {
	if modified == "0" {
		return fullListPayload()
	}
	return encodeListRequest(modified)
}

// UpNextList fetches and parses the queue, keeping Web Player protocol fields
// private. The returned error reports request failures; response parsing failures
// are recorded in the snapshot so raw output and auth verification remain usable.
func (c *Client) UpNextList(ctx context.Context, serverModified string) (UpNextSnapshot, error) {
	b, err := listPayload(serverModified)
	if err != nil {
		return UpNextSnapshot{}, err
	}

	httpReq, err := c.newJSONRequest(ctx, "/up_next/list", bytes.NewReader(b))
	if err != nil {
		return UpNextSnapshot{}, terminalError{err}
	}

	cached := upnextcache.Lookup(c.http, httpReq, serverModified)
	switch cached.State {
	case upnextcache.Hit:
		if err := ctx.Err(); err != nil {
			return UpNextSnapshot{}, err
		}
		return parseUpNextSnapshot(cached.Body), nil
	case upnextcache.Reserved:
		defer cached.Fill.Close()
	}
	resp, path, err := c.do(httpReq)
	failure := func(err error) error {
		if path == refreshAttempted {
			return terminalError{err}
		}
		return err
	}
	if err != nil {
		return UpNextSnapshot{}, failure(err)
	}
	body, err := readUpNextResponse(resp)
	if err != nil {
		return UpNextSnapshot{}, failure(err)
	}
	// Only the list endpoint requires a full HTTP 200. A token exchange
	// during a 401 replay has its own success and refresh rules.
	if resp.StatusCode != http.StatusOK || len(resp.Header.Values("Content-Range")) != 0 || len(resp.Trailer.Values("Content-Range")) != 0 {
		return UpNextSnapshot{raw: body, ParseError: ErrIncompleteQueue}, nil
	}
	snapshot := parseUpNextSnapshot(body)
	if cached.State == upnextcache.Reserved && snapshot.RequireCompleteQueue() == nil {
		if snapshot.validated == nil {
			snapshot.validated = validatedMembership(snapshot.Episodes)
		}
		cached.Fill.Save(resp, body)
	}
	return snapshot, nil
}

// A rejection body may echo the request's credentials. Use only the status
// and parsed retry hint, even if the body is truncated.
func readUpNextResponse(resp *http.Response) ([]byte, error) {
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		_, _ = io.Copy(io.Discard, resp.Body)
		return nil, retryafter.Wrap(NewHTTPError(resp.StatusCode, ""), resp.Header)
	}
	return io.ReadAll(resp.Body)
}
