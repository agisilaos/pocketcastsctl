package main

import (
	"context"
	"fmt"
	"strings"

	"pocketcastsctl/internal/config"
	"pocketcastsctl/internal/pocketcasts"
	"pocketcastsctl/internal/upnextcache"
)

type queueStats struct {
	Total               int `json:"total"`
	UniqueEpisodes      int `json:"unique_episodes"`
	RepeatedEntries     int `json:"repeated_entries"`
	Shows               int `json:"shows"`
	MissingShow         int `json:"missing_show"`
	Unplayed            int `json:"unplayed"`
	InProgress          int `json:"in_progress"`
	ConflictingProgress int `json:"conflicting_progress"`
	MissingAudioURL     int `json:"missing_audio_url"`
	MissingPublished    int `json:"missing_published"`
	FirstPosition       int `json:"first_position"`
	LastPosition        int `json:"last_position"`
}

func (cli invocation) runQueueSummary(ctx context.Context, cfg config.Config, report string, args []string, serverModified string) int {
	fs := cli.commandFlags("queue api " + report)
	var filters listingFilters
	filters.register(fs)
	var table *tableOptions
	var top, minCount int
	jsonHelp, plainHelp := "print a JSON object with all counts and matching positions", "print a metric name and integer separated by a tab per line"
	period := "month"
	if report == "periods" {
		queueChoice(fs, "period", &period, periodChoices, "group by UTC publication period, default month")
	}
	if report != "stats" {
		table = registerTable(fs)
		fs.IntVar(&top, "top", 0, "show the N largest groups, breaking ties by first position")
		fs.IntVar(&minCount, "min-count", 0, "only include groups with at least this many entries")
		jsonHelp, plainHelp = "print an array of podcast groups", "print tab-separated podcast groups"
		if report != "shows" {
			jsonHelp, plainHelp = "print an array of groups", "print tab-separated groups"
		}
	}
	jsonOut := fs.Bool("json", false, jsonHelp)
	plain := fs.Bool("plain", false, plainHelp)
	if ok, code := cli.parseFlagsOrExit(fs, args); !ok {
		return code
	}
	if ok, code := cli.requireExactPositionalArgsOrExit(fs, 0); !ok {
		return code
	}
	if err := filters.validate(); err != nil {
		cli.errf("%s: %v\n", fs.Name(), err)
		return 2
	}
	if table != nil {
		if minCount < 0 || top < 0 {
			cli.errln(fs.Name() + ": --top and --min-count must be nonnegative")
			return 2
		}
		if err := table.selectRows(plain, *jsonOut); err != nil {
			cli.errf("%s: %v\n", fs.Name(), err)
			return 2
		}
	}
	if *jsonOut && *plain {
		cli.errln(fs.Name() + ": use only one of --json or --plain")
		return 2
	}
	ctx = upnextcache.ReadOnly(ctx, cfg, cli.listing)
	snapshot, err := fetchUpNextWithRetry(ctx, cli.newAuthenticatedClient(cfg), serverModified)
	if err != nil {
		cli.printQueueError(fs.Name()+" failed", err)
		return 1
	}
	if snapshot.RequireCompleteQueue() != nil {
		cli.errln(fs.Name() + ": could not read the Up Next queue. Use pocketcastsctl queue --raw to inspect the response.")
		return 1
	}
	page := filters.page(snapshot)
	switch report {
	case "shows":
		return printQueueGroups(cli.commandHost, queueShows(snapshot, page, minCount, top), table, *jsonOut, *plain, "No podcast groups matched.")
	case "periods":
		return printQueueGroups(cli.commandHost, queuePeriods(snapshot, page, period, minCount, top), table, *jsonOut, *plain, "No publication periods matched.")
	case "repeats":
		return printQueueGroups(cli.commandHost, queueRepeats(snapshot, page, minCount, top), table, *jsonOut, *plain, "No repeated episodes matched.")
	}
	stats := summarizeQueue(snapshot, page)
	if *jsonOut {
		return cli.renderJSON(fs.Name(), stats)
	}
	return cli.printQueueStats(stats, *plain)
}

func summarizeQueue(snapshot pocketcasts.UpNextSnapshot, page queuePage) queueStats {
	var s queueStats
	episodes := make(map[string]struct{})
	shows := make(map[string]struct{})
	for i := range page.indices() {
		s.addEntry(&snapshot, i, episodes)
		ep := &snapshot.Episodes[i]
		if show := ep.PodcastKey(); show == "" {
			s.MissingShow++
		} else {
			shows[show] = struct{}{}
		}
	}
	s.UniqueEpisodes = len(episodes)
	s.RepeatedEntries = s.Total - s.UniqueEpisodes
	s.Shows = len(shows)
	return s
}

func (s *queueStats) addEntry(snapshot *pocketcasts.UpNextSnapshot, i int, episodes map[string]struct{}) {
	ep := &snapshot.Episodes[i]
	if s.Total == 0 {
		s.FirstPosition = i + 1
	}
	s.LastPosition = i + 1
	s.Total++
	id := ep.EpisodeKey()
	episodes[id] = struct{}{}
	switch snapshot.Progress[id].State {
	case pocketcasts.ProgressMissing:
		s.Unplayed++
	case pocketcasts.ProgressSaved:
		s.InProgress++
	case pocketcasts.ProgressConflict:
		s.ConflictingProgress++
	}
	if strings.TrimSpace(ep.URL) == "" {
		s.MissingAudioURL++
	}
	if strings.TrimSpace(ep.Published) == "" {
		s.MissingPublished++
	}
}

func (cli commandHost) printQueueStats(s queueStats, plain bool) int {
	out := cli.checkedStdout()
	for _, row := range []struct {
		key, label string
		value      int
	}{
		{"total", "Entries", s.Total},
		{"unique_episodes", "Distinct episodes", s.UniqueEpisodes},
		{"repeated_entries", "Repeated entries", s.RepeatedEntries},
		{"shows", "Distinct shows", s.Shows},
		{"missing_show", "Missing podcast ID", s.MissingShow},
		{"unplayed", "No saved progress", s.Unplayed},
		{"in_progress", "In progress", s.InProgress},
		{"conflicting_progress", "Conflicting progress", s.ConflictingProgress},
		{"missing_audio_url", "Missing audio URL", s.MissingAudioURL},
		{"missing_published", "Missing publication date", s.MissingPublished},
		{"first_position", "First position", s.FirstPosition},
		{"last_position", "Last position", s.LastPosition},
	} {
		if plain {
			fmt.Fprintf(out, "%s\t%d\n", row.key, row.value)
		} else {
			fmt.Fprintf(out, "%-26s %d\n", row.label, row.value)
		}
		if out.err != nil {
			break
		}
	}
	return cli.outputStatus("queue api stats", out.err)
}
