package main

import (
	"context"
	"flag"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"pocketcastsctl/internal/config"
	"pocketcastsctl/internal/pocketcasts"
)

func (cli commandHost) newQueueReorderFlags(topic string) (fs *flag.FlagSet, dryRun, jsonOut, raw *bool) {
	fs = cli.commandFlags(topic)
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
	if ok, code := cli.requireExactPositionalArgsOrExit(fs, arity); !ok {
		return code
	}
	if *jsonOut && *raw {
		cli.errln(topic + ": use only one of --json or --raw")
		return 2
	}

	snapshot, err := cli.loadCompleteQueue(ctx, cfg)
	if err != nil {
		cli.printQueueError(topic, err)
		return 1
	}
	eps := snapshot.Episodes
	if len(eps) == 0 {
		cli.errln(topic + ": queue is empty")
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
	reordered := eps
	if target.QueueIndex != toIndex-1 {
		reordered = moveEpisodeToPosition(eps, target.QueueIndex, toIndex-1)
	}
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

type reorderPreview struct {
	Action       string   `json:"action"`
	Changed      bool     `json:"changed"`
	CurrentCount int      `json:"current_count"`
	DryRun       bool     `json:"dry_run"`
	FromIndex    int      `json:"from_index"`
	RemovedUUIDs []string `json:"removed_uuids"`
	Selector     string   `json:"selector"`
	TargetCount  int      `json:"target_count"`
	Title        string   `json:"title"`
	ToIndex      int      `json:"to_index"`
	UUID         string   `json:"uuid"`
}

func (cli commandHost) printQueueReorderPlan(action string, current, target []pocketcasts.UpNextEpisode, summary queueReorderSummary, jsonOut bool) int {
	if jsonOut {
		out := reorderPreview{
			Action: action, Changed: summary.Changed, CurrentCount: len(current), DryRun: true,
			FromIndex: summary.From, RemovedUUIDs: summary.Removed, Selector: summary.Selector,
			TargetCount: len(target), Title: summary.Title, ToIndex: summary.To, UUID: summary.UUID,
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
			if _, err := fmt.Fprintf(out, "  - %s\n", id); err != nil {
				break
			}
		}
	default:
		fmt.Fprintf(out, "episode: %s (%s)\n", displayField(summary.Title), shortUUID(summary.UUID))
		fmt.Fprintf(out, "from: %d -> to: %d\n", summary.From, summary.To)
	}
	return cli.plainStatus("queue api "+action, out.err)
}

type reorderNoop struct {
	Action  string `json:"action"`
	Changed bool   `json:"changed"`
	Status  string `json:"status"`
}

func (cli commandHost) printQueueReorderNoop(action string, jsonOut bool) int {
	command := "queue api " + action
	if jsonOut {
		out := reorderNoop{Action: action, Status: "no-op"}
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
	// Shift only the intervening rows. Delete and insert would each move
	// the entire suffix, even for an adjacent swap near the front.
	out := slices.Clone(eps)
	if from < to {
		copy(out[from:to], eps[from+1:to+1])
	} else {
		copy(out[to+1:from+1], eps[to:from])
	}
	out[to] = eps[from]
	return out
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

// The planner only reads the result. Reuse the input until a duplicate
// actually changes the queue.
func dedupeEpisodes(eps []pocketcasts.UpNextEpisode) ([]pocketcasts.UpNextEpisode, []string) {
	seen := make(map[string]bool, len(eps))
	unique := eps
	removed := make([]string, 0)
	for i, ep := range eps {
		id := ep.EpisodeKey()
		if seen[id] {
			if len(removed) == 0 {
				unique = make([]pocketcasts.UpNextEpisode, i, len(eps)-1)
				copy(unique, eps[:i])
			}
			removed = append(removed, strings.TrimSpace(ep.UUID))
			continue
		}
		seen[id] = true
		if len(removed) > 0 {
			unique = append(unique, ep)
		}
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
