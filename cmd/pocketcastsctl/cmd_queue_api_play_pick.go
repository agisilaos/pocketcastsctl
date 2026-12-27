package main

import (
	"context"
	"flag"
	"fmt"
	"strings"

	"pocketcastsctl/internal/authutil"
	"pocketcastsctl/internal/config"
)

func (cli invocation) runQueueAPIPlay(args []string, cfg config.Config, ctx context.Context) int {
	fs := flag.NewFlagSet("queue api play", flag.ContinueOnError)
	fs.SetOutput(cli.stderr)
	browser := fs.String("browser", cfg.Browser, `browser name`)
	browserApp := fs.String("browser-app", cfg.BrowserApp, `macOS application name (optional)`)
	urlContains := fs.String("url-contains", cfg.URLContains, `substring to match the Pocket Casts tab URL`)
	webBase := fs.String("web-base", "https://play.pocketcasts.com", "web player base URL")
	search := fs.String("search", "", "filter by title (use index:N for a displayed position, bare result numbers must be unambiguous)")
	dryRun := fs.Bool("dry-run", false, "resolve target episode and print planned action without starting playback")
	if ok, code := cli.parseWebFlagsOrExit(fs, args, browserApp); !ok {
		return code
	}
	if ok, code := cli.requireExactPositionalArgsOrExit(fs, 1, "usage: "+usageText["queue api play"]); !ok {
		return code
	}

	opCtx, cancel := context.WithTimeout(ctx, queueAPIOperationTimeout)
	defer cancel()
	client, _ := cli.newAuthenticatedClient(cfg)
	snapshot, err := fetchUpNextWithRetry(opCtx, client, "0")
	if err != nil {
		fmt.Fprintf(cli.stderr, "queue api play: failed to fetch queue: %v\n", err)
		if authutil.IsUnauthorizedError(err) {
			cli.printAuthRecoveryHint()
		}
		return 1
	}
	if err := snapshot.RequireCompleteQueue(); err != nil {
		fmt.Fprintf(cli.stderr, "queue api play: failed to parse queue: %v\n", err)
		return 1
	}
	queue := playbackOccurrences(snapshot.Episodes)
	candidates := filterQueueOccurrences(queue, *search)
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
		title := strings.TrimSpace(target.Episode.Title)
		if title == "" {
			title = "(untitled)"
		}
		fmt.Fprintf(cli.stdout, "dry-run: would play in web player: %s (%s)\n", title, target.Episode.UUID)
		return 0
	}

	// Do not charge the time spent choosing against playback.
	if prompted {
		var stop context.CancelFunc
		opCtx, stop = context.WithTimeout(ctx, queueAPIOperationTimeout)
		defer stop()
	}
	return cli.playEpisodeInWebPlayer(opCtx, *browser, *browserApp, *urlContains, *webBase, target.Episode)
}

func (cli invocation) runQueueAPIPick(args []string, cfg config.Config, ctx context.Context) int {
	fs := flag.NewFlagSet("queue api pick", flag.ContinueOnError)
	fs.SetOutput(cli.stderr)
	browser := fs.String("browser", cfg.Browser, `browser name`)
	browserApp := fs.String("browser-app", cfg.BrowserApp, `macOS application name (optional)`)
	urlContains := fs.String("url-contains", cfg.URLContains, `substring to match the Pocket Casts tab URL`)
	webBase := fs.String("web-base", "https://play.pocketcasts.com", "web player base URL")
	search := fs.String("search", "", "filter by substring in title before showing picker")
	limit := fs.Int("limit", 0, "limit items in picker (0 = no limit)")
	recent := fs.Bool("recent", false, "sort candidate episodes by published date (newest first)")
	unplayed := fs.Bool("unplayed", false, "show only episodes with no saved progress")
	inProgress := fs.Bool("in-progress", false, "show only episodes with saved progress")
	noPlay := fs.Bool("no-play", false, "only print selected UUID (do not start playback)")
	if ok, code := cli.parseWebFlagsOrExit(fs, args, browserApp); !ok {
		return code
	}
	if ok, code := cli.requireNoPositionalArgsOrExit(fs, "usage: pocketcastsctl queue api pick [--search q] [--limit N] [--recent] [--unplayed|--in-progress] [--no-play] [--browser <name>] [--browser-app <app>] [--url-contains needle] [--web-base url]"); !ok {
		return code
	}
	if *unplayed && *inProgress {
		fmt.Fprintln(cli.stderr, "queue api pick: use only one of --unplayed or --in-progress")
		return 2
	}

	fetchCtx, fetchCancel := context.WithTimeout(ctx, queueAPIOperationTimeout)
	client, _ := cli.newAuthenticatedClient(cfg)
	snapshot, err := fetchUpNextWithRetry(fetchCtx, client, "0")
	fetchCancel()
	if err != nil {
		fmt.Fprintf(cli.stderr, "queue api pick: failed to fetch queue: %v\n", err)
		if authutil.IsUnauthorizedError(err) {
			cli.printAuthRecoveryHint()
		}
		return 1
	}
	if err := snapshot.RequireCompleteQueue(); err != nil {
		fmt.Fprintf(cli.stderr, "queue api pick: failed to parse queue: %v\n", err)
		return 1
	}
	eps := snapshot.Episodes
	progress := snapshot.Progress
	candidates := applyQueueOccurrenceFilters(playbackOccurrences(eps), progress, *search, *recent, *unplayed, *inProgress)
	if *limit > 0 && *limit < len(candidates) {
		candidates = candidates[:*limit]
	}
	if len(candidates) == 0 {
		fmt.Fprintln(cli.stderr, "queue api pick: no episodes matched")
		return 1
	}

	chosen, err := cli.pickEpisodeInteractive(candidates)
	if err != nil {
		fmt.Fprintf(cli.stderr, "queue api pick: %v\n", err)
		return 1
	}
	if *noPlay {
		return cli.renderEpisodeUUIDs("queue api pick", chosen.Episode.UUID)
	}
	playCtx, playCancel := context.WithTimeout(ctx, queueAPIOperationTimeout)
	defer playCancel()
	return cli.playEpisodeInWebPlayer(playCtx, *browser, *browserApp, *urlContains, *webBase, chosen.Episode)
}
