package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"pocketcastsctl/internal/authutil"
	"pocketcastsctl/internal/config"
	"pocketcastsctl/internal/pocketcasts"
	"pocketcastsctl/internal/upnextcache"
)

func runContinue(args []string, cfg config.Config) int {
	fs := flag.NewFlagSet("continue", flag.ContinueOnError)
	local := fs.Bool("local", false, "continue locally with mpv instead of the Web Player")
	dry := fs.Bool("dry-run", false, "list unfinished episodes and saved positions without starting playback")
	web := newWebControlFlags(cfg)
	web.register(fs)
	base := fs.String("web-base", "https://play.pocketcasts.com", "web player base URL")
	if ok, code := parseFlagsOrExit(fs, args); !ok {
		return code
	}
	if ok, code := requireNoPositionalArgsOrExit(fs, "usage: "+usageText["continue"]); !ok {
		return code
	}
	if *local {
		conflict := false
		fs.Visit(func(f *flag.Flag) {
			if f.Name != "local" && f.Name != "dry-run" {
				conflict = true
			}
		})
		if conflict {
			fmt.Fprintln(os.Stderr, "continue: --local cannot be combined with browser options")
			return 2
		}
	}

	client, _ := newAuthenticatedClient(cfg)
	rows, progress, err := loadContinueCandidates(client)
	if err != nil {
		return reportContinueError(err)
	}
	if len(rows) == 0 {
		fmt.Fprintln(os.Stderr, "continue: no unfinished episodes with saved progress in Up Next")
		return 1
	}
	if *dry {
		route := "Web Player"
		if *local {
			route = "local audio (requires mpv)"
		}
		fmt.Printf("dry-run: continue with %s\n", route)
		printContinueRows(os.Stdout, rows, progress)
		return 0
	}
	chosen := rows[0]
	if len(rows) > 1 {
		printContinueRows(os.Stderr, rows, progress)
		if !playbackTerminal() {
			command := "pocketcastsctl continue"
			if *local {
				command += " --local"
			}
			fmt.Fprintf(os.Stderr, "continue: multiple unfinished episodes. Run %s in a terminal to choose one.\n", command)
			return 2
		}
		fmt.Fprint(os.Stderr, "Queue position (blank to cancel): ")
		chosen, err = readQueuePosition(rows, bufio.NewReader(os.Stdin))
		if err != nil {
			fmt.Fprintf(os.Stderr, "continue: %v\n", err)
			return 2
		}
		// Recheck identity and offset after an unbounded wait for input.
		chosen, progress, err = refreshContinueChoice(client, chosen.Episode.UUID)
		if err != nil {
			return reportContinueError(err)
		}
	}
	if *local {
		if strings.TrimSpace(chosen.Episode.URL) == "" {
			fmt.Fprintln(os.Stderr, "continue: missing audio URL. Use the Web Player with pocketcastsctl continue.")
			return 1
		}
		return playLocalEpisode(chosen.Episode, progress[chosen.Episode.UUID], true)
	}
	// Human selection time must not consume the browser operation budget.
	playback, stop := context.WithTimeout(context.Background(), queueAPIOperationTimeout)
	defer stop()
	return playEpisodeInWebPlayer(playback, web.browser, web.browserApp, web.urlContains, *base, chosen.Episode)
}

func reportContinueError(err error) int {
	fmt.Fprintf(os.Stderr, "continue: %v\n", err)
	if authutil.IsUnauthorizedError(err) {
		printAuthRecoveryHint()
	}
	return 1
}

func refreshContinueChoice(client *pocketcasts.Client, id string) (queueOccurrence, map[string]int, error) {
	rows, progress, err := loadContinueCandidates(client)
	if err != nil {
		return queueOccurrence{}, nil, err
	}
	for _, row := range rows {
		if row.Episode.UUID == id {
			return row, progress, nil
		}
	}
	return queueOccurrence{}, nil, fmt.Errorf("selected episode is no longer in progress in Up Next")
}

func loadContinueCandidates(client *pocketcasts.Client) ([]queueOccurrence, map[string]int, error) {
	ctx, cancel := context.WithTimeout(upnextcache.Live(context.Background()), queueAPIOperationTimeout)
	defer cancel()
	snapshot, err := fetchUpNextWithRetry(ctx, client, "0")
	if err != nil {
		return nil, nil, fmt.Errorf("failed to fetch queue: %w", err)
	}
	return continueCandidates(snapshot)
}

// Queue order is useful for selection but says nothing about listening recency.
func continueCandidates(snapshot pocketcasts.UpNextSnapshot) ([]queueOccurrence, map[string]int, error) {
	progress, err := snapshot.ContinueProgress()
	if err != nil {
		return nil, nil, err
	}
	var rows []queueOccurrence
	seen := make(map[string]bool)
	for i, ep := range snapshot.Episodes {
		ep.UUID = ep.EpisodeKey()
		if seen[ep.UUID] || progress[ep.UUID] == 0 {
			continue
		}
		rows = append(rows, queueOccurrence{Episode: ep, QueueIndex: i})
		// Repeated occurrences share one saved position.
		seen[ep.UUID] = true
	}
	return rows, progress, nil
}

func printContinueRows(out io.Writer, rows []queueOccurrence, progress map[string]int) {
	for _, row := range rows {
		fmt.Fprintf(out, "%2d. %q  [saved %s]\n", row.QueueIndex+1, row.Episode.Title, formatHMS(progress[row.Episode.UUID]))
	}
}
