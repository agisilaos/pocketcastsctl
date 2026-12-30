package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"

	"strings"

	"pocketcastsctl/internal/config"
	"pocketcastsctl/internal/pocketcasts"
)

func (cli invocation) runQueueAPIAdd(args []string, cfg config.Config, ctx context.Context, serverModified string) int {
	fs := cli.commandFlags("queue api add")
	dryRun := fs.Bool("dry-run", false, "check Up Next without adding an episode")
	episodeJSON := fs.String("episode-json", "", "one episode object containing uuid, instead of a positional ID")
	if ok, code := cli.parseFlagsOrExit(fs, args); !ok {
		return code
	}
	hasJSON := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "episode-json" {
			hasJSON = true
		}
	})
	if hasJSON && fs.NArg() != 0 || !hasJSON && fs.NArg() > 1 {
		cli.errln("usage: " + usageText[fs.Name()])
		return 2
	}
	var ep pocketcasts.UpNextEpisode
	if hasJSON {
		if err := json.Unmarshal([]byte(*episodeJSON), &ep); err != nil {
			fmt.Fprintf(cli.stderr, "invalid --episode-json: %v\n", err)
			return 2
		}
	} else {
		ep.UUID = fs.Arg(0)
	}
	ep.UUID = strings.TrimSpace(ep.UUID)
	if ep.UUID == "" {
		fmt.Fprintln(cli.stderr, "missing episode uuid; provide a full episode UUID or --episode-json")
		return 2
	}

	if !pocketcasts.ValidEpisodeUUID(ep.UUID) {
		cli.errln("queue api add: expected a full episode UUID")
		return 2
	}
	client := cli.newAuthenticatedClient(cfg)
	if *dryRun {
		episodes, err := cli.mutationQueue(ctx, client)
		if err != nil {
			cli.printQueueError("queue api add", err)
			return 1
		}
		out := cli.checkedStdout()
		fmt.Fprintln(out, "Play Next preview")
		if t := displayField(ep.Title); t != "" {
			fmt.Fprintln(out, "Title supplied:", t)
		}
		fmt.Fprintln(out, "Episode ID:", ep.UUID)
		positions := episodePositions(episodes, ep.UUID)
		if len(positions) == 0 {
			fmt.Fprintln(out, "Not currently in Up Next.")
		}
		for _, i := range positions {
			fmt.Fprintf(out, "Already in Up Next at position %d.\n", i+1)
		}
		fmt.Fprintln(out, "No changes made.")
		return cli.outputStatus(fs.Name(), out.err)
	}
	body, err := client.UpNextPlayNext(ctx, ep, serverModified)
	if err != nil {
		cli.printQueueError("queue api add failed", err)
		return 1
	}
	if cli.playbackTerminal() {
		return cli.confirmQueueChange(ctx, client, fs.Name(), queueChange{ids: []string{ep.UUID}, adding: true})
	}
	return cli.renderQueueMutation("queue api add", body)
}

func (cli invocation) runQueueAPIRemove(args []string, cfg config.Config, ctx context.Context, serverModified string) int {
	fs := cli.commandFlags("queue api rm")
	dryRun := fs.Bool("dry-run", false, "check full episode UUIDs against Up Next without removing anything")
	force := fs.Bool("force", false, "remove without confirmation (required for non-interactive removal)")
	if ok, code := cli.parseFlagsOrExit(fs, args); !ok {
		return code
	}
	client := cli.newAuthenticatedClient(cfg)
	if fs.NArg() == 0 && (*force || !cli.playbackTerminal()) {
		cli.errln("usage: pocketcastsctl queue api rm <episode-uuid> [more-uuids...]")
		return 2
	}
	uuids := make([]string, 0, fs.NArg())
	for _, arg := range fs.Args() {
		u := strings.TrimSpace(arg)
		if strings.ContainsAny(u, "\r\n") {
			cli.errln("queue api rm: an episode UUID contains a line break. Pass each UUID as a separate argument.")
			return 2
		}
		if u != "" {
			uuids = append(uuids, u)
		}
	}
	if fs.NArg() == 0 {
		episodes, err := cli.mutationQueue(ctx, client)
		if err != nil {
			cli.printQueueError(fs.Name(), err)
			return 1
		}
		if len(episodes) == 0 {
			cli.errln("queue api rm: Up Next is empty")
			return 1
		}
		chosen, err := cli.pickEpisodeInteractive(playbackOccurrences(episodes), pickerMenu{removal: true})
		if err != nil {
			cli.errf("%s: %v\n", fs.Name(), err)
			return 1
		}
		// Recheck the selected ID against a fresh list below. The position may have changed.
		uuids = append(uuids, strings.TrimSpace(chosen.Episode.UUID))
	}
	if len(uuids) == 0 {
		fmt.Fprintln(cli.stderr, "no uuids provided")
		return 2
	}
	if !*dryRun && !*force && !cli.stdinIsTTY() {
		cli.errln("queue api rm: non-interactive mode requires --force (or use --dry-run)")
		return 2
	}
	var removedTitle string
	if *dryRun || !*force {
		seen := map[string]bool{}
		for _, id := range uuids {
			if !pocketcasts.ValidEpisodeUUID(id) {
				cli.errln("queue api rm: expected a full episode UUID, not a queue position or prefix")
				return 2
			}
			key := strings.ToLower(id)
			if seen[key] {
				cli.errln("queue api rm: duplicate episode UUID")
				return 2
			}
			seen[key] = true
		}
		episodes, err := cli.mutationQueue(ctx, client)
		if err != nil {
			cli.printQueueError("queue api rm", err)
			return 1
		}
		matches := episodeMatches(episodes, uuids)
		var preview strings.Builder
		for j, id := range uuids {
			match := matches[j]
			if match.count != 1 {
				cli.errf("queue api rm: expected one match for %s in Up Next, found %d. No episodes removed.\n", id, match.count)
				return 1
			}
			i := match.index
			if len(uuids) == 1 {
				removedTitle = displayField(safeEpisodeTitle(episodes[i]))
			}
			uuids[j] = strings.TrimSpace(episodes[i].UUID)
			fmt.Fprintf(&preview, "%d. %s  %s\n", i+1, displayField(episodes[i].Title), uuids[j])
		}
		if *dryRun {
			if !cli.stdoutIsTTY() {
				return cli.renderEpisodeUUIDs(fs.Name(), uuids...)
			}
			_, err := fmt.Fprint(cli.checkedStdout(), preview.String(), "No changes made.\n")
			return cli.outputStatus(fs.Name(), err)
		}
		if _, err := fmt.Fprintf(cli.checkedStderr(), "%sRemove %d episode(s) from Up Next? [y/N]: ", preview.String(), len(uuids)); err != nil {
			cli.errf("\nqueue api rm: failed to write confirmation prompt: %v. No removal request sent.\n", err)
			return 1
		}
		line, err := bufio.NewReader(cli.stdin).ReadString('\n')
		answer := strings.ToLower(strings.TrimSpace(line))
		if err != nil || (answer != "y" && answer != "yes") {
			fmt.Fprintln(cli.stderr, "Canceled. No episodes removed.")
			return 1
		}
	}

	mutationCtx, cancel := cli.queueOperationContext(ctx)
	defer cancel()
	body, err := client.UpNextRemove(mutationCtx, uuids, serverModified)
	if err != nil {
		cli.printQueueError("queue api rm failed", err)
		return 1
	}
	if !*force && cli.playbackTerminal() {
		return cli.confirmQueueChange(ctx, client, fs.Name(), queueChange{ids: uuids, removedTitle: removedTitle})
	}
	return cli.renderQueueMutation("queue api rm", body)
}

func (cli commandHost) renderQueueMutation(command string, body []byte) int {
	if err := cli.printResponse(body); err != nil {
		cli.errf("%s: request succeeded, but writing the response failed: %v. Check Up Next before retrying.\n", command, err)
		return 1
	}
	return 0
}

func (cli invocation) mutationQueue(ctx context.Context, client *pocketcasts.Client) ([]pocketcasts.UpNextEpisode, error) {
	readCtx, cancel := cli.queueOperationContext(ctx)
	defer cancel()
	snapshot, err := fetchCompleteQueue(readCtx, client)
	return snapshot.Episodes, err
}

func episodePositions(episodes []pocketcasts.UpNextEpisode, id string) []int {
	var matches []int
	for i := range episodes {
		if strings.EqualFold(strings.TrimSpace(episodes[i].UUID), id) {
			matches = append(matches, i)
		}
	}
	return matches
}

type episodeMatch struct {
	index int
	count int
}

// Batch removals supply distinct full UUIDs. Keep results in request order.
func episodeMatches(episodes []pocketcasts.UpNextEpisode, ids []string) []episodeMatch {
	matches := make([]episodeMatch, len(ids))
	if len(ids) == 1 {
		positions := episodePositions(episodes, ids[0])
		if len(positions) > 0 {
			matches[0] = episodeMatch{index: positions[0], count: len(positions)}
		}
		return matches
	}
	requested := make(map[string]int, len(ids))
	for j, id := range ids {
		requested[strings.ToLower(id)] = j
	}
	for i := range episodes {
		key := strings.ToLower(strings.TrimSpace(episodes[i].UUID))
		if j, ok := requested[key]; ok {
			matches[j].index = i
			matches[j].count++
		}
	}
	return matches
}

type queueChange struct {
	ids          []string
	adding       bool
	removedTitle string
}

func (cli invocation) confirmQueueChange(ctx context.Context, client *pocketcasts.Client, command string, change queueChange) int {
	episodes, err := cli.mutationQueue(ctx, client)
	if err == nil && change.adding {
		id := change.ids[0]
		matches := episodePositions(episodes, id)
		if len(matches) == 1 {
			i := matches[0]
			_, err := fmt.Fprintf(cli.checkedStdout(), "Confirmed in Up Next at position %d: %s\n", i+1, displayField(episodes[i].Title))
			return cli.queueConfirmationStatus(command, err)
		}
		err = fmt.Errorf("unexpected number of matches for %s: %d", displayField(id), len(matches))
	} else if err == nil {
		for j, match := range episodeMatches(episodes, change.ids) {
			if match.count > 0 {
				err = fmt.Errorf("unexpected number of matches for %s: %d", displayField(change.ids[j]), match.count)
				break
			}
		}
	}
	if err != nil {
		cli.errf("%s: request accepted, but could not verify the result (%v). Check Up Next before retrying.\n", command, err)
		return 1
	}
	if len(change.ids) == 1 {
		_, err = fmt.Fprintf(cli.checkedStdout(), "“%s” is no longer in Up Next.\n", change.removedTitle)
	} else {
		_, err = fmt.Fprintf(cli.checkedStdout(), "%d episodes are no longer in Up Next.\n", len(change.ids))
	}
	return cli.queueConfirmationStatus(command, err)
}

func (cli commandHost) queueConfirmationStatus(command string, err error) int {
	if err == nil {
		return 0
	}
	cli.errf("%s: Up Next change verified, but printing the confirmation failed: %v. Check Up Next before retrying.\n", command, err)
	return 1
}
