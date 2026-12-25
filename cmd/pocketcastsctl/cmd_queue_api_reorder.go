package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"

	"pocketcastsctl/internal/authutil"
	"pocketcastsctl/internal/config"
	"pocketcastsctl/internal/pocketcasts"
)

// Reject redirects before net/http can replay the list POST or include a
// sensitive Location in an error. Preserve HTTP errors for auth refresh.
type reorderTransport struct{}

func (reorderTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := http.DefaultTransport.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 400 && (resp.StatusCode != http.StatusOK || len(resp.Header.Values("Content-Range")) != 0) {
		resp.Body.Close()
		return nil, fmt.Errorf("expected a complete response without redirects (HTTP %d)", resp.StatusCode)
	}
	return resp, nil
}

func queueReorderEpisodes(ctx context.Context, cfg config.Config) ([]pocketcasts.UpNextEpisode, error) {
	// The API client appends paths to the base string. A query or fragment
	// would swallow the list path and send the POST to a different route.
	if strings.ContainsAny(cfg.APIBaseURL, "?#") {
		return nil, errors.New("API base URL must not contain a query or fragment")
	}
	client, _ := newAuthenticatedClientWithHTTP(cfg, &http.Client{Timeout: queueAPIOperationTimeout, Transport: reorderTransport{}})
	snapshot, err := fetchUpNextWithRetry(ctx, client, "0")
	if err != nil {
		return nil, fmt.Errorf("failed to fetch queue: %w", err)
	}
	if snapshot.ParseError != nil {
		return nil, fmt.Errorf("failed to parse queue: %w", snapshot.ParseError)
	}
	// The general reader can discover episodes in unrelated metadata. Only
	// explicit queue arrays can establish an order or a successful no-op.
	raw := bytes.TrimSpace(snapshot.Raw)
	if len(raw) == 0 || raw[0] != '[' {
		var fields map[string]json.RawMessage
		if json.Unmarshal(raw, &fields) != nil || (fields["episodes"] == nil && fields["up_next"] == nil) {
			return nil, errors.New("failed to parse queue: missing queue array")
		}
	}
	if len(snapshot.Episodes) == 0 {
		return nil, errors.New("queue is empty")
	}
	return snapshot.Episodes, nil
}

func runQueueAPIBump(args []string, cfg config.Config, ctx context.Context) int {
	fs := flag.NewFlagSet("queue api bump", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	dryRun := fs.Bool("dry-run", false, "print planned queue mutation and exit")
	jsonOut := fs.Bool("json", false, "output plan/result as JSON")
	raw := fs.Bool("raw", false, "output raw JSON response from final mutation call")
	if ok, code := parseFlagsOrExit(fs, args); !ok {
		return code
	}
	if ok, code := requireExactPositionalArgsOrExit(fs, 1, "usage: pocketcastsctl queue api bump <index|uuid> [--dry-run] [--json] [--raw]"); !ok {
		return code
	}
	if *jsonOut && *raw {
		errln("queue api bump: use only one of --json or --raw")
		return 2
	}

	eps, err := queueReorderEpisodes(ctx, cfg)
	if err != nil {
		errf("queue api bump: %v\n", err)
		if authutil.IsUnauthorizedError(err) {
			printAuthRecoveryHint()
		}
		return 1
	}

	target, err := selectEpisode(queueOccurrences(eps), fs.Arg(0))
	if err != nil {
		errf("queue api bump: %v\n", err)
		return 2
	}
	reordered := moveEpisodeToPosition(eps, target.QueueIndex, 0)
	return finishQueueReorder("bump", eps, reordered, queueReorderSummary{
		Selector: fs.Arg(0),
		From:     target.QueueIndex + 1,
		To:       1,
		UUID:     strings.TrimSpace(target.Episode.UUID),
		Title:    safeEpisodeTitle(target.Episode),
	}, *dryRun, *jsonOut)
}

func runQueueAPIMove(args []string, cfg config.Config, ctx context.Context) int {
	fs := flag.NewFlagSet("queue api move", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	dryRun := fs.Bool("dry-run", false, "print planned queue mutation and exit")
	jsonOut := fs.Bool("json", false, "output plan/result as JSON")
	raw := fs.Bool("raw", false, "output raw JSON response from final mutation call")
	if ok, code := parseFlagsOrExit(fs, args); !ok {
		return code
	}
	if ok, code := requireExactPositionalArgsOrExit(fs, 2, "usage: pocketcastsctl queue api move <index|uuid> <to-index> [--dry-run] [--json] [--raw]"); !ok {
		return code
	}
	if *jsonOut && *raw {
		errln("queue api move: use only one of --json or --raw")
		return 2
	}

	eps, err := queueReorderEpisodes(ctx, cfg)
	if err != nil {
		errf("queue api move: %v\n", err)
		if authutil.IsUnauthorizedError(err) {
			printAuthRecoveryHint()
		}
		return 1
	}

	target, err := selectEpisode(queueOccurrences(eps), fs.Arg(0))
	if err != nil {
		errf("queue api move: %v\n", err)
		return 2
	}
	toIndex, err := parseOneBasedIndex(fs.Arg(1), len(eps))
	if err != nil {
		errf("queue api move: %v\n", err)
		return 2
	}
	reordered := moveEpisodeToPosition(eps, target.QueueIndex, toIndex-1)
	return finishQueueReorder("move", eps, reordered, queueReorderSummary{
		Selector: fs.Arg(0),
		From:     target.QueueIndex + 1,
		To:       toIndex,
		UUID:     strings.TrimSpace(target.Episode.UUID),
		Title:    safeEpisodeTitle(target.Episode),
	}, *dryRun, *jsonOut)
}

func runQueueAPIDedupe(args []string, cfg config.Config, ctx context.Context) int {
	fs := flag.NewFlagSet("queue api dedupe", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	dryRun := fs.Bool("dry-run", false, "print planned queue mutation and exit")
	jsonOut := fs.Bool("json", false, "output plan/result as JSON")
	raw := fs.Bool("raw", false, "output raw JSON response from final mutation call")
	if ok, code := parseFlagsOrExit(fs, args); !ok {
		return code
	}
	if ok, code := requireNoPositionalArgsOrExit(fs, "usage: pocketcastsctl queue api dedupe [--dry-run] [--json] [--raw]"); !ok {
		return code
	}
	if *jsonOut && *raw {
		errln("queue api dedupe: use only one of --json or --raw")
		return 2
	}

	eps, err := queueReorderEpisodes(ctx, cfg)
	if err != nil {
		errf("queue api dedupe: %v\n", err)
		if authutil.IsUnauthorizedError(err) {
			printAuthRecoveryHint()
		}
		return 1
	}

	reordered, removed := dedupeEpisodes(eps)
	return finishQueueReorder("dedupe", eps, reordered, queueReorderSummary{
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

func printQueueReorderPlan(action string, current, target []pocketcasts.UpNextEpisode, summary queueReorderSummary, jsonOut bool) int {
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
		if err := printJSON(out); err != nil {
			errf("failed to render JSON: %v\n", err)
			return 1
		}
		return 0
	}

	outf := outprintf
	outf("dry-run: queue api %s\n", action)
	if !summary.Changed {
		outln("queue already in the requested state")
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

func printQueueReorderNoop(action string, jsonOut bool) int {
	if jsonOut {
		out := map[string]any{
			"action":  action,
			"changed": false,
			"status":  "no-op",
		}
		if err := printJSON(out); err != nil {
			errf("failed to render JSON: %v\n", err)
			return 1
		}
		return 0
	}
	outprintf("queue api %s: no changes needed\n", action)
	return 0
}

func finishQueueReorder(action string, current, target []pocketcasts.UpNextEpisode, summary queueReorderSummary, dryRun, jsonOut bool) int {
	summary.Changed = !slices.Equal(current, target)
	if dryRun {
		return printQueueReorderPlan(action, current, target, summary, jsonOut)
	}
	if !summary.Changed {
		return printQueueReorderNoop(action, jsonOut)
	}
	// Clearing first loses entries on interruption. Replacement and individual
	// moves can overwrite concurrent additions even when readback matches.
	errf("queue api %s failed: reordering can lose queue entries during sync. No changes sent. Use --dry-run to preview.\n", action)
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
		id := strings.TrimSpace(ep.UUID)
		if id == "" {
			continue
		}
		if seen[id] {
			removed = append(removed, id)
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
