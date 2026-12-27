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

func (cli invocation) runQueueAPIReorder(action string, args []string, cfg config.Config, ctx context.Context) int {
	topic := "queue api " + action
	arity := map[string]int{"bump": 1, "move": 2, "dedupe": 0}[action]
	fs, dryRun, jsonOut, raw := cli.newQueueReorderFlags(topic)
	if ok, code := cli.parseFlagsOrExit(fs, args); !ok {
		return code
	}
	if ok, code := cli.requireExactPositionalArgsOrExit(fs, arity, "usage: "+usageText[fs.Name()]); !ok {
		return code
	}
	if *jsonOut && *raw {
		cli.errln(topic + ": use only one of --json or --raw")
		return 2
	}

	eps, err := cli.queueReorderEpisodes(ctx, cfg)
	if err != nil {
		cli.errf("%s: %v\n", topic, err)
		if authutil.IsUnauthorizedError(err) {
			cli.printAuthRecoveryHint()
		}
		return 1
	}

	if action == "dedupe" {
		reordered, removed := dedupeEpisodes(eps)
		return cli.finishQueueReorder(action, eps, reordered, queueReorderSummary{Removed: removed}, *dryRun, *jsonOut)
	}

	target, err := selectEpisode(queueOccurrences(eps), fs.Arg(0))
	if err != nil {
		cli.errf("%s: %v\n", topic, err)
		return 2
	}
	toIndex := 1
	if action == "move" {
		toIndex, err = parseOneBasedIndex(fs.Arg(1), len(eps))
		if err != nil {
			cli.errf("%s: %v\n", topic, err)
			return 2
		}
	}
	reordered := moveEpisodeToPosition(eps, target.QueueIndex, toIndex-1)
	return cli.finishQueueReorder(action, eps, reordered, queueReorderSummary{
		Selector: fs.Arg(0),
		From:     target.QueueIndex + 1,
		To:       toIndex,
		UUID:     strings.TrimSpace(target.Episode.UUID),
		Title:    safeEpisodeTitle(target.Episode),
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
		return cli.renderJSON("queue api "+action, out)
	}

	out := cli.checkedStdout()
	fmt.Fprintf(out, "dry-run: queue api %s\n", action)
	switch {
	case !summary.Changed:
		fmt.Fprintln(out, "queue already in the requested state")
	case action == "dedupe":
		fmt.Fprintf(out, "would remove %d repeated queue occurrence(s)\n", len(summary.Removed))
		for _, id := range summary.Removed {
			fmt.Fprintf(out, "  - %s\n", id)
		}
	default:
		fmt.Fprintf(out, "episode: %s (%s)\n", summary.Title, shortUUID(summary.UUID))
		fmt.Fprintf(out, "from: %d -> to: %d\n", summary.From, summary.To)
	}
	return cli.plainStatus("queue api "+action, out.err)
}

func (cli commandHost) printQueueReorderNoop(action string, jsonOut bool) int {
	command := "queue api " + action
	if jsonOut {
		out := map[string]any{
			"action":  action,
			"changed": false,
			"status":  "no-op",
		}
		return cli.renderJSON(command, out)
	}
	return cli.plainStatus(command, cli.writeLine(command+": no changes needed"))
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
	out := slices.Delete(slices.Clone(eps), from, from+1)
	return slices.Insert(out, to, eps[from])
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
