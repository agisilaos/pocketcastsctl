package main

import (
	"fmt"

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
	return rankQueueGroups(rows, top, func(r showStats) (int, int) { return r.Total, r.FirstPosition })
}

func (r showStats) cells() []string {
	n := strconv.Itoa
	return []string{plainQueueField(r.Podcast), n(r.Total), n(r.UniqueEpisodes), n(r.RepeatedEntries), n(r.Unplayed), n(r.InProgress), n(r.ConflictingProgress), n(r.MissingAudioURL), n(r.MissingPublished), n(r.FirstPosition), n(r.LastPosition)}
}
func (r showStats) summary() string {
	name := displayField(r.Podcast)
	if name == "" {
		name = "(missing podcast ID)"
	}
	return fmt.Sprintf("%s  entries=%d distinct=%d repeats=%d unplayed=%d in_progress=%d conflicts=%d missing_audio=%d undated=%d first=%d last=%d", name, r.Total, r.UniqueEpisodes, r.RepeatedEntries, r.Unplayed, r.InProgress, r.ConflictingProgress, r.MissingAudioURL, r.MissingPublished, r.FirstPosition, r.LastPosition)
}
