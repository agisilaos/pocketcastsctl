package main

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"pocketcastsctl/internal/pocketcasts"
)

type periodStats struct {
	Period string `json:"period"`
	queueStats
	InvalidPublished int `json:"invalid_published"`
	MissingTitle     int `json:"missing_title"`
}

func queuePeriods(snapshot pocketcasts.UpNextSnapshot, page queuePage, period string, minCount, top int) []periodStats {
	type group struct {
		row             periodStats
		episodes, shows map[string]struct{}
	}
	groups := make(map[string]*group)
	for i := range page.indices() {
		ep := &snapshot.Episodes[i]
		date, state := publicationDate(ep.Published)
		key := state
		if state == "dated" {
			key = publicationPeriod(date, period, len(strings.TrimSpace(ep.Published)) == len(time.DateOnly))
			if key == "" {
				key = "date_only"
			}
		}
		g := groups[key]
		if g == nil {
			g = &group{row: periodStats{Period: key}, episodes: make(map[string]struct{}), shows: make(map[string]struct{})}
			groups[key] = g
		}
		g.row.addEntry(&snapshot, i, g.episodes)
		if id := ep.PodcastKey(); id != "" {
			g.shows[id] = struct{}{}
		} else {
			g.row.MissingShow++
		}
		if state == "invalid" {
			g.row.InvalidPublished++
		}
		if strings.TrimSpace(ep.Title) == "" {
			g.row.MissingTitle++
		}
	}
	rows := make([]periodStats, 0, len(groups))
	for _, g := range groups {
		row := g.row
		if row.Total < minCount {
			continue
		}
		row.Shows = len(g.shows)
		row.UniqueEpisodes = len(g.episodes)
		row.RepeatedEntries = row.Total - row.UniqueEpisodes
		rows = append(rows, row)
	}
	return rankQueueGroups(rows, top, func(r periodStats) (int, int) { return r.Total, r.FirstPosition })
}

func rankQueueGroups[T any](rows []T, top int, values func(T) (int, int)) []T {
	slices.SortFunc(rows, func(a, b T) int {
		ac, ap := values(a)
		bc, bp := values(b)
		if top > 0 && ac != bc {
			return cmp.Compare(bc, ac)
		}
		return cmp.Compare(ap, bp)
	})
	if top > 0 {
		return rows[:min(top, len(rows))]
	}
	return rows
}

type repeatStats struct {
	UUID              string `json:"uuid"`
	Total             int    `json:"total"`
	RepeatedEntries   int    `json:"repeated_entries"`
	FirstPosition     int    `json:"first_position"`
	LastPosition      int    `json:"last_position"`
	Positions         []int  `json:"positions"`
	AdjacentPairs     int    `json:"adjacent_pairs"`
	LongestRun        int    `json:"longest_run"`
	LargestGap        int    `json:"largest_gap"`
	TitleVariants     int    `json:"title_variants"`
	Shows             int    `json:"shows"`
	PublishedVariants int    `json:"published_variants"`
	MissingTitle      int    `json:"missing_title"`
	MissingShow       int    `json:"missing_show"`
	MissingAudioURL   int    `json:"missing_audio_url"`
	MissingPublished  int    `json:"missing_published"`
	Progress          string `json:"progress"`
	SavedSeconds      *int   `json:"saved_seconds"`
}

func queueRepeats(snapshot pocketcasts.UpNextSnapshot, page queuePage, minCount, top int) []repeatStats {
	groups := make(map[string][]int)
	for i := range page.indices() {
		id := snapshot.Episodes[i].EpisodeKey()
		groups[id] = append(groups[id], i+1)
	}
	rows := make([]repeatStats, 0)
	for id, positions := range groups {
		if len(positions) < max(2, minCount) {
			continue
		}
		r := repeatStats{UUID: strings.TrimSpace(snapshot.Episodes[positions[0]-1].UUID), Total: len(positions), RepeatedEntries: len(positions) - 1, Positions: positions, FirstPosition: positions[0], LastPosition: positions[len(positions)-1]}
		titles, shows, dates := map[string]struct{}{}, map[string]struct{}{}, map[string]struct{}{}
		run := 1
		for i, pos := range positions {
			ep := &snapshot.Episodes[pos-1]
			if i > 0 {
				gap := pos - positions[i-1] - 1
				r.LargestGap = max(r.LargestGap, gap)
				if gap == 0 {
					r.AdjacentPairs++
					run++
				} else {
					run = 1
				}
			}
			r.LongestRun = max(r.LongestRun, run)
			if title := strings.TrimSpace(ep.Title); title != "" {
				titles[title] = struct{}{}
			} else {
				r.MissingTitle++
			}
			if show := ep.PodcastKey(); show != "" {
				shows[show] = struct{}{}
			} else {
				r.MissingShow++
			}
			if date := strings.TrimSpace(ep.Published); date != "" {
				dates[date] = struct{}{}
			} else {
				r.MissingPublished++
			}
			if strings.TrimSpace(ep.URL) == "" {
				r.MissingAudioURL++
			}
		}
		r.TitleVariants, r.Shows, r.PublishedVariants = len(titles), len(shows), len(dates)
		progress := snapshot.Progress[id]
		r.Progress = progressLabel(progress.State)
		if progress.State == pocketcasts.ProgressSaved {
			r.SavedSeconds = &progress.Seconds
		}
		rows = append(rows, r)
	}
	return rankQueueGroups(rows, top, func(r repeatStats) (int, int) { return r.Total, r.FirstPosition })
}

func progressLabel(state pocketcasts.ProgressState) string {
	switch state {
	case pocketcasts.ProgressSaved:
		return "in_progress"
	case pocketcasts.ProgressConflict:
		return "conflict"
	default:
		return "unplayed"
	}
}

func (r periodStats) cells() []string {
	n := strconv.Itoa
	return []string{r.Period, n(r.Total), n(r.UniqueEpisodes), n(r.RepeatedEntries), n(r.Shows), n(r.MissingShow), n(r.Unplayed), n(r.InProgress), n(r.ConflictingProgress), n(r.MissingAudioURL), n(r.MissingPublished), n(r.FirstPosition), n(r.LastPosition), n(r.InvalidPublished), n(r.MissingTitle)}
}
func (r periodStats) summary() string {
	return fmt.Sprintf("%s  entries=%d distinct=%d shows=%d unplayed=%d in_progress=%d conflicts=%d", r.Period, r.Total, r.UniqueEpisodes, r.Shows, r.Unplayed, r.InProgress, r.ConflictingProgress)
}

func (r repeatStats) cells() []string {
	positions, _ := json.Marshal(r.Positions)
	seconds := ""
	if r.SavedSeconds != nil {
		seconds = strconv.Itoa(*r.SavedSeconds)
	}
	n := strconv.Itoa
	return []string{plainQueueField(r.UUID), n(r.Total), n(r.RepeatedEntries), n(r.FirstPosition), n(r.LastPosition), string(positions), n(r.AdjacentPairs), n(r.LongestRun), n(r.LargestGap), n(r.TitleVariants), n(r.Shows), n(r.PublishedVariants), n(r.MissingTitle), n(r.MissingShow), n(r.MissingAudioURL), n(r.MissingPublished), r.Progress, seconds}
}
func (r repeatStats) summary() string {
	return fmt.Sprintf("%s  copies=%d positions=%v progress=%s", displayField(r.UUID), r.Total, r.Positions, r.Progress)
}

type queueGroupRow interface {
	cells() []string
	summary() string
}

func printQueueGroups[T queueGroupRow](cli commandHost, rows []T, table *tableOptions, jsonOut, plain bool, empty string) int {
	if jsonOut {
		return cli.renderJSON(table.command, rows)
	}
	out := cli.checkedStdout()
	if plain {
		if err := table.writeHeader(out); err != nil {
			return cli.plainStatus(table.command, err)
		}
		for _, row := range rows {
			if err := table.writeRow(out, row.cells()...); err != nil {
				return cli.tableStatus(table, err)
			}
		}
		return cli.tableStatus(table, out.err)
	}
	if len(rows) == 0 {
		fmt.Fprintln(out, empty)
	}
	for _, row := range rows {
		if _, err := fmt.Fprintln(out, row.summary()); err != nil {
			break
		}
	}
	return cli.outputStatus(table.command, out.err)
}
