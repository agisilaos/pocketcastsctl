package main

import (
	"context"
	"flag"
	"fmt"

	"pocketcastsctl/internal/config"
	"pocketcastsctl/internal/pocketcasts"
)

func (cli invocation) runPlay(args []string, cfg config.Config, ctx context.Context) int {
	fs := cli.commandFlags("play")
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
	return cli.playEpisodeInWebPlayer(opCtx, web, *webBase, target.Episode)
}

func (cli invocation) runPick(args []string, cfg config.Config, ctx context.Context) int {
	fs := cli.commandFlags("pick")
	web := newWebControlFlags(cfg)
	web.register(fs)
	webBase := fs.String("web-base", "https://play.pocketcasts.com", "web player base URL")
	var filters pickerFilters
	filters.register(fs)
	local := fs.Bool("local", false, "play on this Mac instead of in the Web Player")
	fromStart := fs.Bool("from-start", false, "start at the beginning (requires --local)")
	idOnly := fs.Bool("id-only", false, "write only the selected UUID to stdout and skip Web Player playback")
	if ok, code := cli.parseWebFlagsOrExit(fs, args, &web.browserApp); !ok {
		return code
	}
	if ok, code := cli.requireExactPositionalArgsOrExit(fs, 0); !ok {
		return code
	}
	if filters.conflict() {
		fmt.Fprintln(cli.stderr, "pick: use only one of --unplayed or --in-progress")
		return 2
	}

	browserOption := false
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "browser", "browser-app", "url-contains", "web-base":
			browserOption = true
		}
	})
	if *local && *idOnly || (*local || *idOnly) && browserOption {
		cli.errln("pick: choose one of --local, --id-only or Web Player options")
		return 2
	}
	if *fromStart && !*local {
		cli.errln("pick: --from-start requires --local")
		return 2
	}
	var snapshot pocketcasts.UpNextSnapshot
	var ok bool
	if *local {
		snapshot, ok = cli.loadLocalPlaybackQueue(cfg, fs.Name())
	} else {
		snapshot, ok = cli.loadWebPlaybackQueue(ctx, cfg, fs.Name())
	}
	if !ok {
		return 1
	}
	chosen, err := cli.pickQueueEpisode(snapshot, filters, pickerMenu{local: *local, fromStart: *fromStart, idOnly: *idOnly, snapshot: snapshot})
	if err != nil {
		cli.errf("pick: %v\n", err)
		return 1
	}
	if *idOnly {
		return cli.renderEpisodeUUIDs("pick", chosen.Episode.UUID)
	}
	if *local {
		return cli.playLocalEpisode(chosen.Episode, localStartOffset(snapshot, chosen.Episode, *fromStart))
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
