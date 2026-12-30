package main

import (
	"context"
	"fmt"

	"pocketcastsctl/internal/config"
	"pocketcastsctl/internal/pocketcasts"
)

func (cli invocation) runQueueAPIPlay(args []string, cfg config.Config, ctx context.Context) int {
	fs := cli.commandFlags("queue api play")
	web := newWebControlFlags(cfg)
	web.register(fs)
	webBase := fs.String("web-base", "https://play.pocketcasts.com", "web player base URL")
	search := fs.String("search", "", "filter by title (use index:N for a displayed position, bare result numbers must be unambiguous)")
	dryRun := fs.Bool("dry-run", false, "read Up Next and print the matched title and UUID without opening the player")
	if ok, code := cli.parseWebFlagsOrExit(fs, args, &web.browserApp); !ok {
		return code
	}
	if ok, code := cli.requireExactPositionalArgsOrExit(fs, 1); !ok {
		return code
	}

	opCtx, cancel := cli.queueOperationContext(ctx)
	defer cancel()
	snapshot, ok := cli.loadWebPlaybackQueue(opCtx, cfg, fs.Name())
	if !ok {
		return 1
	}
	queue := playbackOccurrences(snapshot.Episodes)
	candidates := titleMatches(queue, *search, 0)
	if len(candidates) == 0 {
		fmt.Fprintln(cli.stderr, "queue api play: no episodes matched")
		return 1
	}

	target, prompted, err := cli.selectPlayback(queue, candidates, fs.Arg(0), *dryRun)
	if err != nil {
		fmt.Fprintf(cli.stderr, "queue api play: %v\n", err)
		return 2
	}
	if *dryRun {
		if cli.stdoutIsTTY() {
			return cli.plainStatus("queue api play", cli.writeLine(fmt.Sprintf("%s\nPlayer: Web Player\nUp Next position: %d\nEpisode ID: %s", displayField(safeEpisodeTitle(target.Episode)), target.QueueIndex+1, displayField(target.Episode.UUID))))
		}

		line := fmt.Sprintf("dry-run: would play in web player: %s (%s)", displayField(safeEpisodeTitle(target.Episode)), target.Episode.UUID)
		return cli.plainStatus("queue api play", cli.writeLine(line))
	}

	// Do not charge the time spent choosing against playback.
	if prompted {
		var stop context.CancelFunc
		opCtx, stop = cli.queueOperationContext(ctx)
		defer stop()
	}
	return cli.playEpisodeInWebPlayer(opCtx, web, *webBase, target.Episode)
}

func (cli invocation) runQueueAPIPick(args []string, cfg config.Config, ctx context.Context) int {
	fs := cli.commandFlags("queue api pick")
	web := newWebControlFlags(cfg)
	web.register(fs)
	webBase := fs.String("web-base", "https://play.pocketcasts.com", "web player base URL")
	var filters pickerFilters
	filters.register(fs)
	noPlay := fs.Bool("no-play", false, "write only the selected UUID to stdout and skip Web Player playback")
	if ok, code := cli.parseWebFlagsOrExit(fs, args, &web.browserApp); !ok {
		return code
	}
	if ok, code := cli.requireExactPositionalArgsOrExit(fs, 0); !ok {
		return code
	}
	if filters.conflict() {
		fmt.Fprintln(cli.stderr, "queue api pick: use only one of --unplayed or --in-progress")
		return 2
	}

	snapshot, ok := cli.loadWebPlaybackQueue(ctx, cfg, fs.Name())
	if !ok {
		return 1
	}
	chosen, err := cli.pickQueueEpisode(snapshot, filters, pickerMenu{noPlay: *noPlay})
	if err != nil {
		fmt.Fprintf(cli.stderr, "queue api pick: %v\n", err)
		return 1
	}
	if *noPlay {
		return cli.renderEpisodeUUIDs("queue api pick", chosen.Episode.UUID)
	}
	playCtx, playCancel := cli.queueOperationContext(ctx)
	defer playCancel()
	return cli.playEpisodeInWebPlayer(playCtx, web, *webBase, chosen.Episode)
}

func (cli invocation) loadWebPlaybackQueue(ctx context.Context, cfg config.Config, command string) (pocketcasts.UpNextSnapshot, bool) {
	snapshot, err := cli.loadCompleteQueue(ctx, cfg)
	if err != nil {
		cli.printQueueError(command, err)
		return pocketcasts.UpNextSnapshot{}, false
	}
	return snapshot, true
}
