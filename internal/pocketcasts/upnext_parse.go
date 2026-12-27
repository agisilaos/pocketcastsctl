package pocketcasts

import (
	"encoding/json"
	"errors"
	"strings"
)

// ErrUnknownUpNextShape means valid JSON did not supply a readable queue.
// A malformed recognized queue cannot be replaced by unrelated episode metadata.
var ErrUnknownUpNextShape = errors.New("unknown Up Next response shape")

func parseUpNextSnapshot(raw []byte) UpNextSnapshot {
	if s, ok := readQueue(raw); ok {
		return s
	}
	return decodeQueue(raw)
}

// decodeQueue handles alternate schemas, malformed input, and JSON features
// outside the direct reader. Keep encoding/json errors and the original bytes.
func decodeQueue(raw []byte) UpNextSnapshot {
	s := UpNextSnapshot{raw: raw}
	var root any
	if err := json.Unmarshal(raw, &root); err != nil {
		s.ParseError = err
		return s
	}
	s.Progress = make(map[string]EpisodeProgress)
	entries, recognized := queueEntries(root)
	if recognized {
		if rows, ok := entries.([]any); ok {
			s.Episodes = make([]UpNextEpisode, 0, len(rows))
			for _, row := range rows {
				obj, _ := row.(map[string]any)
				ep := episodeFromObject(obj)
				if ep.UUID == "" || ep.Title == "" {
					s.Episodes = nil
					break
				}
				s.Episodes = append(s.Episodes, ep)
			}
		}
	}
	// A recognized envelope always determines membership, including an
	// empty or malformed queue. Other objects can still supply progress.
	search := queueSearch{progress: s.Progress, discover: !recognized}
	search.visit(root)
	if !recognized {
		s.Episodes = search.metadata
		if search.score > 0 {
			s.Episodes = make([]UpNextEpisode, 0, search.score)
			for _, item := range search.best {
				obj, _ := item.(map[string]any)
				if ep := episodeFromObject(obj); ep.UUID != "" && ep.Title != "" {
					s.Episodes = append(s.Episodes, ep)
				}
			}
		}
	}
	if s.Episodes == nil {
		s.ParseError = ErrUnknownUpNextShape
	}
	return s
}

func queueEntries(root any) (any, bool) {
	switch v := root.(type) {
	case []any:
		return v, true
	case map[string]any:
		if nested, ok := v["up_next"]; ok {
			obj, _ := nested.(map[string]any)
			return obj["episodes"], true
		}
		rows, ok := v["episodes"]
		return rows, ok
	}
	return nil, false
}

// Both readers report positive offsets only. A later repeat cannot resolve
// a conflict, regardless of traversal order.
func recordProgress(progress map[string]EpisodeProgress, id string, seconds int) {
	prior := progress[id]
	switch prior.State {
	case ProgressMissing:
		progress[id] = EpisodeProgress{State: ProgressSaved, Seconds: seconds}
	case ProgressSaved:
		if prior.Seconds != seconds {
			progress[id] = EpisodeProgress{State: ProgressConflict}
		}
	}
}

type queueSearch struct {
	progress map[string]EpisodeProgress
	offsets  map[string]float64
	discover bool
	best     []any
	score    int
	metadata []UpNextEpisode
	index    map[string]int
}

// For unknown envelopes, prefer the array with the most valid occurrences.
// Only merge loose metadata when no array contains any episodes.
func (q *queueSearch) visit(value any) {
	switch v := value.(type) {
	case []any:
		// Keep a reference to the best array. Sparse metadata arrays should
		// not reserve an episode struct for every unrelated element.
		if q.discover && len(v) > q.score {
			score := 0
			for _, item := range v {
				obj, ok := item.(map[string]any)
				if ok && episodeID(obj) != "" && episodeField(obj, "title", "episodeTitle", "episode_title") != "" {
					score++
				}
			}
			if score > q.score {
				q.best, q.score = v, score
			}
		}
		for _, child := range v {
			q.visit(child)
		}
	case map[string]any:
		if id := checkedEpisodeID(v); id != "" {
			q.recordEpisodeProgress(id, v)
		}
		if q.discover && q.score == 0 && episodeID(v) != "" {
			q.merge(episodeFromObject(v))
		}
		for _, child := range v {
			q.visit(child)
		}
	}
}

func (q *queueSearch) recordEpisodeProgress(id string, obj map[string]any) {
	var selected, positive float64
	var found bool
	for _, key := range [...]string{"playedUpTo", "played_up_to", "playedTo", "position"} {
		n, ok := obj[key].(float64)
		if !ok {
			continue
		}
		// Prefer explicit offsets over a generic position and check all
		// positive saved positions before truncating to whole seconds.
		if !found {
			selected, found = n, true
		}
		if key == "position" || n <= 0 {
			continue // A generic position can be a queue rank.
		}
		if positive > 0 && positive != n {
			q.progress[id] = EpisodeProgress{State: ProgressConflict}
			return
		}
		positive = n
	}
	if selected <= 0 || q.progress[id].State == ProgressConflict {
		return
	}
	// Keep the first offset at source precision even when the usable
	// resume point has already been truncated to whole seconds.
	if prior, ok := q.offsets[id]; ok {
		if prior != selected {
			q.progress[id] = EpisodeProgress{State: ProgressConflict}
		}
		return
	}
	if q.offsets == nil {
		q.offsets = make(map[string]float64)
	}
	q.offsets[id] = selected
	if seconds := int(selected); seconds > 0 {
		q.progress[id] = EpisodeProgress{State: ProgressSaved, Seconds: seconds}
	}
}

func (q *queueSearch) merge(ep UpNextEpisode) {
	if ep.Title == "" {
		return
	}
	if q.index == nil {
		q.index = make(map[string]int)
	}
	i, ok := q.index[ep.UUID]
	if !ok {
		q.index[ep.UUID] = len(q.metadata)
		q.metadata = append(q.metadata, ep)
		return
	}
	dst := &q.metadata[i]
	if dst.Podcast == "" {
		dst.Podcast = ep.Podcast
	}
	if dst.URL == "" {
		dst.URL = ep.URL
	}
	if dst.Published == "" {
		dst.Published = ep.Published
	}
}

func episodeFromObject(obj map[string]any) UpNextEpisode {
	return UpNextEpisode{
		UUID:      episodeID(obj),
		Title:     episodeField(obj, "title", "episodeTitle", "episode_title"),
		Podcast:   episodeField(obj, "podcast", "podcastUuid", "podcast_uuid"),
		Published: episodeField(obj, "published", "publishedAt", "published_at"),
		URL:       episodeField(obj, "url", "audioUrl", "audio_url"),
	}
}

func episodeField(obj map[string]any, keys ...string) string {
	for _, key := range keys {
		v := obj[key]
		if nested, ok := v.(map[string]any); ok {
			v = nested["uuid"]
		}
		if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}

var episodeIDKeys = [...]string{"uuid", "episodeUuid", "episode_uuid"}

func episodeID(obj map[string]any) string {
	id := episodeField(obj, episodeIDKeys[:]...)
	if !validEpisodeUUID(strings.TrimSpace(id)) {
		return ""
	}
	return id
}

var hexDigit = func() [256]bool {
	var table [256]bool
	for _, c := range "0123456789abcdefABCDEF" {
		table[c] = true
	}
	return table
}()

func hex4(s string) bool {
	return hexDigit[s[0]] && hexDigit[s[1]] && hexDigit[s[2]] && hexDigit[s[3]]
}

func validEpisodeUUID(s string) bool {
	return len(s) == 36 && s[8] == '-' && s[13] == '-' && s[18] == '-' && s[23] == '-' &&
		hex4(s) && hex4(s[4:]) && hex4(s[9:]) && hex4(s[14:]) && hex4(s[19:]) &&
		hex4(s[24:]) && hex4(s[28:]) && hex4(s[32:])
}
