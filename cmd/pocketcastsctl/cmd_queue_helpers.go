package main

import (
	"cmp"
	"slices"
	"strings"
	"time"
	"unicode"

	"pocketcastsctl/internal/browsercontrol"
	"pocketcastsctl/internal/pocketcasts"
)

func (cli commandHost) renderEpisodeUUIDs(command string, uuids ...string) int {
	for _, uuid := range uuids {
		if err := cli.writeLine(uuid); err != nil {
			cli.errf("%s: failed to write episode UUID: %v\n", command, err)
			return 1
		}
	}
	return 0
}

// Reserve tabs and line breaks for the row format. Preserve ordinary spaces.
func plainQueueField(s string) string {
	if !strings.ContainsAny(s, "\t\r\n") {
		return s
	}
	fields := strings.FieldsFunc(s, func(r rune) bool {
		return r == '\t' || r == '\r' || r == '\n'
	})
	return strings.Join(fields, " ")
}

type queueOccurrence struct {
	Episode    pocketcasts.UpNextEpisode
	QueueIndex int // zero-based position in the original queue
}

func queueOccurrences(eps []pocketcasts.UpNextEpisode) []queueOccurrence {
	occurrences := make([]queueOccurrence, len(eps))
	for i, ep := range eps {
		occurrences[i] = queueOccurrence{Episode: ep, QueueIndex: i}
	}
	return occurrences
}

// Keep the wire spelling in JSON listings, but use clean IDs for picker
// output, player URLs and local playback state.
func playbackOccurrences(eps []pocketcasts.UpNextEpisode) []queueOccurrence {
	rows := queueOccurrences(eps)
	for i := range rows {
		rows[i].Episode.UUID = strings.TrimSpace(rows[i].Episode.UUID)
	}
	return rows
}

// Use the smallest rune in each EqualFold class. Lowercasing alone
// can hide a second match (for example, Greek σ and ς).
func foldTitle(s string) string {
	return strings.Map(func(r rune) rune {
		if r <= unicode.MaxASCII {
			if 'a' <= r && r <= 'z' {
				return r - 'a' + 'A'
			}
			return r
		}
		smallest := r
		for next := unicode.SimpleFold(r); next != r; next = unicode.SimpleFold(next) {
			smallest = min(smallest, next)
		}
		return smallest
	}, s)
}

func filterQueueOccurrences(occurrences []queueOccurrence, search string) []queueOccurrence {
	search = foldTitle(strings.TrimSpace(search))
	if search == "" {
		return occurrences
	}
	out := make([]queueOccurrence, 0, len(occurrences))
	for _, occurrence := range occurrences {
		if strings.Contains(foldTitle(occurrence.Episode.Title), search) {
			out = append(out, occurrence)
		}
	}
	return out
}

func applyQueueOccurrenceFilters(
	occurrences []queueOccurrence,
	progress map[string]pocketcasts.EpisodeProgress,
	filters pickerFilters,
) []queueOccurrence {
	occurrences = filterQueueOccurrences(occurrences, filters.search)
	if filters.unplayed || filters.inProgress {
		filtered := make([]queueOccurrence, 0, len(occurrences))
		for _, occurrence := range occurrences {
			state := progress[occurrence.Episode.EpisodeKey()].State
			if filters.unplayed && state != pocketcasts.ProgressMissing {
				continue
			}
			if filters.inProgress && state != pocketcasts.ProgressSaved {
				continue
			}
			filtered = append(filtered, occurrence)
		}
		occurrences = filtered
	}
	if filters.recent {
		occurrences = sortQueueOccurrencesByPublishedRecent(occurrences)
	}
	if filters.limit > 0 && filters.limit < len(occurrences) {
		occurrences = occurrences[:filters.limit]
	}
	return occurrences
}

func sortQueueOccurrencesByPublishedRecent(occurrences []queueOccurrence) []queueOccurrence {
	// Parse once per row. Sort the keys so large episode records move only once.
	type key struct {
		date  time.Time
		index int
		valid bool
	}
	keys := make([]key, len(occurrences))
	for i, row := range occurrences {
		raw := strings.TrimSpace(row.Episode.Published)
		keys[i].index = i
		if raw != "" {
			date, err := time.Parse(time.RFC3339, raw)
			keys[i].date, keys[i].valid = date, err == nil
		}
	}
	slices.SortFunc(keys, func(a, b key) int {
		if a.valid != b.valid {
			if a.valid {
				return -1
			}
			return 1
		}
		// Preserve queue order for ties and undated episodes.
		if a.valid {
			return cmp.Or(b.date.Compare(a.date), cmp.Compare(a.index, b.index))
		}
		return cmp.Compare(a.index, b.index)
	})
	out := make([]queueOccurrence, len(keys))
	for i, k := range keys {
		out[i] = occurrences[k.index]
	}
	return out
}

type webQueueRow struct {
	browsercontrol.QueueItem
	number int
}

func filterQueueItems(items []browsercontrol.QueueItem, search string) []webQueueRow {
	search = foldTitle(strings.TrimSpace(search))
	out := make([]webQueueRow, 0, len(items))
	for i, it := range items {
		if search == "" || strings.Contains(foldTitle(it.Title), search) {
			out = append(out, webQueueRow{QueueItem: it, number: i + 1})
		}
	}
	return out
}
