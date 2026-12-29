package main

import (
	"cmp"
	"iter"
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

// Filter the snapshot before projecting picker rows. Only recent order
// requires inspecting matches beyond the requested limit.
func pickerCandidates(snapshot pocketcasts.UpNextSnapshot, filters pickerFilters) []queueOccurrence {
	search := foldTitle(strings.TrimSpace(filters.search))
	byProgress := (filters.unplayed || filters.inProgress) && len(snapshot.Progress) > 0
	if filters.inProgress && len(snapshot.Progress) == 0 {
		return nil
	}
	limit := len(snapshot.Episodes)
	if !filters.recent {
		limit = limitedCount(limit, filters.limit)
	}
	if !byProgress && search == "" && !filters.recent {
		return playbackOccurrences(snapshot.Episodes[:limit])
	}
	capacity := limit
	if search != "" || byProgress {
		capacity = min(capacity, 32)
	}
	rows := make([]queueOccurrence, 0, capacity)
	for i := range snapshot.Episodes {
		ep := &snapshot.Episodes[i]
		if byProgress {
			state := snapshot.Progress[ep.EpisodeKey()].State
			if filters.unplayed && state != pocketcasts.ProgressMissing || filters.inProgress && state != pocketcasts.ProgressSaved {
				continue
			}
		}
		if search != "" && !containsTitle(ep.Title, search) {
			continue
		}
		rows = append(rows, playbackOccurrence(*ep, i))
		if len(rows) == limit {
			break
		}
	}
	if filters.recent {
		return sortQueueOccurrencesByPublishedRecent(rows, filters.limit)
	}
	return rows
}

func sortQueueOccurrencesByPublishedRecent(occurrences []queueOccurrence, limit int) []queueOccurrence {
	if len(occurrences) < 2 {
		return occurrences
	}
	// Parse once per row. Sort the keys so large episode records move only once.
	type key struct {
		date  time.Time
		index int
		valid bool
	}
	compare := func(a, b key) int {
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
	}
	// One newest result only needs a running winner. Retain the previous
	// parsed date separately so adjacent identical timestamps share work.
	var keys []key
	if limit != 1 {
		keys = make([]key, len(occurrences))
	}
	var previous string
	var current, best key
	for i := range occurrences {
		raw := strings.TrimSpace(occurrences[i].Episode.Published)
		if raw != previous {
			current = key{}
			if raw != "" {
				date, err := time.Parse(time.RFC3339, raw)
				current.date, current.valid = date, err == nil
			}
			previous = raw
		}
		current.index = i
		if limit != 1 {
			keys[i] = current
		} else if i == 0 || compare(current, best) < 0 {
			best = current
		}
	}
	if limit == 1 {
		return occurrences[best.index : best.index+1]
	}
	count := limitedCount(len(keys), limit)
	if slices.IsSortedFunc(keys, compare) {
		return occurrences[:count]
	}
	slices.SortFunc(keys, compare)
	out := make([]queueOccurrence, count)
	for i, k := range keys[:count] {
		out[i] = occurrences[k.index]
	}
	return out
}

type webQueueRow struct {
	browsercontrol.QueueItem
	number int
}

// Keep original tab positions and let a failed write stop the search.
func filterQueueItems(items []browsercontrol.QueueItem, search string, limit int) iter.Seq[webQueueRow] {
	search = foldTitle(strings.TrimSpace(search))
	return func(yield func(webQueueRow) bool) {
		left := limitedCount(len(items), limit)
		for i := range items {
			if search != "" && !containsTitle(items[i].Title, search) {
				continue
			}
			left--
			if !yield(webQueueRow{QueueItem: items[i], number: i + 1}) || left == 0 {
				return
			}
		}
	}
}
