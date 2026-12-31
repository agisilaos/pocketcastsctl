package main

import (
	"context"
	"fmt"

	"pocketcastsctl/internal/config"
	"pocketcastsctl/internal/pocketcasts"
)

func (cli invocation) runPlay(args []string, cfg config.Config, ctx context.Context) int {
	fs := cli.commandFlags("web play")
	web := newWebControlFlags(cfg)
	web.register(fs)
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

func (cli invocation) runPick(args []string, cfg config.Config, ctx context.Context, local bool) int {
	name := "pick"
	if !local {
		name = "web pick"
	}
	fs := cli.commandFlags(name)
	web := newWebControlFlags(cfg)
	var search string
	fs.StringVar(&search, "search", "", "filter by title")
	var fromStart bool
	if local {
		fs.BoolVar(&fromStart, "from-start", false, fromStartHelp)
	} else {
		web.register(fs)
	}
	if ok, code := cli.parseWebFlagsOrExit(fs, args, &web.browserApp); !ok {
		return code
	}
	if ok, code := cli.requireExactPositionalArgsOrExit(fs, 0); !ok {
		return code
	}
	var snapshot pocketcasts.UpNextSnapshot
	var scope string
	var ok bool
	if local {
		snapshot, scope, ok = cli.loadLocalPlaybackQueue(cfg, fs.Name())
	} else {
		snapshot, ok = cli.loadWebPlaybackQueue(ctx, cfg, fs.Name())
	}
	if !ok {
		return 1
	}
	var plans map[string]resumePlan
	if local {
		var err error
		plans, err = localPlans(snapshot, planOptions{scope: scope, fromStart: fromStart})
		if err != nil {
			cli.errf("pick: %v\n", err)
			return 1
		}
	}
	chosen, err := cli.pickQueueEpisode(snapshot, search, pickerMenu{local: local, fromStart: fromStart, plans: plans})
	if err != nil {
		cli.errf("pick: %v\n", err)
		return 1
	}
	if local {
		return cli.playLocalEpisode(chosen.Episode, plans[chosen.Episode.EpisodeKey()])
	}
	playCtx, playCancel := cli.queueOperationContext(ctx)
	defer playCancel()
	return cli.playEpisodeInWebPlayer(playCtx, web, episodeWebBase, chosen.Episode)
}

func (cli invocation) loadWebPlaybackQueue(ctx context.Context, cfg config.Config, command string) (pocketcasts.UpNextSnapshot, bool) {
	snapshot, err := cli.loadCompleteQueue(ctx, cfg)
	if err != nil {
		cli.printQueueError(command, err)
		return pocketcasts.UpNextSnapshot{}, false
	}
	return snapshot, true
}
