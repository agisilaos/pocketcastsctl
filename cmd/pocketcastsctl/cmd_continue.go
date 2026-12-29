package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strconv"
	"strings"

	"pocketcastsctl/internal/authutil"
	"pocketcastsctl/internal/config"
	"pocketcastsctl/internal/pocketcasts"
)

type continueCandidate struct {
	queueOccurrence
	progress pocketcasts.SavedProgress
}

var errNoUnfinished = errors.New("no unfinished episodes")

func (cli invocation) runContinue(args []string, cfg config.Config) int {
	fs := cli.commandFlags("continue")
	local := fs.Bool("local", false, "resume with mpv (incompatible with browser options)")
	dry := fs.Bool("dry-run", false, "list unfinished episodes and saved positions without choosing a target or starting playback")
	web := newWebControlFlags(cfg)
	web.register(fs)
	base := fs.String("web-base", "https://play.pocketcasts.com", "web player base URL")
	if ok, code := cli.parseWebFlagsOrExit(fs, args, &web.browserApp); !ok {
		return code
	}
	if ok, code := cli.requireExactPositionalArgsOrExit(fs, 0); !ok {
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
			fmt.Fprintln(cli.stderr, "continue: --local cannot be combined with browser options")
			return 2
		}
	}

	client := cli.newAuthenticatedClient(cfg)
	rows, err := loadContinueCandidates(client)
	if err != nil {
		return cli.reportContinueError(err)
	}
	if len(rows) == 0 {
		return cli.emptyContinue()
	}
	interactive := cli.playbackTerminal()
	picked := len(rows) > 1
	var view continueView
	if interactive {
		view = cli.newContinueView(client, rows, *local, *dry || picked)
	}
	if *dry {
		out := cli.checkedStdout()
		if interactive {
			view.list(out, rows, true)
		} else {
			route := "Web Player"
			if *local {
				route = "local audio (requires mpv)"
			}
			fmt.Fprintf(out, "dry-run: continue with %s\n", route)
			printContinueRows(out, rows)
		}
		return cli.plainStatus("continue", out.err)
	}
	chosen := rows[0]
	if picked {
		if !interactive {
			printContinueRows(cli.stderr, rows)
			command := "pocketcastsctl continue"
			if *local {
				command += " --local"
			}
			fmt.Fprintf(cli.stderr, "continue: multiple unfinished episodes. Run %s in a terminal to choose one.\n", command)
			return 2
		}

		chosen, err = view.pick(client, rows)
		if errors.Is(err, errPickerCanceled) {
			return 0
		}
		if errors.Is(err, errNoUnfinished) {
			return cli.emptyContinue()
		}
		if err != nil {
			return cli.reportContinueError(err)
		}
	}
	if *local {
		if strings.TrimSpace(chosen.Episode.URL) == "" {
			fmt.Fprintln(cli.stderr, "continue: missing audio URL. Use the Web Player with pocketcastsctl continue.")
			return 1
		}
		startAt := chosen.progress.WholeSeconds()
		if startAt <= 0 {
			return cli.emptyContinue()
		}
		if !interactive {
			return cli.playLocalEpisode(chosen.Episode, startAt)
		}
		if _, code := cli.launchLocalEpisode(chosen.Episode, startAt); code != 0 {
			return code
		}
		return view.success(chosen, picked)
	}
	// Human selection time must not consume the browser operation budget.
	playback, stop := cli.queueOperationContext(context.Background())
	defer stop()
	if !interactive {
		return cli.playEpisodeInWebPlayer(playback, web, *base, chosen.Episode)
	}
	code := cli.startWebEpisode(playback, web, *base, chosen.Episode)
	if code != 0 {
		return code
	}
	return view.success(chosen, picked)
}

func (view continueView) pick(client *pocketcasts.Client, rows []continueCandidate) (continueCandidate, error) {
	out := view.checkedStderr()
	for refreshed := false; ; refreshed = true {
		view.list(out, rows, false)
		if out.err != nil {
			return continueCandidate{}, fmt.Errorf("write unfinished episodes: %w", out.err)
		}
		// Only accept a fresh choice on a replacement list. Discard input queued
		// during the fetch or redraw and never reuse the previous buffered reader.
		if refreshed {
			if err := flushPickerInput(terminalFD(view.stdin)); err != nil {
				return continueCandidate{}, fmt.Errorf("cannot safely refresh selection: %w", err)
			}
		}
		selected, err := promptContinue(bufio.NewReader(view.stdin), out, rows)
		if err != nil {
			return continueCandidate{}, err
		}
		// Revalidate after an unbounded wait. Never substitute a different episode,
		// even if the refreshed list now has only one entry.
		rows, err = loadContinueCandidates(client)
		if err != nil {
			return continueCandidate{}, err
		}
		chosen, found := continueByID(rows, selected.Episode.UUID)
		if found {
			return chosen, nil
		}
		fmt.Fprintln(out, "This episode is no longer in progress.")
		if len(rows) == 0 {
			return continueCandidate{}, errNoUnfinished
		}
		fmt.Fprint(out, "Refreshing unfinished episodes…\n\n")
	}
}

func (cli commandHost) reportContinueError(err error) int {
	fmt.Fprintf(cli.stderr, "continue: %v\n", err)
	var progressErr *pocketcasts.ProgressError
	if errors.As(err, &progressErr) {
		fmt.Fprintln(cli.stderr, "Saved progress could not be verified.\n\nRun `pocketcastsctl queue` to inspect your queue.")
	} else if authutil.IsUnauthorizedError(err) {
		cli.printAuthRecoveryHint()
	}
	return 1
}

func (cli commandHost) emptyContinue() int {
	if cli.playbackTerminal() {
		fmt.Fprintln(cli.stderr, "No unfinished episodes in Up Next.\n\nRun `pocketcastsctl queue` to find something to play.")
		return 1
	}
	fmt.Fprintln(cli.stderr, "continue: no unfinished episodes with saved progress in Up Next")
	return 1
}

func continueByID(rows []continueCandidate, id string) (continueCandidate, bool) {
	for _, row := range rows {
		if row.Episode.UUID == id {
			return row, true
		}
	}
	return continueCandidate{}, false
}

func loadContinueCandidates(client *pocketcasts.Client) ([]continueCandidate, error) {
	snapshot, err := fetchUpNextWithRetry(context.Background(), client, "0")
	if err != nil {
		return nil, fmt.Errorf("failed to fetch queue: %w", err)
	}
	return continueCandidates(snapshot)
}

// Queue order is useful for selection but says nothing about listening recency.
func continueCandidates(snapshot pocketcasts.UpNextSnapshot) ([]continueCandidate, error) {
	progress, err := snapshot.ContinueProgress()
	if err != nil {
		return nil, err
	}
	if len(progress) == 0 {
		return nil, nil
	}
	rows := make([]continueCandidate, 0, len(progress))
	for i, ep := range snapshot.Episodes {
		ep.UUID = ep.EpisodeKey()
		p, ok := progress[ep.UUID]
		if !ok {
			continue
		}
		rows = append(rows, continueCandidate{queueOccurrence: queueOccurrence{Episode: ep, QueueIndex: i}, progress: p})
		// Repeated occurrences share one saved position.
		delete(progress, ep.UUID)
		if len(progress) == 0 {
			break
		}
	}
	return rows, nil
}

func printContinueRows(out io.Writer, rows []continueCandidate) {
	for _, row := range rows {
		fmt.Fprintf(out, "%2d. %q  [saved %s]\n", row.queueNumber(), row.Episode.Title, formatHMS(int64(row.progress.WholeSeconds())))
	}
}

func promptContinue(in *bufio.Reader, out *checkedWriter, rows []continueCandidate) (continueCandidate, error) {
	for {
		fmt.Fprint(out, "\nEnter queue number (Enter to cancel) › ")
		if out.err != nil {
			return continueCandidate{}, fmt.Errorf("write queue prompt: %w", out.err)
		}
		row, err := readQueuePosition(rows, in)
		if !errors.Is(err, errInvalidPosition) {
			return row, err
		}
		fmt.Fprintln(out, continueChoices(rows))
	}
}

func continueChoices(rows []continueCandidate) string {
	if len(rows) > 8 {
		return "Choose one of the displayed queue numbers."
	}
	positions := make([]string, len(rows))
	for i, r := range rows {
		positions[i] = strconv.Itoa(r.queueNumber())
	}
	last := len(rows) - 1
	if last == 0 {
		return "Choose queue number " + positions[0] + "."
	}
	return "Choose one of " + strings.Join(positions[:last], ", ") + " or " + positions[last] + "."
}
