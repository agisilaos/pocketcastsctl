package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"pocketcastsctl/internal/authutil"
	"pocketcastsctl/internal/config"
	"pocketcastsctl/internal/pocketcasts"
)

func (cli invocation) queueReorderEpisodes(ctx context.Context, cfg config.Config) ([]pocketcasts.UpNextEpisode, error) {
	// The API client appends paths to the base string. A query or fragment
	// would swallow the list path and send the POST to a different route.
	if strings.ContainsAny(cfg.APIBaseURL, "?#") {
		return nil, errors.New("API base URL must not contain a query or fragment")
	}
	client, _ := cli.newAuthenticatedClient(cfg)
	snapshot, err := fetchUpNextWithRetry(ctx, client, "0")
	if err != nil {
		return nil, fmt.Errorf("failed to fetch queue: %w", err)
	}
	if err := snapshot.RequireCompleteQueue(); err != nil {
		return nil, fmt.Errorf("failed to parse queue: %w", err)
	}
	if len(snapshot.Episodes) == 0 {
		return nil, errors.New("queue is empty")
	}
	return snapshot.Episodes, nil
}

func (cli commandHost) newQueueReorderFlags(topic string) (fs *flag.FlagSet, dryRun, jsonOut, raw *bool) {
	fs = flag.NewFlagSet(topic, flag.ContinueOnError)
	fs.SetOutput(cli.stderr)
	dryRun = fs.Bool("dry-run", false, "show what would change")
	jsonOut = fs.Bool("json", false, "print the preview or no-change result as JSON")
	raw = fs.Bool("raw", false, "accepted for compatibility (no effect on output)")
	fs.Usage = func() {
		fmt.Fprint(fs.Output(), queueReorderHelpText(topic))
		fs.PrintDefaults()
	}
	return fs, dryRun, jsonOut, raw
}

func (cli invocation) runQueueAPIBump(args []string, cfg config.Config, ctx context.Context) int {
	fs, dryRun, jsonOut, raw := cli.newQueueReorderFlags("queue api bump")
	if ok, code := cli.parseFlagsOrExit(fs, args); !ok {
		return code
	}
	if ok, code := cli.requireExactPositionalArgsOrExit(fs, 1, "usage: pocketcastsctl queue api bump <index|uuid> [--dry-run] [--json] [--raw]"); !ok {
		return code
	}
	if *jsonOut && *raw {
		cli.errln("queue api bump: use only one of --json or --raw")
		return 2
	}

	eps, err := cli.queueReorderEpisodes(ctx, cfg)
	if err != nil {
		cli.errf("queue api bump: %v\n", err)
		if authutil.IsUnauthorizedError(err) {
			cli.printAuthRecoveryHint()
		}
		return 1
	}

	target, err := selectEpisode(queueOccurrences(eps), fs.Arg(0))
	if err != nil {
		cli.errf("queue api bump: %v\n", err)
		return 2
	}
	reordered := moveEpisodeToPosition(eps, target.QueueIndex, 0)
	return cli.finishQueueReorder("bump", eps, reordered, queueReorderSummary{
		Selector: fs.Arg(0),
		From:     target.QueueIndex + 1,
		To:       1,
		UUID:     strings.TrimSpace(target.Episode.UUID),
		Title:    safeEpisodeTitle(target.Episode),
	}, *dryRun, *jsonOut)
}

func (cli invocation) runQueueAPIMove(args []string, cfg config.Config, ctx context.Context) int {
	fs, dryRun, jsonOut, raw := cli.newQueueReorderFlags("queue api move")
	if ok, code := cli.parseFlagsOrExit(fs, args); !ok {
		return code
	}
	if ok, code := cli.requireExactPositionalArgsOrExit(fs, 2, "usage: pocketcastsctl queue api move <index|uuid> <to-index> [--dry-run] [--json] [--raw]"); !ok {
		return code
	}
	if *jsonOut && *raw {
		cli.errln("queue api move: use only one of --json or --raw")
		return 2
	}

	eps, err := cli.queueReorderEpisodes(ctx, cfg)
	if err != nil {
		cli.errf("queue api move: %v\n", err)
		if authutil.IsUnauthorizedError(err) {
			cli.printAuthRecoveryHint()
		}
		return 1
	}

	target, err := selectEpisode(queueOccurrences(eps), fs.Arg(0))
	if err != nil {
		cli.errf("queue api move: %v\n", err)
		return 2
	}
	toIndex, err := parseOneBasedIndex(fs.Arg(1), len(eps))
	if err != nil {
		cli.errf("queue api move: %v\n", err)
		return 2
	}
	reordered := moveEpisodeToPosition(eps, target.QueueIndex, toIndex-1)
	return cli.finishQueueReorder("move", eps, reordered, queueReorderSummary{
		Selector: fs.Arg(0),
		From:     target.QueueIndex + 1,
		To:       toIndex,
		UUID:     strings.TrimSpace(target.Episode.UUID),
		Title:    safeEpisodeTitle(target.Episode),
	}, *dryRun, *jsonOut)
}

func (cli invocation) runQueueAPIDedupe(args []string, cfg config.Config, ctx context.Context) int {
	fs, dryRun, jsonOut, raw := cli.newQueueReorderFlags("queue api dedupe")
	if ok, code := cli.parseFlagsOrExit(fs, args); !ok {
		return code
	}
	if ok, code := cli.requireNoPositionalArgsOrExit(fs, "usage: pocketcastsctl queue api dedupe [--dry-run] [--json] [--raw]"); !ok {
		return code
	}
	if *jsonOut && *raw {
		cli.errln("queue api dedupe: use only one of --json or --raw")
		return 2
	}

	eps, err := cli.queueReorderEpisodes(ctx, cfg)
	if err != nil {
		cli.errf("queue api dedupe: %v\n", err)
		if authutil.IsUnauthorizedError(err) {
			cli.printAuthRecoveryHint()
		}
		return 1
	}

	reordered, removed := dedupeEpisodes(eps)
	return cli.finishQueueReorder("dedupe", eps, reordered, queueReorderSummary{
		Removed: removed,
	}, *dryRun, *jsonOut)
}

type queueReorderSummary struct {
	Selector string
	From     int
	To       int
	UUID     string
	Title    string
	Changed  bool
	Removed  []string
}

func (cli commandHost) printQueueReorderPlan(action string, current, target []pocketcasts.UpNextEpisode, summary queueReorderSummary, jsonOut bool) int {
	if jsonOut {
		out := map[string]any{
			"action":        action,
			"dry_run":       true,
			"changed":       summary.Changed,
			"current_count": len(current),
			"target_count":  len(target),
			"selector":      summary.Selector,
			"from_index":    summary.From,
			"to_index":      summary.To,
			"uuid":          summary.UUID,
			"title":         summary.Title,
			"removed_uuids": summary.Removed,
		}
		if err := cli.printJSON(out); err != nil {
			cli.errf("failed to render JSON: %v\n", err)
			return 1
		}
		return 0
	}

	outf := cli.outprintf
	outf("dry-run: queue api %s\n", action)
	if !summary.Changed {
		cli.outln("queue already in the requested state")
		return 0
	}
	if action == "dedupe" {
		outf("would remove %d repeated queue occurrence(s)\n", len(summary.Removed))
		for _, id := range summary.Removed {
			outf("  - %s\n", id)
		}
		return 0
	}
	outf("episode: %s (%s)\n", summary.Title, shortUUID(summary.UUID))
	outf("from: %d -> to: %d\n", summary.From, summary.To)
	return 0
}

func (cli commandHost) printQueueReorderNoop(action string, jsonOut bool) int {
	if jsonOut {
		out := map[string]any{
			"action":  action,
			"changed": false,
			"status":  "no-op",
		}
		if err := cli.printJSON(out); err != nil {
			cli.errf("failed to render JSON: %v\n", err)
			return 1
		}
		return 0
	}
	cli.outprintf("queue api %s: no changes needed\n", action)
	return 0
}

func (cli commandHost) finishQueueReorder(action string, current, target []pocketcasts.UpNextEpisode, summary queueReorderSummary, dryRun, jsonOut bool) int {
	summary.Changed = !slices.Equal(current, target)
	if dryRun {
		return cli.printQueueReorderPlan(action, current, target, summary, jsonOut)
	}
	if !summary.Changed {
		return cli.printQueueReorderNoop(action, jsonOut)
	}
	// Clearing first loses entries on interruption. Replacement and individual
	// moves can overwrite concurrent additions even when readback matches.
	cli.errf("queue api %s failed: reordering can lose queue entries during sync. No changes sent. Use --dry-run to preview.\n", action)
	return 1
}

func moveEpisodeToPosition(eps []pocketcasts.UpNextEpisode, from, to int) []pocketcasts.UpNextEpisode {
	if from < 0 || from >= len(eps) || to < 0 || to >= len(eps) || from == to {
		out := make([]pocketcasts.UpNextEpisode, len(eps))
		copy(out, eps)
		return out
	}

	out := make([]pocketcasts.UpNextEpisode, 0, len(eps))
	item := eps[from]
	for i, ep := range eps {
		if i == from {
			continue
		}
		out = append(out, ep)
	}
	prefix := append([]pocketcasts.UpNextEpisode{}, out[:to]...)
	suffix := append([]pocketcasts.UpNextEpisode{}, out[to:]...)
	prefix = append(prefix, item)
	prefix = append(prefix, suffix...)
	return prefix
}

func parseOneBasedIndex(v string, max int) (int, error) {
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil {
		return 0, fmt.Errorf("invalid to-index %q (must be 1..%d)", v, max)
	}
	if n < 1 || n > max {
		return 0, fmt.Errorf("to-index out of range: %d (must be 1..%d)", n, max)
	}
	return n, nil
}

func dedupeEpisodes(eps []pocketcasts.UpNextEpisode) ([]pocketcasts.UpNextEpisode, []string) {
	seen := map[string]bool{}
	unique := make([]pocketcasts.UpNextEpisode, 0, len(eps))
	removed := make([]string, 0)
	for _, ep := range eps {
		id := ep.EpisodeKey()
		if id == "" {
			continue
		}
		if seen[id] {
			removed = append(removed, strings.TrimSpace(ep.UUID))
			continue
		}
		seen[id] = true
		unique = append(unique, ep)
	}
	return unique, removed
}

func safeEpisodeTitle(ep pocketcasts.UpNextEpisode) string {
	title := strings.TrimSpace(ep.Title)
	if title == "" {
		return "(untitled)"
	}
	return title
}

func shortUUID(id string) string {
	id = strings.TrimSpace(id)
	if len(id) <= shortIDLength {
		return id
	}
	return id[:shortIDLength]
}
