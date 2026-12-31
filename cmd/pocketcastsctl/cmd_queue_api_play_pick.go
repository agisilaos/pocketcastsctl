package main

import (
	"context"
	"errors"
	"flag"
	"fmt"

	"pocketcastsctl/internal/config"
	"pocketcastsctl/internal/pocketcasts"
)

func (cli invocation) runPlay(args []string, cfg config.Config, ctx context.Context) int {
	fs := cli.commandFlags("web play")
	web := newWebControlFlags(cfg)
	web.register(fs)
	search := fs.String("search", "", "filter the interactive picker by title")
	dryRun := fs.Bool("dry-run", false, "read Up Next and print the matched title and UUID without opening the player")
	if ok, code := cli.parseWebFlagsOrExit(fs, args, &web.browserApp); !ok {
		return code
	}
	if !cli.validatePlay(fs, *dryRun) {
		return 2
	}

	opCtx, cancel := cli.queueOperationContext(ctx)
	defer cancel()
	snapshot, ok := cli.loadWebPlaybackQueue(opCtx, cfg, fs.Name())
	if !ok {
		return 1
	}
	if fs.NArg() == 0 {
		chosen, err := cli.pickQueueEpisode(snapshot, *search, pickerMenu{})
		if err != nil {
			return cli.pickerError(fs.Name(), err)
		}
		playCtx, stop := cli.queueOperationContext(ctx)
		defer stop()
		return cli.playEpisodeInWebPlayer(playCtx, web, episodeWebBase, chosen.Episode)
	}
	queue := playbackOccurrences(snapshot.Episodes)
	candidates := queue
	if len(candidates) == 0 {
		fmt.Fprintln(cli.stderr, "play: no episodes matched")
		return 1
	}

	target, prompted, err := cli.selectPlayback(queue, candidates, fs.Arg(0), *dryRun)
	if err != nil {
		fmt.Fprintf(cli.stderr, "play: %v\n", err)
		return 2
	}
	if *dryRun {
		if cli.stdoutIsTTY() {
			return cli.plainStatus("play", cli.writeLine(fmt.Sprintf("%s\nPlayer: Web Player\nUp Next position: %d\nEpisode ID: %s", displayField(safeEpisodeTitle(target.Episode)), target.QueueIndex+1, displayField(target.Episode.UUID))))
		}

		line := fmt.Sprintf("dry-run: would play in web player: %s (%s)", displayField(safeEpisodeTitle(target.Episode)), target.Episode.UUID)
		return cli.plainStatus("play", cli.writeLine(line))
	}

	// Do not charge the time spent choosing against playback.
	if prompted {
		var stop context.CancelFunc
		opCtx, stop = cli.queueOperationContext(ctx)
		defer stop()
	}
	return cli.playEpisodeInWebPlayer(opCtx, web, episodeWebBase, target.Episode)
}

func (cli invocation) validatePlay(fs *flag.FlagSet, dryRun bool) bool {
	search := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "search" {
			search = true
		}
	})
	switch {
	case fs.NArg() > 1:
		cli.errln("usage: " + usageText[fs.Name()])
	case search && fs.NArg() != 0:
		cli.errf("%s: use either --search or an episode, not both.\n", fs.Name())
	case dryRun && fs.NArg() == 0:
		cli.errf("%s: --dry-run requires an episode, e.g. %s 3 --dry-run.\n", fs.Name(), cli.cliCommand(fs.Name()))
	case fs.NArg() == 0 && !cli.playbackTerminal():
		cli.errf("%s: no terminal available. Specify an episode, e.g. %s 3.\n", fs.Name(), cli.cliCommand(fs.Name()))
	default:
		return true
	}
	return false
}

func (cli invocation) pickerError(command string, err error) int {
	if errors.Is(err, errPickerCanceled) {
		return 0
	}
	cli.errf("%s: %v\n", command, err)
	return 1
}

func (cli invocation) loadWebPlaybackQueue(ctx context.Context, cfg config.Config, command string) (pocketcasts.UpNextSnapshot, bool) {
	snapshot, err := cli.loadCompleteQueue(ctx, cfg)
	if err != nil {
		cli.printQueueError(command, err)
		return pocketcasts.UpNextSnapshot{}, false
	}
	return snapshot, true
}
