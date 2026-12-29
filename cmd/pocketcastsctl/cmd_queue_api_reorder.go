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

	plan := reorderPreview{Action: action, CurrentCount: len(eps), TargetCount: len(eps), DryRun: *dryRun}
	if action == "dedupe" {
		plan.RemovedUUIDs, plan.Changed = repeatedUUIDs(eps, plan.DryRun)
		if plan.DryRun {
			plan.TargetCount -= len(plan.RemovedUUIDs)
		}
		return cli.finishQueueReorder(plan, *jsonOut)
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
	plan.Changed = moveChangesQueue(eps, target.QueueIndex, toIndex-1)
	if plan.DryRun {
		plan.Selector = fs.Arg(0)
		plan.FromIndex = target.QueueIndex + 1
		plan.ToIndex = toIndex
		plan.UUID = strings.TrimSpace(target.Episode.UUID)
		plan.Title = safeEpisodeTitle(target.Episode)
	}
	return cli.finishQueueReorder(plan, *jsonOut)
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

func (cli commandHost) printQueueReorderPlan(plan reorderPreview, jsonOut bool) int {
	action := plan.Action
	if jsonOut {
		return cli.renderJSON("queue api "+action, plan)
	}

	out := cli.checkedStdout()
	fmt.Fprintf(out, "dry-run: queue api %s\n", action)
	switch {
	case !plan.Changed:
		fmt.Fprintln(out, "queue already in the requested state")
	case action == "dedupe":
		fmt.Fprintf(out, "would remove %d repeated queue occurrence(s)\n", len(plan.RemovedUUIDs))
		for _, id := range plan.RemovedUUIDs {
			if _, err := fmt.Fprintf(out, "  - %s\n", id); err != nil {
				break
			}
		}
	default:
		fmt.Fprintf(out, "episode: %s (%s)\n", displayField(plan.Title), shortUUID(plan.UUID))
		fmt.Fprintf(out, "from: %d -> to: %d\n", plan.FromIndex, plan.ToIndex)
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

func (cli commandHost) finishQueueReorder(plan reorderPreview, jsonOut bool) int {
	action := plan.Action
	if plan.DryRun {
		return cli.printQueueReorderPlan(plan, jsonOut)
	}
	if !plan.Changed {
		return cli.printQueueReorderNoop(action, jsonOut)
	}
	// Clearing first loses entries on interruption. Replacement and individual
	// moves can overwrite concurrent additions even when readback matches.
	cli.errf("queue api %s failed: reordering can lose queue entries during sync. No changes sent. Use --dry-run to preview.\n", action)
	return 1
}

// Moving a row rotates the intervening range. The result is unchanged
// exactly when every adjacent pair in that range is equal, including metadata.
func moveChangesQueue(eps []pocketcasts.UpNextEpisode, from, to int) bool {
	lo, hi := min(from, to), max(from, to)
	return !slices.Equal(eps[lo:hi], eps[lo+1:hi+1])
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

// Outside previews the caller only needs to know whether any repeat exists.
func repeatedUUIDs(eps []pocketcasts.UpNextEpisode, preview bool) ([]string, bool) {
	removed := make([]string, 0)
	if len(eps) < 2 {
		return removed, false
	}
	seen := make(map[string]bool, len(eps))
	for i := range eps {
		id := eps[i].EpisodeKey()
		if seen[id] {
			if !preview {
				return nil, true
			}
			removed = append(removed, strings.TrimSpace(eps[i].UUID))
			continue
		}
		seen[id] = true
	}
	return removed, len(removed) > 0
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
