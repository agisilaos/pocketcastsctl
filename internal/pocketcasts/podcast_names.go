package pocketcasts

import (
	"bytes"
	"context"
	"io"
	"maps"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"google.golang.org/protobuf/encoding/protowire"

	"pocketcastsctl/internal/upnextcache"
)

// Pocket Casts Android, PodcastsEpisodesRequest, EpisodesResponse and EpisodeResponse:
// https://github.com/Automattic/pocket-casts-android/blob/ef481eefe27cb4cf81060fc5fc1b9e3a773c508e/modules/services/protobuf/src/main/proto/sync_api.proto#L313-L337
const (
	requestPodcastUUIDs = 1
	requestEpisodeUUIDs = 2
	responseEpisodes    = 2
	episodeUUIDField    = 1
	podcastUUIDField    = 11
	podcastTitleField   = 12
)

func uuidKey(id string) string { return strings.ToLower(strings.TrimSpace(id)) }

// PodcastKey keeps display lookups independent of the original wire spelling.
func (ep UpNextEpisode) PodcastKey() string { return uuidKey(ep.Podcast) }

// Normalize before comparing titles or deciding whether a cached name is
// usable. Preserve combining marks and joiners within visible names.
func normalizePodcastName(title string) string {
	// Single-spaced printable ASCII is already valid, visible display text.
	title = strings.TrimSpace(title)
	if title == "" {
		return ""
	}
	if cleanPodcastTitle(title) {
		return title
	}
	if !utf8.ValidString(title) {
		return ""
	}
	visible := false
	words := strings.FieldsFunc(title, func(r rune) bool {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return true
		}
		// Braille Pattern Blank is a graphic symbol but has no raised dots.
		if !visible && r != '\u2800' && unicode.IsGraphic(r) && !unicode.IsMark(r) && !unicode.Is(unicode.Other_Default_Ignorable_Code_Point, r) {
			visible = true
		}
		return false
	})
	if !visible {
		return ""
	}
	return strings.Join(words, " ")
}

func cleanPodcastTitle(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < ' ' || s[i] > '~' || (s[i] == ' ' && i > 0 && s[i-1] == ' ') {
			return false
		}
	}
	return true
}

type episodePair struct{ show, episode string }

// A regular AccessToken call can refresh and persist credentials even on a
// cache hit. Only use sources that can reuse the list's resolved session.
type resolvedTokenSource interface {
	ResolvedAccessToken(context.Context) (string, error)
}

// PodcastNames is optional display enrichment. Never replay a batch, refresh
// after rejection, or turn a metadata failure into a failed queue listing.
func (c *Client) PodcastNames(ctx context.Context, episodes []UpNextEpisode) map[string]string {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := c.baseRequest(ctx, "/user/episodes", nil)
	if err != nil {
		return nil
	}
	if c.tokenSource != nil {
		source, ok := c.tokenSource.(resolvedTokenSource)
		if !ok {
			return nil
		}
		token, err := source.ResolvedAccessToken(ctx)
		if err != nil || token == "" {
			return nil
		}
		req.Header.Set("Authorization", "Bearer "+token)
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	cache := upnextcache.NewNameCache(c.http, req)
	names := cache.Lookup()
	// Earlier cache entries may contain unnormalized or invisible titles.
	for id, title := range names {
		names[id] = normalizePodcastName(title)
	}
	pairs := make(map[episodePair]bool)
	var shows, ids []byte
	for _, ep := range episodes {
		show := ep.PodcastKey()
		if names[show] != "" || !ValidEpisodeUUID(show) {
			continue
		}
		p := episodePair{show, ep.EpisodeKey()}
		if !ValidEpisodeUUID(p.episode) || pairs[p] {
			continue
		}
		pairs[p] = true
		// PodcastsEpisodesRequest uses parallel arrays in matching order.
		shows = protowire.AppendString(protowire.AppendTag(shows, requestPodcastUUIDs, protowire.BytesType), p.show)
		ids = protowire.AppendString(protowire.AppendTag(ids, requestEpisodeUUIDs, protowire.BytesType), p.episode)
	}
	if len(pairs) == 0 {
		return names
	}
	req.Body = io.NopCloser(io.MultiReader(bytes.NewReader(shows), bytes.NewReader(ids)))
	req.ContentLength = int64(len(shows) + len(ids))
	resp, err := c.send(req)
	if err != nil {
		return names
	}
	defer resp.Body.Close()
	const limit = 4 << 20
	if resp.StatusCode != http.StatusOK || len(resp.Header.Values("Content-Range")) != 0 || resp.ContentLength > limit {
		return names
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || len(data) > limit || len(resp.Trailer.Values("Content-Range")) != 0 {
		return names
	}
	found := decodePodcastNames(data, pairs)
	if len(found) == 0 {
		return names
	}
	if len(resp.Trailer) == 0 {
		cache.Merge(found, resp.Header)
	}
	if len(names) == 0 {
		return found
	}
	maps.Copy(names, found)
	return names
}

// Borrow the last title field from the row. Normalize only requested pairs.
func decodeEpisodeName(row []byte, lastShow string) (episodePair, []byte, bool) {
	var show, episode, title []byte
	ok := visitBytes(row, func(field protowire.Number, value []byte) bool {
		switch field {
		case episodeUUIDField:
			episode = value
		case podcastUUIDField:
			show = value
		case podcastTitleField:
			title = value
		}
		return true
	})
	if !ok || len(title) == 0 || len(show) == 0 || len(episode) == 0 {
		return episodePair{}, nil, ok
	}
	// Consecutive rows from the same podcast can share its normalized key.
	if string(show) != lastShow {
		lastShow = uuidKey(string(show))
	}
	return episodePair{lastShow, uuidKey(string(episode))}, title, true
}

func decodePodcastNames(data []byte, pairs map[episodePair]bool) map[string]string {
	found := make(map[string]string)
	conflicted := make(map[string]bool)
	var lastShow string
	ok := visitBytes(data, func(field protowire.Number, row []byte) bool {
		if field != responseEpisodes {
			return true
		}
		p, rawTitle, valid := decodeEpisodeName(row, lastShow)
		lastShow = p.show
		if !valid {
			return false
		}
		if len(rawTitle) == 0 || !pairs[p] || conflicted[p.show] {
			return true
		}
		prev, seen := found[p.show]
		if seen && string(rawTitle) == prev {
			return true
		}
		title := normalizePodcastName(string(rawTitle))
		if title == "" {
			return true
		}
		// Keep a conflict marked even if another row repeats the first title.
		if seen && prev != title {
			conflicted[p.show] = true
			delete(found, p.show)
			return true
		}
		found[p.show] = title
		return true
	})
	if !ok {
		return nil
	}
	return found
}

// Read only length-delimited fields of EpisodesResponse and EpisodeResponse.
// Skip unknown fields and reject a malformed batch even after valid rows.
func visitBytes(data []byte, visit func(protowire.Number, []byte) bool) bool {
	for len(data) > 0 {
		n, typ, k := protowire.ConsumeTag(data)
		if k < 0 || !n.IsValid() {
			return false
		}
		data = data[k:]
		// This schema has no groups. Skipping a group with ConsumeFieldValue
		// would bypass field-number validation for its nested tags.
		if typ == protowire.StartGroupType || typ == protowire.EndGroupType {
			return false
		}
		if typ == protowire.BytesType {
			value, size := protowire.ConsumeBytes(data)
			if size < 0 || !visit(n, value) {
				return false
			}
			data = data[size:]
		} else {
			size := protowire.ConsumeFieldValue(n, typ, data)
			if size < 0 {
				return false
			}
			data = data[size:]
		}
	}
	return true
}
