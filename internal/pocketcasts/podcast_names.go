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
	if !utf8.ValidString(title) {
		return ""
	}
	visible := false
	words := strings.FieldsFunc(title, func(r rune) bool {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return true
		}
		// Braille Pattern Blank is a graphic symbol but has no raised dots.
		if r != '\u2800' && unicode.IsGraphic(r) && !unicode.IsMark(r) && !unicode.Is(unicode.Other_Default_Ignorable_Code_Point, r) {
			visible = true
		}
		return false
	})
	if !visible {
		return ""
	}
	return strings.Join(words, " ")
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
		p := episodePair{ep.PodcastKey(), ep.EpisodeKey()}
		if names[p.show] != "" || !validEpisodeUUID(p.show) || !validEpisodeUUID(p.episode) || pairs[p] {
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
	body := append(shows, ids...)
	req.Body = io.NopCloser(bytes.NewReader(body))
	req.ContentLength = int64(len(body))
	resp, err := c.send(req)
	if err != nil {
		return names
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Range") != "" {
		return names
	}
	const limit = 4 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || len(data) > limit {
		return names
	}
	found := decodePodcastNames(data, pairs)
	if len(resp.Trailer) == 0 {
		cache.Merge(found, resp.Header)
	}
	if len(names) == 0 && found != nil {
		return found
	}
	maps.Copy(names, found)
	return names
}

// Borrow the last title field from the row. Normalize only requested pairs.
func decodeEpisodeName(row []byte) (episodePair, []byte, bool) {
	var p episodePair
	var title []byte
	ok := visitBytes(row, func(field protowire.Number, value []byte) bool {
		switch field {
		case episodeUUIDField:
			p.episode = uuidKey(string(value))
		case podcastUUIDField:
			p.show = uuidKey(string(value))
		case podcastTitleField:
			title = value
		}
		return true
	})
	return p, title, ok
}

func decodePodcastNames(data []byte, pairs map[episodePair]bool) map[string]string {
	found := make(map[string]string)
	conflicted := make(map[string]bool)
	ok := visitBytes(data, func(field protowire.Number, row []byte) bool {
		if field != responseEpisodes {
			return true
		}
		p, rawTitle, valid := decodeEpisodeName(row)
		if !valid {
			return false
		}
		if !pairs[p] || conflicted[p.show] {
			return true
		}
		title := normalizePodcastName(string(rawTitle))
		if title == "" {
			return true
		}
		// Keep a conflict marked even if another row repeats the first title.
		if prev, seen := found[p.show]; seen && prev != title {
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
