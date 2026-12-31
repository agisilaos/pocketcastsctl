package browsercontrol

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"pocketcastsctl/internal/pocketcasts"
)

//go:embed episode.js
var episodeScript string

var ErrEpisodeUnconfirmed = errors.New("could not confirm Web Player playback")

// NavigateForEpisode binds both the click and its confirmation to the selected episode.
func (c *Controller) NavigateForEpisode(ctx context.Context, id string) (PlayTarget, error) {
	if !pocketcasts.ValidEpisodeUUID(id) {
		return PlayTarget{}, errors.New("invalid episode ID")
	}
	target, err := c.NavigateForPlayback(ctx, "https://play.pocketcasts.com/episode/"+id)
	if err != nil {
		return PlayTarget{}, err
	}
	target.destination.episodeID = strings.ToLower(id)
	return target, nil
}

func (c *Controller) episodeJS(id string, verify bool) string {
	encoded, _ := json.Marshal(id)
	return fmt.Sprintf("%s(%s,%t,%t,function(){ return %s; })", episodeScript, encoded, verify, c.browser.kind == kindDia, jsStatus())
}

// After dispatch only read from the same document. Never turn an ambiguous
// result into a missing-control error that could trigger a second click.
func (c *Controller) verifyEpisode(ctx context.Context, d *playDestination, documentID string) error {
	if documentID == "" {
		return ErrEpisodeUnconfirmed
	}
	r := browserRequest{op: evaluate, destination: d, payload: c.episodeJS(d.episodeID, true)}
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
