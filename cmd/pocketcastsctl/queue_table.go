package main

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"pocketcastsctl/internal/pocketcasts"
)

func (cli commandHost) writeQueueTable(out *checkedWriter, t *tableOptions, snapshot *pocketcasts.UpNextSnapshot, positions []int) int {
	episodes := snapshot.Episodes
	var ids map[string]prefixMatch
	if slices.Contains(t.names, "id") {
		ids = displayedPrefixes(episodes, positions, false)
	}
	var shows map[string]int
	if slices.Contains(t.names, "show_entries") {
		shows = make(map[string]int)
		for i := range episodes {
			if id := episodes[i].PodcastKey(); id != "" {
				shows[id]++
			}
		}
	}
	withProgress := slices.Contains(t.names, "progress") || slices.Contains(t.names, "saved_seconds")
	writer := t.writer(out)
	for _, pos := range positions {
		ep := &episodes[pos]
		var progress pocketcasts.EpisodeProgress
		if withProgress {
			progress = snapshot.Progress[ep.EpisodeKey()]
		}
		var published time.Time
		var state string
		var dateOnly bool
		err := writer.writeRow(func(name string) string {
			switch name {
			case "has_show":
				return strconv.FormatBool(ep.PodcastKey() != "")
			case "position_from_end":
				return strconv.Itoa(len(episodes) - pos)
			case "has_time", "publication_state", "published_day", "published_month", "published_year", "published_week", "published_weekday", "published_quarter", "published_hour":
				if state == "" {
					published, state, dateOnly = publicationDate(ep.Published)
				}
				if name == "has_time" {
					return strconv.FormatBool(state == "dated" && !dateOnly)
				}
				if name == "publication_state" {
					return state
				}
				if state != "dated" {
					return ""
				}
				return publicationPeriod(published, strings.TrimPrefix(name, "published_"), dateOnly)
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
				return progressLabel(progress.State)
			case "saved_seconds":
				if progress.State == pocketcasts.ProgressSaved {
					return strconv.Itoa(progress.Seconds)
				}
			case "has_audio":
				return strconv.FormatBool(strings.TrimSpace(ep.URL) != "")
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
