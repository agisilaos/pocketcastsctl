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
	s, ok := readQueue(raw)
	if !ok {
		s = decodeQueue(raw)
	}
	reconcileEpisodePrivacy(s.Episodes)
	return s
}

// The public link identifies an episode, regardless of which row was selected.
func reconcileEpisodePrivacy(episodes []UpNextEpisode) {
	private := make(map[string]bool)
	for _, ep := range episodes {
		if ep.private {
			private[ep.EpisodeKey()] = true
		}
	}
	if len(private) == 0 {
		return
	}
	for i := range episodes {
		episodes[i].private = private[episodes[i].EpisodeKey()]
	}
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
	// Metadata alone must block the listing diagnostic without supplying queue positions.
	if s.Episodes == nil && !search.hasMetadata {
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
	progress    map[string]EpisodeProgress
	offsets     map[string]float64
	discover    bool
	hasMetadata bool
}

func (q *queueSearch) visit(value any) {
	switch v := value.(type) {
	case []any:
		for _, child := range v {
			q.visitChild(child)
		}
	case map[string]any:
		q.recordEpisodeProgress(v)
		if q.discover && !q.hasMetadata && episodeID(v) != "" {
			q.hasMetadata = episodeField(v, "title", "episodeTitle", "episode_title") != ""
		}
		for _, child := range v {
			q.visitChild(child)
		}
	}
}

func (q *queueSearch) visitChild(child any) {
	switch child.(type) {
	case []any, map[string]any:
		q.visit(child)
	}
}

func (q *queueSearch) recordEpisodeProgress(obj map[string]any) {
	var selected float64
	var hasExplicit, conflict bool
	for _, key := range [...]string{"playedUpTo", "played_up_to", "playedTo"} {
		n, ok := obj[key].(float64)
		if !ok {
			continue
		}
		hasExplicit = true
		if n <= 0 {
			continue
		}
		if selected > 0 && selected != n {
			conflict = true
			break
		}
		selected = n
	}
	// A generic position can be a queue rank. Even an explicit zero takes precedence.
	if !hasExplicit {
		selected, _ = obj["position"].(float64)
	}
	if selected <= 0 {
		return
	}
	id := checkedEpisodeID(obj)
	if id == "" {
		return
	}
	if conflict {
		q.progress[id] = EpisodeProgress{State: ProgressConflict}
		return
	}
	if q.progress[id].State == ProgressConflict {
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

func episodeFromObject(obj map[string]any) UpNextEpisode {
	podcast, _ := obj["podcast"].(map[string]any)
	return UpNextEpisode{
		private:   obj["isPrivate"] == true || obj["private"] == true || podcast["isPrivate"] == true || podcast["private"] == true,
		UUID:      episodeID(obj),
		Title:     episodeField(obj, "title", "episodeTitle", "episode_title"),
		Podcast:   episodeField(obj, "podcast", "podcastUuid", "podcast_uuid"),
		Published: episodeField(obj, "published", "publishedAt", "published_at"),
		URL:       episodeField(obj, "url", "audioUrl", "audio_url"),
	}
}

func episodeString(value any) string {
	if nested, ok := value.(map[string]any); ok {
		value = nested["uuid"]
	}
	s, _ := value.(string)
	return s
}

func episodeField(obj map[string]any, keys ...string) string {
	for _, key := range keys {
		if s := episodeString(obj[key]); s != "" && strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}

var episodeIDKeys = [...]string{"uuid", "episodeUuid", "episode_uuid"}

func episodeID(obj map[string]any) string {
	id := episodeField(obj, episodeIDKeys[:]...)
	if !ValidEpisodeUUID(strings.TrimSpace(id)) {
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

// ValidEpisodeUUID checks the full, hyphenated UUID format used by Up Next.
func ValidEpisodeUUID(s string) bool {
	return len(s) == 36 && s[8] == '-' && s[13] == '-' && s[18] == '-' && s[23] == '-' &&
		hex4(s) && hex4(s[4:]) && hex4(s[9:]) && hex4(s[14:]) && hex4(s[19:]) &&
		hex4(s[24:]) && hex4(s[28:]) && hex4(s[32:])
}
