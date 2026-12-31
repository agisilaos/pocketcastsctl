package pocketcasts

import (
	"bytes"
	"context"
	"encoding/json"

	"pocketcastsctl/internal/upnextcache"
)

// UpNextEpisode matches the shape observed in the Web Player HAR for /up_next/play_next.
type UpNextEpisode struct {
	private   bool   // Read-only metadata, never sent in a mutation.
	Podcast   string `json:"podcast"`
	Published string `json:"published"`
	Title     string `json:"title"`
	URL       string `json:"url"`
	UUID      string `json:"uuid"`
}

// IsPrivate reports an explicit privacy marker on the episode or podcast.
func (e UpNextEpisode) IsPrivate() bool { return e.private }

type upNextPlayNextRequest struct {
	Episode        UpNextEpisode `json:"episode"`
	Version        int           `json:"version"`
	ServerModified string        `json:"serverModified,omitempty"`
}

func (c *Client) UpNextPlayNext(ctx context.Context, episode UpNextEpisode, serverModified string) ([]byte, error) {
	reqBody := upNextPlayNextRequest{
		Episode:        episode,
		Version:        2,
		ServerModified: serverModified,
	}
	return c.writeUpNext(ctx, "/up_next/play_next", reqBody)
}

type upNextRemoveRequest struct {
	UUIDs          []string `json:"uuids"`
	Version        int      `json:"version"`
	ServerModified string   `json:"serverModified,omitempty"`
}

func (c *Client) UpNextRemove(ctx context.Context, uuids []string, serverModified string) ([]byte, error) {
	reqBody := upNextRemoveRequest{
		UUIDs:          uuids,
		Version:        2,
		ServerModified: serverModified,
	}
	return c.writeUpNext(ctx, "/up_next/remove", reqBody)
}

func (c *Client) writeUpNext(ctx context.Context, path string, payload any) ([]byte, error) {
	b, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	httpReq, err := c.newJSONRequest(ctx, path, bytes.NewReader(b))
	if err != nil {
		return nil, err
	}

	upnextcache.Invalidate()
	defer upnextcache.Invalidate()
	resp, _, err := c.do(httpReq)
	if err != nil {
		return nil, err
	}
	return readUpNextResponse(resp)
}
