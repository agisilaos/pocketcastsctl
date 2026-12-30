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
	if report == "shows" {
		table = registerTable(fs)
		fs.IntVar(&top, "top", 0, "show the N largest groups, breaking ties by first position")
		fs.IntVar(&minCount, "min-count", 0, "only include groups with at least this many entries")
		jsonHelp, plainHelp = "print an array of podcast groups", "print tab-separated podcast groups"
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
	client := cli.newAuthenticatedClient(cfg)
	snapshot, err := fetchUpNextWithRetry(ctx, client, serverModified)
	if err != nil {
		cli.printQueueError(fs.Name()+" failed", err)
		return 1
	}
	if snapshot.RequireCompleteQueue() != nil {
		cli.errln(fs.Name() + ": could not read the Up Next queue. Use pocketcastsctl queue --raw to inspect the response.")
		return 1
	}
	page := filters.page(snapshot)
	if report == "shows" {
		rows := queueShows(snapshot, page, minCount, top)
		if *jsonOut {
			return cli.renderJSON(fs.Name(), rows)
		}
		if *plain {
			return cli.printShowTable(rows, table)
		}
		var visible []pocketcasts.UpNextEpisode
		for _, row := range rows {
			if row.Podcast != "" {
				visible = append(visible, snapshot.Episodes[row.FirstPosition-1])
			}
		}
		var names map[string]string
		if len(visible) > 0 {
			names = client.PodcastNames(ctx, visible)
		}
		return cli.printShowSummary(rows, names)
	}
	stats := summarizeQueue(snapshot, page)
	if *jsonOut {
		return cli.renderJSON(fs.Name(), stats)
	}
	return cli.printQueueStats(stats, *plain, page.match != nil || filters.limit > 0 || filters.offset > 0)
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

func counted(n int, singular, plural string) string {
	if n == 1 {
		return "1 " + singular
	}
	return fmt.Sprintf("%d %s", n, plural)
}

func (cli commandHost) printQueueStats(s queueStats, plain, positions bool) int {
	out := cli.checkedStdout()
	if !plain {
		fmt.Fprintf(out, "Up Next: %s from %s\n", counted(s.Total, "entry", "entries"), counted(s.Shows, "show", "shows"))
		fmt.Fprintf(out, "%s · %s\n", counted(s.UniqueEpisodes, "distinct episode", "distinct episodes"), counted(s.RepeatedEntries, "repeat", "repeats"))
		fmt.Fprintf(out, "Progress by entry: %d in progress · %d without saved progress\n", s.InProgress, s.Unplayed)
		if positions && s.Total > 0 {
			fmt.Fprintf(out, "First position: %d · Last position: %d\n", s.FirstPosition, s.LastPosition)
		}
	}
	for _, row := range []struct {
		key, label string
		value      int
	}{
		{"total", "", s.Total},
		{"unique_episodes", "", s.UniqueEpisodes},
		{"repeated_entries", "", s.RepeatedEntries},
		{"shows", "", s.Shows},
		{"missing_show", "Missing podcast ID", s.MissingShow},
		{"unplayed", "", s.Unplayed},
		{"in_progress", "", s.InProgress},
		{"conflicting_progress", "Conflicting progress", s.ConflictingProgress},
		{"missing_audio_url", "Missing audio URL", s.MissingAudioURL},
		{"missing_published", "Missing publication date", s.MissingPublished},
		{"first_position", "", s.FirstPosition},
		{"last_position", "", s.LastPosition},
	} {
		if plain {
			fmt.Fprintf(out, "%s\t%d\n", row.key, row.value)
		} else if row.value > 0 && row.label != "" {
			fmt.Fprintf(out, "%s: %d\n", row.label, row.value)
		}
		if out.err != nil {
			break
		}
	}
	return cli.outputStatus("queue api stats", out.err)
}
