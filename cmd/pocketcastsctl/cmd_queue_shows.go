package main

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"pocketcastsctl/internal/pocketcasts"
)

type showStats struct {
	Podcast             string `json:"podcast"`
	Total               int    `json:"total"`
	UniqueEpisodes      int    `json:"unique_episodes"`
	RepeatedEntries     int    `json:"repeated_entries"`
	Unplayed            int    `json:"unplayed"`
	InProgress          int    `json:"in_progress"`
	ConflictingProgress int    `json:"conflicting_progress"`
	MissingAudioURL     int    `json:"missing_audio_url"`
	MissingPublished    int    `json:"missing_published"`
	FirstPosition       int    `json:"first_position"`
	LastPosition        int    `json:"last_position"`
}

func queueShows(snapshot pocketcasts.UpNextSnapshot, page queuePage, minCount, top int) []showStats {
	type group struct {
		podcast  string
		metrics  queueStats
		episodes map[string]struct{}
	}
	groups := make(map[string]*group)
	for i := range page.indices() {
		ep := &snapshot.Episodes[i]
		id := ep.PodcastKey()
		g := groups[id]
		if g == nil {
			g = &group{podcast: strings.TrimSpace(ep.Podcast), episodes: make(map[string]struct{})}
			groups[id] = g
		}
		g.metrics.addEntry(&snapshot, i, g.episodes)
	}
	rows := make([]showStats, 0, len(groups))
	for _, g := range groups {
		m := g.metrics
		if m.Total < minCount {
			continue
		}
		rows = append(rows, showStats{Podcast: g.podcast, Total: m.Total,
			UniqueEpisodes: len(g.episodes), RepeatedEntries: m.Total - len(g.episodes),
			Unplayed: m.Unplayed, InProgress: m.InProgress, ConflictingProgress: m.ConflictingProgress,
			MissingAudioURL: m.MissingAudioURL, MissingPublished: m.MissingPublished,
			FirstPosition: m.FirstPosition, LastPosition: m.LastPosition})
	}
	slices.SortFunc(rows, func(a, b showStats) int {
		if top > 0 && a.Total != b.Total {
			return cmp.Compare(b.Total, a.Total)
		}
		return cmp.Compare(a.FirstPosition, b.FirstPosition)
	})
	if top > 0 {
		return rows[:min(top, len(rows))]
	}
	return rows
}

func (cli commandHost) printQueueShows(rows []showStats, table *tableOptions, plain bool) int {
	out := cli.checkedStdout()
	if plain {
		if err := table.writeHeader(out); err != nil {
			return cli.plainStatus("queue api shows", err)
		}
		for _, r := range rows {
			if err := table.writeRow(out, plainQueueField(r.Podcast),
				strconv.Itoa(r.Total),
				strconv.Itoa(r.UniqueEpisodes),
				strconv.Itoa(r.RepeatedEntries),
				strconv.Itoa(r.Unplayed),
				strconv.Itoa(r.InProgress),
				strconv.Itoa(r.ConflictingProgress),
				strconv.Itoa(r.MissingAudioURL),
				strconv.Itoa(r.MissingPublished),
				strconv.Itoa(r.FirstPosition),
				strconv.Itoa(r.LastPosition)); err != nil {
				break
			}
		}
		return cli.plainStatus("queue api shows", out.err)
	}
	if len(rows) == 0 {
		fmt.Fprintln(out, "No podcast groups matched.")
	}
	for _, r := range rows {
		name := displayField(r.Podcast)
		if name == "" {
			name = "(missing podcast ID)"
		}
		if _, err := fmt.Fprintf(out, "%s  entries=%d distinct=%d repeats=%d unplayed=%d in_progress=%d conflicts=%d missing_audio=%d undated=%d first=%d last=%d\n", name, r.Total, r.UniqueEpisodes, r.RepeatedEntries, r.Unplayed, r.InProgress, r.ConflictingProgress, r.MissingAudioURL, r.MissingPublished, r.FirstPosition, r.LastPosition); err != nil {
			break
		}
	}
	return cli.outputStatus("queue api shows", out.err)
}
