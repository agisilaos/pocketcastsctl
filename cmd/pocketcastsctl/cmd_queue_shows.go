package main

import (
	"fmt"
	"text/tabwriter"

	"strconv"
	"strings"

	"pocketcastsctl/internal/pocketcasts"
)

type showStats struct {
	Podcast             string `json:"podcast"`
	Total               int    `json:"total"`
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
		podcast string
		metrics queueStats
	}
	groups := make(map[string]*group)
	for i := range page.indices() {
		ep := &snapshot.Episodes[i]
		id := ep.PodcastKey()
		g := groups[id]
		if g == nil {
			g = &group{podcast: strings.TrimSpace(ep.Podcast)}
			groups[id] = g
		}
		g.metrics.addEntry(&snapshot, i)
	}
	rows := make([]showStats, 0, len(groups))
	for _, g := range groups {
		m := g.metrics
		if m.Total < minCount {
			continue
		}
		rows = append(rows, showStats{Podcast: g.podcast, Total: m.Total,
			Unplayed: m.Unplayed, InProgress: m.InProgress, ConflictingProgress: m.ConflictingProgress,
			MissingAudioURL: m.MissingAudioURL, MissingPublished: m.MissingPublished,
			FirstPosition: m.FirstPosition, LastPosition: m.LastPosition})
	}
	return rankQueueGroups(rows, top, func(r showStats) (int, int) { return r.Total, r.FirstPosition })
}

func (r *showStats) cell(name string) string {
	switch name {
	case "podcast":
		return plainQueueField(r.Podcast)
	case "total":
		return strconv.Itoa(r.Total)
	case "unplayed":
		return strconv.Itoa(r.Unplayed)
	case "in_progress":
		return strconv.Itoa(r.InProgress)
	case "conflicting_progress":
		return strconv.Itoa(r.ConflictingProgress)
	case "missing_audio_url":
		return strconv.Itoa(r.MissingAudioURL)
	case "missing_published":
		return strconv.Itoa(r.MissingPublished)
	case "first_position":
		return strconv.Itoa(r.FirstPosition)
	case "last_position":
		return strconv.Itoa(r.LastPosition)
	}
	return ""
}

func (cli commandHost) printShowTable(rows []showStats, table *tableOptions) int {
	out := cli.checkedStdout()

	if err := table.writeHeader(out); err != nil {
		return cli.plainStatus(table.command, err)
	}
	writer := table.writer(out)
	for i := range rows {
		if err := writer.writeRow(rows[i].cell); err != nil {
			return cli.tableStatus(table, err)
		}
	}
	return cli.tableStatus(table, out.err)
}

func (cli commandHost) printShowSummary(rows []showStats, names map[string]string) int {
	out := cli.checkedStdout()
	if len(rows) == 0 {
		fmt.Fprintln(out, "No podcast groups matched.")
		return cli.outputStatus("queue shows", out.err)
	}
	tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "Podcast\tEntries\tIn progress")
	for _, row := range rows {
		name := names[strings.ToLower(row.Podcast)]
		if name == "" {
			name = queueText(row.Podcast, "(missing podcast ID)")
		}
		var issues []string
		if row.ConflictingProgress > 0 {
			issues = append(issues, fmt.Sprintf("%d conflicting", row.ConflictingProgress))
		}
		if row.MissingAudioURL > 0 {
			issues = append(issues, fmt.Sprintf("%d missing audio", row.MissingAudioURL))
		}
		if row.MissingPublished > 0 {
			issues = append(issues, fmt.Sprintf("%d undated", row.MissingPublished))
		}
		fmt.Fprintf(tw, "%s\t%d\t%d", displayField(name), row.Total, row.InProgress)
		if len(issues) > 0 {
			fmt.Fprint(tw, "\t", strings.Join(issues, ", "))
		}
		fmt.Fprintln(tw)
	}
	if err := tw.Flush(); err != nil {
		return cli.outputStatus("queue shows", err)
	}
	return cli.outputStatus("queue shows", out.err)
}
