package main

import (
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"pocketcastsctl/internal/pocketcasts"
)

type queueComparison struct {
	BeforeTotal      int                `json:"before_total"`
	AfterTotal       int                `json:"after_total"`
	Net              int                `json:"net"`
	Added            int                `json:"added"`
	Removed          int                `json:"removed"`
	Retained         int                `json:"retained"`
	NewEpisodes      int                `json:"new_episodes"`
	LostEpisodes     int                `json:"lost_episodes"`
	NewShows         int                `json:"new_shows"`
	LostShows        int                `json:"lost_shows"`
	AddedRepeats     int                `json:"added_repeats"`
	RemovedRepeats   int                `json:"removed_repeats"`
	Earlier          int                `json:"earlier"`
	Later            int                `json:"later"`
	Stationary       int                `json:"stationary"`
	RankChanged      int                `json:"rank_changed"`
	MetadataChanged  int                `json:"metadata_changed"`
	TitleChanged     int                `json:"title_changed"`
	AudioChanged     int                `json:"audio_changed"`
	ShowChanged      int                `json:"show_changed"`
	PublishedChanged int                `json:"published_changed"`
	Matched          int                `json:"matched"`
	Rows             []occurrenceChange `json:"rows"`
}

// Keep source strings out of the report, including episode IDs and signed URLs.
type occurrenceChange struct {
	State          string   `json:"state"`
	OldPosition    *int     `json:"old_position"`
	NewPosition    *int     `json:"new_position"`
	Shift          *int     `json:"shift"`
	RankShift      *int     `json:"rank_shift"`
	Changes        []string `json:"changes"`
	Copy           int      `json:"copy"`
	OldCopies      int      `json:"old_copies"`
	NewCopies      int      `json:"new_copies"`
	CopyDelta      int      `json:"copy_delta"`
	OldRank        *int     `json:"old_rank"`
	NewRank        *int     `json:"new_rank"`
	OldShowSize    *int     `json:"old_show_size"`
	NewShowSize    *int     `json:"new_show_size"`
	OldPublication string   `json:"old_publication"`
	NewPublication string   `json:"new_publication"`
	OldAudio       *bool    `json:"old_audio"`
	NewAudio       *bool    `json:"new_audio"`
	OldHasTime     *bool    `json:"old_has_time"`
	NewHasTime     *bool    `json:"new_has_time"`
}

type occurrenceKey struct {
	id   string
	copy int
}

type exportEntry struct {
	episode        pocketcasts.UpNextEpisode
	key            occurrenceKey
	position, rank int
}

type queueExport struct {
	entries       []exportEntry
	copies, shows map[string]int
}

// encoding/json accepts case aliases and otherwise silently overwrites the
// first value. Each comparison field must occur exactly once.
type exportField struct{ value *string }

func (f *exportField) UnmarshalJSON(data []byte) error {
	if f.value != nil {
		return fmt.Errorf("repeated export field")
	}
	if err := json.Unmarshal(data, &f.value); err != nil || f.value == nil {
		return fmt.Errorf("expected a string")
	}
	return nil
}

func readQueueExport(path string, input io.Reader) (queueExport, error) {
	if input == nil {
		file, err := os.Open(path)
		if err != nil {
			return queueExport{}, fmt.Errorf("cannot open export")
		}
		defer file.Close()
		input = file
	}
	var rows []struct{ UUID, Podcast, Published, Title, URL exportField }
	dec := json.NewDecoder(input)
	if dec.Decode(&rows) != nil || rows == nil || dec.Decode(new(json.RawMessage)) != io.EOF {
		return queueExport{}, fmt.Errorf("expected one JSON array from queue --json")
	}
	q := queueExport{entries: make([]exportEntry, len(rows)), copies: map[string]int{}, shows: map[string]int{}}
	for i, r := range rows {
		if r.UUID.value == nil || strings.TrimSpace(*r.UUID.value) == "" || r.Podcast.value == nil || r.Published.value == nil || r.Title.value == nil || r.URL.value == nil {
			return queueExport{}, fmt.Errorf("invalid row %d, use a full queue --json export", i+1)
		}
		ep := pocketcasts.UpNextEpisode{UUID: *r.UUID.value, Podcast: *r.Podcast.value, Published: *r.Published.value, Title: *r.Title.value, URL: *r.URL.value}
		id := ep.EpisodeKey()
		q.copies[id]++
		if show := ep.PodcastKey(); show != "" {
			q.shows[show]++
		}
		q.entries[i] = exportEntry{episode: ep, key: occurrenceKey{id, q.copies[id]}, position: i + 1}
	}
	return q, nil
}

func onlyIn(a, b map[string]int) int {
	count := 0
	for key := range a {
		if b[key] == 0 {
			count++
		}
	}
	return count
}

// Matching the nth occurrence of each ID avoids guessing which copy moved.
func compareExports(old, current queueExport, filter comparisonFilter) queueComparison {
	out := queueComparison{BeforeTotal: len(old.entries), AfterTotal: len(current.entries), Net: len(current.entries) - len(old.entries),
		NewEpisodes: onlyIn(current.copies, old.copies), LostEpisodes: onlyIn(old.copies, current.copies),
		NewShows: onlyIn(current.shows, old.shows), LostShows: onlyIn(old.shows, current.shows), Rows: []occurrenceChange{}}
	pairs := make(map[occurrenceKey]*exportEntry, len(old.entries))
	for i := range old.entries {
		e := &old.entries[i]
		if current.copies[e.key.id] >= e.key.copy {
			out.Retained++
			e.rank = out.Retained
			pairs[e.key] = e
		}
	}
	rank := 0
	for i := range current.entries {
		e := &current.entries[i]
		prior := pairs[e.key]
		if prior != nil {
			rank++
			e.rank = rank
		}
		out.addComparison(old, current, prior, e, filter)
	}
	for i := range old.entries {
		e := &old.entries[i]
		if pairs[e.key] == nil {
			out.addComparison(old, current, e, nil, filter)
		}
	}
	out.Matched = len(out.Rows)
	filter.sortRows(out.Rows)
	out.Rows = out.Rows[min(filter.offset, len(out.Rows)):]
	if filter.limit > 0 {
		out.Rows = out.Rows[:min(filter.limit, len(out.Rows))]
	}
	return out
}

func (q queueExport) details(entry *exportEntry) (position, showSize *int, publication string, hasTime, audio *bool) {
	if entry == nil {
		return nil, nil, "", nil, nil
	}
	ep := entry.episode
	if id := ep.PodcastKey(); id != "" {
		showSize = new(q.shows[id])
	}
	_, state, dateOnly := publicationDate(ep.Published)
	return new(entry.position), showSize, state, new(state == "dated" && !dateOnly), new(strings.TrimSpace(ep.URL) != "")
}

func (out *queueComparison) addComparison(old, current queueExport, a, b *exportEntry, filter comparisonFilter) {
	key := cmp.Or(a, b).key
	r := occurrenceChange{Copy: key.copy, OldCopies: old.copies[key.id], NewCopies: current.copies[key.id], Changes: []string{}}
	r.CopyDelta = r.NewCopies - r.OldCopies
	r.OldPosition, r.OldShowSize, r.OldPublication, r.OldHasTime, r.OldAudio = old.details(a)
	r.NewPosition, r.NewShowSize, r.NewPublication, r.NewHasTime, r.NewAudio = current.details(b)
	switch {
	case a == nil:
		r.State = "added"
		out.Added++
		if key.copy > 1 {
			out.AddedRepeats++
		}
	case b == nil:
		r.State = "removed"
		out.Removed++
		if key.copy > 1 {
			out.RemovedRepeats++
		}
	default:
		r.State = "retained"
		r.OldRank, r.NewRank = new(a.rank), new(b.rank)
		r.Shift = new(b.position - a.position)
		r.RankShift = new(b.rank - a.rank)
		switch {
		case *r.Shift < 0:
			out.Earlier++
		case *r.Shift > 0:
			out.Later++
		default:
			out.Stationary++
		}
		if *r.RankShift != 0 {
			out.RankChanged++
		}
		if a.episode.Title != b.episode.Title {
			r.Changes = append(r.Changes, "title")
			out.TitleChanged++
		}
		if a.episode.URL != b.episode.URL {
			r.Changes = append(r.Changes, "audio-url")
			out.AudioChanged++
		}
		if a.episode.PodcastKey() != b.episode.PodcastKey() {
			r.Changes = append(r.Changes, "show")
			out.ShowChanged++
		}
		if a.episode.Published != b.episode.Published {
			r.Changes = append(r.Changes, "published")
			out.PublishedChanged++
		}
		if len(r.Changes) > 0 {
			out.MetadataChanged++
		}
	}
	if filter.matches(r, a, b) {
		out.Rows = append(out.Rows, r)
	}
}
