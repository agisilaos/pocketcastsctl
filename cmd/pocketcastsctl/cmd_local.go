package main

import (
	"context"
	"errors"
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
		return cli.runHelp([]string{"local"})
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
		return cli.unknownSubcommand("local", args[0])
	}
}

func (cli invocation) runLocalLifecycle(action string, args []string) int {
	fs := cli.commandFlags("local " + action)
	if ok, code := cli.parseFlagsOrExit(fs, args); !ok {
		return code
	}
	if ok, code := cli.requireExactPositionalArgsOrExit(fs, 0); !ok {
		return code
	}
	switch action {
	case "pause":
		return cli.runLocalPauseResume(action, "paused", (*localplayback.Controller).Pause)
	case "resume":
		return cli.runLocalPauseResume(action, "resumed", (*localplayback.Controller).Resume)
	default:
		return cli.runLocalStop()
	}
}

func (cli invocation) loadLocalPlaybackQueue(cfg config.Config, command string) (pocketcasts.UpNextSnapshot, bool) {
	client := cli.newAuthenticatedClient(cfg)
	snapshot, _, err := upnextretry.LocalPlayback().Fetch(context.Background(), client, "0")
	if err != nil {
		cli.printQueueError(command+": failed to fetch queue", err)
		return pocketcasts.UpNextSnapshot{}, false
	}
	if err := snapshot.RequireCompleteQueue(); err != nil {
		fmt.Fprintf(cli.stderr, "%s: failed to parse queue: %v\n", command, err)
		return pocketcasts.UpNextSnapshot{}, false
	}
	return snapshot, true
}

const fromStartHelp = "start from the beginning even with saved progress (continuing requires mpv)"

func localStartOffset(snapshot pocketcasts.UpNextSnapshot, ep pocketcasts.UpNextEpisode, fromStart bool) int {
	if fromStart || len(snapshot.Progress) == 0 {
		return 0
	}
	return snapshot.Progress[ep.EpisodeKey()].ResumeSeconds()
}

func (cli invocation) runLocalPick(args []string, cfg config.Config) int {
	fs := cli.commandFlags("local pick")
	var filters pickerFilters
	filters.register(fs)
	fromStart := fs.Bool("from-start", false, fromStartHelp)
	if ok, code := cli.parseFlagsOrExit(fs, args); !ok {
		return code
	}
	if ok, code := cli.requireExactPositionalArgsOrExit(fs, 0); !ok {
		return code
	}
	if filters.conflict() {
		fmt.Fprintln(cli.stderr, "local pick: use only one of --unplayed or --in-progress")
		return 2
	}

	snapshot, ok := cli.loadLocalPlaybackQueue(cfg, fs.Name())
	if !ok {
		return 1
	}
	chosen, err := cli.pickQueueEpisode(snapshot, filters, pickerMenu{local: true, fromStart: *fromStart, snapshot: snapshot})
	if err != nil {
		fmt.Fprintf(cli.stderr, "local pick: %v\n", err)
		return 1
	}
	startAt := localStartOffset(snapshot, chosen.Episode, *fromStart)
	return cli.playLocalEpisode(chosen.Episode, startAt)
}

func (cli invocation) runLocalPlay(args []string, cfg config.Config) int {
	fs := cli.commandFlags("local play")
	fromStart := fs.Bool("from-start", false, fromStartHelp)
	dryRun := fs.Bool("dry-run", false, "resolve target episode and print planned action without starting playback")
	if ok, code := cli.parseFlagsOrExit(fs, args); !ok {
		return code
	}
	if ok, code := cli.requireExactPositionalArgsOrExit(fs, 1); !ok {
		return code
	}

	snapshot, ok := cli.loadLocalPlaybackQueue(cfg, fs.Name())
	if !ok {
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
	startAt := localStartOffset(snapshot, target.Episode, *fromStart)
	if *dryRun {
		ep := target.Episode
		title := displayField(safeEpisodeTitle(ep))
		if strings.TrimSpace(ep.URL) == "" {
			cli.errf("Cannot play %s on this Mac. No audio URL is available. Try the Web Player with pocketcastsctl play %d.\n", title, target.QueueIndex+1)
			return 1
		}
		if cli.stdoutIsTTY() {
			return cli.plainStatus("local play", cli.writeLine(fmt.Sprintf("%s\nPlayer: This Mac\n%s\nEpisode ID: %s", title, startDescription(startAt), displayField(ep.UUID))))
		}

		line := fmt.Sprintf("dry-run: would play local audio: %s (%s)", displayField(safeEpisodeTitle(target.Episode)), target.Episode.UUID)
		if startAt > 0 {
			line += " [from " + formatHMS(int64(startAt)) + "] (requires mpv)"
		}
		return cli.plainStatus("local play", cli.writeLine(line))
	}
	return cli.playLocalEpisode(target.Episode, startAt)
}

func (cli invocation) playLocalEpisode(ep pocketcasts.UpNextEpisode, startAt int) int {
	snapshot, code := cli.launchLocalEpisode(ep, startAt)
	if code != 0 {
		return code
	}
	line := "playing (local): " + displayField(safeEpisodeTitle(ep))
	if snapshot.StartOffsetApplied {
		line += " [mpv start requested at " + formatHMS(int64(startAt)) + "]"
	}
	return cli.localConfirmation("local play", cli.writeLine(line))
}

func (cli commandHost) localConfirmation(command string, err error) int {
	if err == nil {
		return 0
	}
	cli.errf("%s succeeded, but writing the confirmation failed: %v. Check local status before retrying.\n", command, err)
	return 1
}

func (cli invocation) launchLocalEpisode(ep pocketcasts.UpNextEpisode, startAt int) (localplayback.Snapshot, int) {
	audioURL := strings.TrimSpace(ep.URL)
	if audioURL == "" {
		fmt.Fprintln(cli.stderr, "local playback needs an audio URL but none was found in the Up Next response")
		fmt.Fprintln(cli.stderr, "Try playing the episode in the Web Player instead.")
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
		URL:         audioURL,
		EpisodeUUID: ep.UUID,
		Title:       ep.Title,
		StartAt:     startAt,
	})
	cli.printWarnings("local play", snapshot.Warnings)
	if errors.Is(err, localplayback.ErrResumeRequiresMPV) {
		fmt.Fprintf(cli.stderr, "local playback unchanged: continuing from %s requires mpv.\n", formatHMS(int64(startAt)))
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
	cli.printWarnings(prefix, snapshot.Warnings)
	if errors.Is(err, localplayback.ErrNoPlayback) {
		if operation == "pause" {
			cli.errln("No local episode to pause.\nTo pause the Web Player, use pocketcastsctl pause.")
		} else {
			cli.errln("No paused local episode to resume.\nFor unfinished episodes, use pocketcastsctl continue --local.")
		}
		return 1
	}
	if err != nil {
		fmt.Fprintf(cli.stderr, "%s: %v\n", prefix, err)
		return 1
	}
	return cli.localConfirmation(prefix, cli.writeLine(success+" (local)"))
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
	cli.printWarnings("local stop", snapshot.Warnings)
	if err != nil {
		fmt.Fprintf(cli.stderr, "local stop: %v\n", err)
		return 1
	}
	if cli.stdoutIsTTY() {
		return cli.localConfirmation("local stop", cli.writeLine("Local playback is stopped."))
	}
	return 0
}

type localStatusReport struct {
	Player *string              `json:"player,omitempty"`
	Status localplayback.Status `json:"status"`
	Title  *string              `json:"title,omitempty"`
}

func (cli invocation) runLocalStatus(args []string) int {
	fs := cli.commandFlags("local status")
	jsonOut := fs.Bool("json", false, "output JSON")
	plain := fs.Bool("plain", false, "plain line-oriented output")
	if ok, code := cli.parseFlagsOrExit(fs, args); !ok {
		return code
	}
	if ok, code := cli.requireExactPositionalArgsOrExit(fs, 0); !ok {
		return code
	}

	controller, err := cli.newLocalPlaybackController()
	if err != nil {
		fmt.Fprintf(cli.stderr, "local status: %v\n", err)
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), localPlaybackOperationTimeout)
	defer cancel()
	snapshot, err := controller.Snapshot(ctx)
	cli.printWarnings("local status", snapshot.Warnings)
	if err != nil {
		fmt.Fprintf(cli.stderr, "local status: %v\n", err)
		return 1
	}
	title := strings.TrimSpace(snapshot.Title)
	if *jsonOut {
		status := localStatusReport{Status: snapshot.Status}
		if snapshot.Status != localplayback.StatusStopped {
			status.Player = &snapshot.Player
			status.Title = &title
		}
		return cli.renderJSON("local status", status)
	}
	if *plain {
		out := cli.checkedStdout()
		fmt.Fprintf(out, "status\t%s\n", snapshot.Status)
		if snapshot.Status != localplayback.StatusStopped {
			fmt.Fprintf(out, "title\t%s\n", plainQueueField(title))
			fmt.Fprintf(out, "player\t%s\n", snapshot.Player)
		}
		return cli.plainStatus("local status", out.err)
	}
	if snapshot.Status == localplayback.StatusStopped {
		return cli.outputStatus(fs.Name(), cli.writeLine("stopped"))
	}
	out := cli.checkedStdout()
	fmt.Fprintf(out, "%s: %s (%s)\n", snapshot.Status, displayField(title), snapshot.Player)
	return cli.outputStatus(fs.Name(), out.err)
}

func (cli invocation) newLocalPlaybackController() (*localplayback.Controller, error) {
	return localplayback.New(localplayback.Options{
		LookPath:  cli.lookPath,
		Worker:    cli.worker,
		StatePath: config.StatePath(),
		UserAgent: "pocketcastsctl",
	})
}

func (cli commandHost) printWarnings(operation string, warnings []string) {
	for _, warning := range warnings {
		fmt.Fprintf(cli.stderr, "%s: warning: %s\n", operation, displayField(warning))
	}
}
