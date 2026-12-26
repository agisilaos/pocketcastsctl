package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"time"

	"pocketcastsctl/internal/config"
	"pocketcastsctl/internal/localplayback"
	"pocketcastsctl/internal/pocketcasts"
	"pocketcastsctl/internal/upnextretry"
)

const localPlaybackOperationTimeout = 5 * time.Second

func (cli invocation) runLocal(args []string, cfg config.Config) int {
	if len(args) == 0 || isHelpArg(args[0]) {
		cli.printLocalHelp()
		return 0
	}
	switch args[0] {
	case "pick":
		return cli.runLocalPick(args[1:], cfg)
	case "play":
		return cli.runLocalPlay(args[1:], cfg)
	case "pause", "resume", "stop":
		return cli.runLocalLifecycle(args[0], args[1:])
	case "status":
		return cli.runLocalStatus(args[1:])
	default:
		fmt.Fprintf(cli.stderr, "unknown local subcommand: %s\n", args[0])
		return 2
	}
}

func (cli invocation) runLocalLifecycle(action string, args []string) int {
	fs := flag.NewFlagSet("local "+action, flag.ContinueOnError)
	fs.SetOutput(cli.stderr)
	if ok, code := cli.parseFlagsOrExit(fs, args); !ok {
		return code
	}
	if ok, code := cli.requireNoPositionalArgsOrExit(fs, "usage: pocketcastsctl local "+action); !ok {
		return code
	}
	switch action {
	case "pause":
		return cli.runLocalPause()
	case "resume":
		return cli.runLocalResume()
	default:
		return cli.runLocalStop()
	}
}

func (cli invocation) runLocalPick(args []string, cfg config.Config) int {
	fs := flag.NewFlagSet("local pick", flag.ContinueOnError)
	fs.SetOutput(cli.stderr)
	search := fs.String("search", "", "filter by substring in title before showing picker")
	limit := fs.Int("limit", 0, "limit items in picker (0 = no limit)")
	recent := fs.Bool("recent", false, "sort candidate episodes by published date (newest first)")
	unplayed := fs.Bool("unplayed", false, "show only episodes with no saved progress")
	inProgress := fs.Bool("in-progress", false, "show only episodes with saved progress")
	fromStart := fs.Bool("from-start", false, "start from the beginning even with saved progress (continuing requires mpv)")
	if err := cli.parseCommandFlags(fs, args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		fmt.Fprintf(cli.stderr, "failed to parse flags: %v\n", err)
		return 2
	}
	if ok, code := cli.requireNoPositionalArgsOrExit(fs, "usage: "+usageText["local pick"]); !ok {
		return code
	}
	if *unplayed && *inProgress {
		fmt.Fprintln(cli.stderr, "local pick: use only one of --unplayed or --in-progress")
		return 2
	}

	client, _ := cli.newAuthenticatedClient(cfg)
	snapshot, _, err := upnextretry.LocalPlayback().Fetch(context.Background(), client, "0")
	if err != nil {
		fmt.Fprintf(cli.stderr, "local pick: failed to fetch queue: %v\n", err)
		return 1
	}
	if err := snapshot.RequireCompleteQueue(); err != nil {
		fmt.Fprintf(cli.stderr, "local pick: failed to parse queue: %v\n", err)
		return 1
	}
	eps := snapshot.Episodes
	progress := snapshot.Progress
	candidates := applyQueueOccurrenceFilters(playbackOccurrences(eps), progress, *search, *recent, *unplayed, *inProgress)
	if *limit > 0 && *limit < len(candidates) {
		candidates = candidates[:*limit]
	}
	if len(candidates) == 0 {
		fmt.Fprintln(cli.stderr, "local pick: no episodes matched")
		return 1
	}

	chosen, err := cli.pickEpisodeInteractive(candidates)
	if err != nil {
		fmt.Fprintf(cli.stderr, "local pick: %v\n", err)
		return 1
	}
	startAt := 0
	if !*fromStart {
		startAt = progress[chosen.Episode.EpisodeKey()].ResumeSeconds()
	}
	return cli.startLocalPlayback(chosen.Episode, startAt)
}

func (cli invocation) runLocalPlay(args []string, cfg config.Config) int {
	fs := flag.NewFlagSet("local play", flag.ContinueOnError)
	fs.SetOutput(cli.stderr)
	fromStart := fs.Bool("from-start", false, "start from the beginning even with saved progress (continuing requires mpv)")
	dryRun := fs.Bool("dry-run", false, "resolve target episode and print planned action without starting playback")
	if err := cli.parseCommandFlags(fs, args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		fmt.Fprintf(cli.stderr, "failed to parse flags: %v\n", err)
		return 2
	}
	if fs.NArg() != 1 {
		fmt.Fprintln(cli.stderr, "usage: "+usageText["local play"])
		return 2
	}

	client, _ := cli.newAuthenticatedClient(cfg)
	snapshot, _, err := upnextretry.LocalPlayback().Fetch(context.Background(), client, "0")
	if err != nil {
		fmt.Fprintf(cli.stderr, "local play: failed to fetch queue: %v\n", err)
		return 1
	}
	if err := snapshot.RequireCompleteQueue(); err != nil {
		fmt.Fprintf(cli.stderr, "local play: failed to parse queue: %v\n", err)
		return 1
	}
	if len(snapshot.Episodes) == 0 {
		fmt.Fprintln(cli.stderr, "local play:", emptyUpNextMessage)
		return 2
	}
	rows := playbackOccurrences(snapshot.Episodes)
	target, _, err := cli.selectPlayback(rows, rows, fs.Arg(0), *dryRun)
	if err != nil {
		fmt.Fprintf(cli.stderr, "local play: %v\n", err)
		return 2
	}
	startAt := 0
	if !*fromStart {
		startAt = snapshot.Progress[target.Episode.EpisodeKey()].ResumeSeconds()
	}
	if *dryRun {
		title := strings.TrimSpace(target.Episode.Title)
		if title == "" {
			title = "(untitled)"
		}
		if startAt > 0 {
			fmt.Fprintf(cli.stdout, "dry-run: would play local audio: %s (%s) [from %s] (requires mpv)\n", title, target.Episode.UUID, formatHMS(startAt))
		} else {
			fmt.Fprintf(cli.stdout, "dry-run: would play local audio: %s (%s)\n", title, target.Episode.UUID)
		}
		return 0
	}
	return cli.startLocalPlayback(target.Episode, startAt)
}

func (cli invocation) startLocalPlayback(ep pocketcasts.UpNextEpisode, startAt int) int {
	return cli.playLocalEpisode(ep, startAt, startAt > 0)
}

func (cli invocation) playLocalEpisode(ep pocketcasts.UpNextEpisode, startAt int, requireOffset bool) int {
	snapshot, code := cli.launchLocalEpisode(ep, startAt, requireOffset)
	if code != 0 {
		return code
	}
	title := strings.TrimSpace(ep.Title)
	if title == "" {
		title = "(untitled)"
	}
	if snapshot.StartOffsetApplied {
		fmt.Fprintf(cli.stdout, "playing (local): %s [mpv start requested at %s]\n", title, formatHMS(startAt))
		return 0
	}
	fmt.Fprintf(cli.stdout, "playing (local): %s\n", title)
	return 0
}

func (cli invocation) launchLocalEpisode(ep pocketcasts.UpNextEpisode, startAt int, requireOffset bool) (localplayback.Snapshot, int) {
	audioURL := strings.TrimSpace(ep.URL)
	if audioURL == "" {
		fmt.Fprintln(cli.stderr, "local playback needs an audio URL but none was found in the Up Next response")
		fmt.Fprintf(cli.stderr, "tip: run `%s` and share it; we may need another endpoint to resolve the audio URL\n", cli.cliCommand("queue api ls --raw"))
		return localplayback.Snapshot{}, 1
	}

	controller, err := cli.newLocalPlaybackController()
	if err != nil {
		fmt.Fprintf(cli.stderr, "local play failed: %v\n", err)
		return localplayback.Snapshot{}, 1
	}

	// Ctrl-C can cancel preparation. Once launched, let Start finish recording
	// the detached player or rolling it back before the CLI exits.
	interrupt, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	// mpv prepares immediately, but the afplay fallback may need to download first.
	ctx, cancel := context.WithTimeout(interrupt, 2*time.Minute)
	defer cancel()
	snapshot, err := controller.Start(ctx, localplayback.StartRequest{
		URL:                audioURL,
		EpisodeUUID:        ep.UUID,
		Title:              ep.Title,
		StartAt:            startAt,
		RequireStartOffset: requireOffset,
	})
	cli.printLocalPlaybackWarnings("local play", snapshot.Warnings)
	if errors.Is(err, localplayback.ErrResumeRequiresMPV) {
		fmt.Fprintf(cli.stderr, "local playback unchanged: continuing from %s requires mpv.\n", formatHMS(startAt))
		fmt.Fprintln(cli.stderr, "Install mpv with `brew install mpv`, or use --from-start with local play or local pick to play from the beginning.")
		return localplayback.Snapshot{}, 1
	}
	if errors.Is(err, context.Canceled) && interrupt.Err() != nil {
		// A canceled HTTP request can include the media URL in its error.
		return localplayback.Snapshot{}, 130
	}
	if err != nil {
		fmt.Fprintf(cli.stderr, "local play failed: %v\n", err)
		return localplayback.Snapshot{}, 1
	}
	return snapshot, 0
}

func (cli invocation) runLocalPause() int {
	return cli.runLocalPauseResume("pause", "paused", (*localplayback.Controller).Pause)
}

func (cli invocation) runLocalResume() int {
	return cli.runLocalPauseResume("resume", "resumed", (*localplayback.Controller).Resume)
}

func (cli invocation) runLocalPauseResume(operation, success string, transition func(*localplayback.Controller, context.Context) (localplayback.Snapshot, error)) int {
	controller, err := cli.newLocalPlaybackController()
	if err != nil {
		fmt.Fprintf(cli.stderr, "local %s: %v\n", operation, err)
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), localPlaybackOperationTimeout)
	defer cancel()
	snapshot, err := transition(controller, ctx)
	prefix := "local " + operation
	cli.printLocalPlaybackWarnings(prefix, snapshot.Warnings)
	if errors.Is(err, localplayback.ErrNoPlayback) {
		fmt.Fprintf(cli.stderr, "%s: nothing playing\n", prefix)
		return 1
	}
	if err != nil {
		fmt.Fprintf(cli.stderr, "%s: %v\n", prefix, err)
		return 1
	}
	fmt.Fprintf(cli.stdout, "%s (local)\n", success)
	return 0
}

func (cli invocation) runLocalStop() int {
	controller, err := cli.newLocalPlaybackController()
	if err != nil {
		fmt.Fprintf(cli.stderr, "local stop: %v\n", err)
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), localPlaybackOperationTimeout)
	defer cancel()
	snapshot, err := controller.Stop(ctx)
	cli.printLocalPlaybackWarnings("local stop", snapshot.Warnings)
	if err != nil {
		fmt.Fprintf(cli.stderr, "local stop: %v\n", err)
		return 1
	}
	return 0
}

func (cli invocation) runLocalStatus(args []string) int {
	fs := flag.NewFlagSet("local status", flag.ContinueOnError)
	fs.SetOutput(cli.stderr)
	jsonOut := fs.Bool("json", false, "output JSON")
	plain := fs.Bool("plain", false, "plain line-oriented output")
	if err := cli.parseCommandFlags(fs, args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		fmt.Fprintf(cli.stderr, "failed to parse flags: %v\n", err)
		return 2
	}
	if fs.NArg() != 0 {
		fmt.Fprintln(cli.stderr, "usage: pocketcastsctl local status [--json] [--plain]")
		return 2
	}

	controller, err := cli.newLocalPlaybackController()
	if err != nil {
		fmt.Fprintf(cli.stderr, "local status: %v\n", err)
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), localPlaybackOperationTimeout)
	defer cancel()
	snapshot, err := controller.Snapshot(ctx)
	cli.printLocalPlaybackWarnings("local status", snapshot.Warnings)
	if err != nil {
		fmt.Fprintf(cli.stderr, "local status: %v\n", err)
		return 1
	}
	status := map[string]any{
		"status": string(snapshot.Status),
	}
	if snapshot.Status == localplayback.StatusStopped {
		if *jsonOut {
			b, _ := json.MarshalIndent(status, "", "  ")
			fmt.Fprintln(cli.stdout, string(b))
			return 0
		}
		if *plain {
			fmt.Fprintln(cli.stdout, "status\tstopped")
			return 0
		}
		fmt.Fprintln(cli.stdout, "stopped")
		return 0
	}
	if snapshot.Status == localplayback.StatusPaused {
		status["title"] = strings.TrimSpace(snapshot.Title)
		if *jsonOut {
			b, _ := json.MarshalIndent(status, "", "  ")
			fmt.Fprintln(cli.stdout, string(b))
			return 0
		}
		if *plain {
			fmt.Fprintf(cli.stdout, "status\tpaused\n")
			fmt.Fprintf(cli.stdout, "title\t%s\n", plainQueueField(strings.TrimSpace(snapshot.Title)))
			return 0
		}
		fmt.Fprintf(cli.stdout, "paused: %s\n", strings.TrimSpace(snapshot.Title))
		return 0
	}
	status["title"] = strings.TrimSpace(snapshot.Title)
	if *jsonOut {
		b, _ := json.MarshalIndent(status, "", "  ")
		fmt.Fprintln(cli.stdout, string(b))
		return 0
	}
	if *plain {
		fmt.Fprintf(cli.stdout, "status\tplaying\n")
		fmt.Fprintf(cli.stdout, "title\t%s\n", plainQueueField(strings.TrimSpace(snapshot.Title)))
		return 0
	}
	fmt.Fprintf(cli.stdout, "playing: %s\n", strings.TrimSpace(snapshot.Title))
	return 0
}

func (cli invocation) newLocalPlaybackController() (*localplayback.Controller, error) {
	return localplayback.New(localplayback.Options{
		LookPath:  cli.lookPath,
		Worker:    cli.worker,
		StatePath: config.StatePath(),
		UserAgent: "pocketcastsctl",
	})
}

func (cli commandHost) printLocalPlaybackWarnings(operation string, warnings []string) {
	for _, warning := range warnings {
		fmt.Fprintf(cli.stderr, "%s: warning: %s\n", operation, warning)
	}
}
