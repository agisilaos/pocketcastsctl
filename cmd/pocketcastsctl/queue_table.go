package main

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"pocketcastsctl/internal/pocketcasts"
)

type occurrenceSpan struct{ count, first, last int }

// Counts and positions describe the snapshot even when only one page is displayed.
func queueFrequencies(episodes []pocketcasts.UpNextEpisode, columns []string) (map[string]occurrenceSpan, map[string]int) {
	var spans map[string]occurrenceSpan
	var shows map[string]int
	for _, name := range columns {
		switch name {
		case "occurrences", "is_repeat", "first_position", "last_position", "is_first", "is_last", "is_duplicate", "repeat_span":
			if spans == nil {
				spans = make(map[string]occurrenceSpan)
			}
		case "show_entries":
			shows = make(map[string]int)
		}
	}
	if spans == nil && shows == nil {
		return nil, nil
	}
	for i := range episodes {
		ep := &episodes[i]
		if spans != nil {
			id := ep.EpisodeKey()
			span := spans[id]
			if span.count == 0 {
				span.first = i + 1
			}
			span.count++
			span.last = i + 1
			spans[id] = span
		}
		if shows != nil {
			if key := ep.PodcastKey(); key != "" {
				shows[key]++
			}
		}
	}
	return spans, shows
}

func (cli commandHost) writeQueueTable(out *checkedWriter, t *tableOptions, snapshot *pocketcasts.UpNextSnapshot, positions []int) int {
	episodes := snapshot.Episodes
	var ids map[string]prefixMatch
	if slices.Contains(t.names, "id") {
		ids = displayedPrefixes(episodes, positions, false)
	}
	spans, shows := queueFrequencies(episodes, t.names)
	withProgress := slices.Contains(t.names, "progress") || slices.Contains(t.names, "saved_seconds")
	for _, pos := range positions {
		ep := &episodes[pos]
		var span occurrenceSpan
		var progress pocketcasts.EpisodeProgress
		if spans != nil || withProgress {
			key := ep.EpisodeKey()
			span = spans[key]
			if withProgress {
				progress = snapshot.Progress[key]
			}
		}
		var published time.Time
		var state string
		err := t.writeSelected(out, func(i int) string {
			switch t.names[i] {
			case "is_first":
				return strconv.FormatBool(span.first == pos+1)
			case "is_last":
				return strconv.FormatBool(span.last == pos+1)
			case "is_duplicate":
				return strconv.FormatBool(span.count > 1)
			case "repeat_span":
				return strconv.Itoa(span.last - span.first)
			case "has_show":
				return strconv.FormatBool(ep.PodcastKey() != "")
			case "has_title":
				return strconv.FormatBool(strings.TrimSpace(ep.Title) != "")
			case "position_from_end":
				return strconv.Itoa(len(episodes) - pos)
			case "publication_state", "published_day", "published_month", "published_year", "published_week", "published_weekday", "published_quarter", "published_hour":
				if state == "" {
					published, state = publicationDate(ep.Published)
				}
				if t.names[i] == "publication_state" {
					return state
				}
				if state != "dated" {
					return ""
				}
				return publicationPeriod(published, strings.TrimPrefix(t.names[i], "published_"), len(strings.TrimSpace(ep.Published)) == len(time.DateOnly))
			case "position":
				return strconv.Itoa(pos + 1)
			case "title":
				return plainQueueField(safeEpisodeTitle(*ep))
			case "id":
				return plainQueueField(listingID(ep.UUID, len(episodes), ids))
			case "date":
				return plainQueueField(queueDate(strings.TrimSpace(ep.Published)))
			case "uuid":
				return strings.TrimSpace(ep.UUID)
			case "podcast":
				return plainQueueField(strings.TrimSpace(ep.Podcast))
			case "published":
				return plainQueueField(ep.Published)
			case "progress":
				switch progress.State {
				case pocketcasts.ProgressSaved:
					return "in_progress"
				case pocketcasts.ProgressConflict:
					return "conflict"
				default:
					return "unplayed"
				}
			case "saved_seconds":
				if progress.State == pocketcasts.ProgressSaved {
					return strconv.Itoa(progress.Seconds)
				}
			case "has_audio":
				return strconv.FormatBool(strings.TrimSpace(ep.URL) != "")
			case "occurrences":
				return strconv.Itoa(span.count)
			case "is_repeat":
				return strconv.FormatBool(span.first < pos+1)
			case "first_position":
				return strconv.Itoa(span.first)
			case "last_position":
				return strconv.Itoa(span.last)
			case "show_entries":
				if count := shows[ep.PodcastKey()]; count > 0 {
					return strconv.Itoa(count)
				}
			}
			return ""
		})
		if err != nil {
			return cli.tableStatus(t, err)
		}
	}
	return 0
}
