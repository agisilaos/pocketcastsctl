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

func (cli invocation) runQueueStats(ctx context.Context, cfg config.Config, args []string, serverModified string) int {
	fs := cli.commandFlags("queue api stats")
	var filters listingFilters
	filters.register(fs)
	jsonOut := fs.Bool("json", false, "print a JSON object with all counts and matching positions")
	plain := fs.Bool("plain", false, "print a metric name and integer separated by a tab per line")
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
	if *jsonOut && *plain {
		cli.errln("queue api stats: use only one of --json or --plain")
		return 2
	}
	ctx = upnextcache.ReadOnly(ctx, cfg, cli.listing)
	snapshot, err := fetchUpNextWithRetry(ctx, cli.newAuthenticatedClient(cfg), serverModified)
	if err != nil {
		cli.printQueueError("queue api stats failed", err)
		return 1
	}
	if snapshot.RequireCompleteQueue() != nil {
		cli.errln("queue api stats: could not read the Up Next queue. Use pocketcastsctl queue --raw to inspect the response.")
		return 1
	}
	stats := summarizeQueue(snapshot, filters.page(snapshot))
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
		ep := &snapshot.Episodes[i]
		if s.Total == 0 {
			s.FirstPosition = i + 1
		}
		s.LastPosition = i + 1
		s.Total++
		id := ep.EpisodeKey()
		episodes[id] = struct{}{}
		if show := ep.PodcastKey(); show == "" {
			s.MissingShow++
		} else {
			shows[show] = struct{}{}
		}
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
	s.UniqueEpisodes = len(episodes)
	s.RepeatedEntries = s.Total - s.UniqueEpisodes
	s.Shows = len(shows)
	return s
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
