package main

import (
	"slices"
	"strings"
	"unicode"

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
	return collapseFields(s, func(r rune) bool {
		return r == '\t' || r == '\r' || r == '\n'
	})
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
	rows := make([]queueOccurrence, len(eps))
	for i, ep := range eps {
		rows[i] = playbackOccurrence(ep, i)
	}
	return rows
}

func playbackOccurrence(ep pocketcasts.UpNextEpisode, i int) queueOccurrence {
	ep.UUID = strings.TrimSpace(ep.UUID)
	return queueOccurrence{Episode: ep, QueueIndex: i}
}

// Use the smallest rune in each EqualFold class. Lowercasing alone
// can hide a second match (for example, Greek σ and ς).
func foldTitle(s string) string {
	if printableASCII(s) {
		return strings.ToUpper(s)
	}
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

func containsTitle(title, folded string) bool {
	return strings.Contains(title, folded) || strings.Contains(foldTitle(title), folded)
}

func limitedCount(count, limit int) int {
	if limit > 0 {
		return min(count, limit)
	}
	return count
}

// Keep original positions for selectors. A contiguous run can borrow the
// input, including a single match near the end of a large queue.
func titleMatches(rows []queueOccurrence, search string, limit int) []queueOccurrence {
	search = foldTitle(strings.TrimSpace(search))
	if search == "" {
		return rows[:limitedCount(len(rows), limit)]
	}
	start := -1
	var matches []queueOccurrence
	for i := range rows {
		if !containsTitle(rows[i].Episode.Title, search) {
			continue
		}
		if start < 0 {
			start = i
		}
		if start+len(matches) == i {
			matches = rows[start : i+1 : i+1]
		} else {
			matches = append(matches, rows[i])
		}
		if len(matches) == limit {
			break
		}
	}
	return matches
}

func pickerCandidates(snapshot pocketcasts.UpNextSnapshot, search string) []queueOccurrence {
	page := (listingFilters{search: search}).page(snapshot)
	if page.match == nil {
		return playbackOccurrences(snapshot.Episodes)
	}
	indices := slices.Collect(page.indices())
	rows := make([]queueOccurrence, len(indices))
	for i, index := range indices {
		rows[i] = playbackOccurrence(snapshot.Episodes[index], index)
	}
	return rows
}

func safeEpisodeTitle(ep pocketcasts.UpNextEpisode) string {
	title := strings.TrimSpace(ep.Title)
	if title == "" {
		return "(untitled)"
	}
	return title
}

func shortUUID(id string) string {
	id = strings.TrimSpace(id)
	if len(id) <= shortIDLength {
		return id
	}
	return id[:shortIDLength]
}
