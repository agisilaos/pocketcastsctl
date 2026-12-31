package browsercontrol

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"pocketcastsctl/internal/pocketcasts"
)

//go:embed episode.js
var episodeScript string

var ErrEpisodeUnconfirmed = errors.New("could not confirm Web Player playback")

var episodePage = regexp.MustCompile(`^https://pocketcasts[.]com/podcast/[a-zA-Z0-9_-]+/([0-9a-fA-F-]+)/[a-zA-Z0-9_-]+/([0-9a-fA-F-]+)/?$`)

func resolveEpisodePage(ctx context.Context, ep pocketcasts.UpNextEpisode, transport http.RoundTripper) (string, error) {
	if !pocketcasts.ValidEpisodeUUID(ep.UUID) {
		return "", errors.New("invalid episode ID")
	}
	if ep.IsPrivate() {
		return "", errors.New("private episodes have no public Web Player link")
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, "https://pca.st/episode/"+ep.UUID, nil)
	if err != nil {
		return "", err
	}
	// A single anonymous exchange keeps API credentials out of the request
	// and lets us check the redirect before the browser visits it.
	resp, err := transport.RoundTrip(req)
	if err != nil {
		return "", errors.New("could not reach the Pocket Casts episode link")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusFound || len(resp.Header.Values("Location")) != 1 {
		return "", errors.New("no public Web Player link available for this episode")
	}
	page := resp.Header.Get("Location")
	match := episodePage.FindStringSubmatch(page)
	podcast := strings.TrimSpace(ep.Podcast)
	if match == nil || !pocketcasts.ValidEpisodeUUID(match[1]) || !strings.EqualFold(match[2], ep.UUID) ||
		(pocketcasts.ValidEpisodeUUID(podcast) && !strings.EqualFold(match[1], podcast)) {
		return "", errors.New("could not verify the Web Player link for this episode")
	}
	return page, nil
}

// NavigateForEpisode binds both the click and its confirmation to the selected episode.
func (c *Controller) NavigateForEpisode(ctx context.Context, ep pocketcasts.UpNextEpisode, transport http.RoundTripper) (PlayTarget, error) {
	page, err := resolveEpisodePage(ctx, ep, transport)
	if err != nil {
		return PlayTarget{}, err
	}
	target, err := c.NavigateForPlayback(ctx, page)
	if err != nil {
		return PlayTarget{}, err
	}
	target.destination.episodeID = strings.ToLower(ep.UUID)
	target.destination.episodeTitle = ep.Title
	return target, nil
}

func (c *Controller) episodeJS(d *playDestination, verify bool) string {
	id, _ := json.Marshal(d.episodeID)
	title, _ := json.Marshal(d.episodeTitle)
	page, _ := json.Marshal(d.url)
	return fmt.Sprintf("%s(%s,%s,%s,%t,%t,function(){ return %s; })", episodeScript, id, title, page, verify, c.browser.kind == kindDia, jsStatus())
}

// After dispatch only read from the same document. Never turn an ambiguous
// result into a missing-control error that could trigger a second click.
func (c *Controller) verifyEpisode(ctx context.Context, d *playDestination, documentID string) error {
	if documentID == "" {
		return ErrEpisodeUnconfirmed
	}
	r := browserRequest{op: evaluate, destination: d, payload: c.episodeJS(d, true)}
	for {
		result, _, err := readResult[struct {
			DocumentID string `json:"documentID"`
			Playing    bool   `json:"playing"`
		}](ctx, c, r)
		if err != nil || result.DocumentID != documentID {
			return ErrEpisodeUnconfirmed
		}
		if result.Playing {
			return nil
		}
		select {
		case <-ctx.Done():
			return ErrEpisodeUnconfirmed
		case <-time.After(150 * time.Millisecond):
		}
	}
}
