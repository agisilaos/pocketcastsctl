package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"slices"
	"strings"

	"pocketcastsctl/internal/config"
	"pocketcastsctl/internal/pocketcasts"
)

var episodeFieldFlags = []string{"uuid", "podcast", "title", "published", "url"}

func (cli invocation) runQueueAPIAdd(args []string, cfg config.Config, ctx context.Context, serverModified string) int {
	fs := cli.commandFlags("queue api add")
	episodeJSON := fs.String("episode-json", "", "one episode object containing uuid, mutually exclusive with individual fields")
	uuid := fs.String("uuid", "", "episode UUID (required unless using --episode-json)")
	podcast := fs.String("podcast", "", "podcast UUID")
	title := fs.String("title", "", "episode title")
	published := fs.String("published", "", "episode published RFC3339 timestamp")
	urlStr := fs.String("url", "", "direct audio URL for the episode, separate from the Web Player page")
	raw := fs.Bool("raw", false, "output raw JSON response")
	if ok, code := cli.parseFlagsOrExit(fs, args); !ok {
		return code
	}
	if ok, code := cli.requireExactPositionalArgsOrExit(fs, 0); !ok {
		return code
	}

	var hasJSON, hasFields bool
	fs.Visit(func(f *flag.Flag) {
		switch {
		case f.Name == "episode-json":
			hasJSON = true
		case slices.Contains(episodeFieldFlags, f.Name):
			hasFields = true
		}
	})
	if hasJSON && hasFields {
		fmt.Fprintln(cli.stderr, "queue api add: use either --episode-json or individual episode flags")
		return 2
	}
	var ep pocketcasts.UpNextEpisode
	if hasJSON {
		if err := json.Unmarshal([]byte(*episodeJSON), &ep); err != nil {
			fmt.Fprintf(cli.stderr, "invalid --episode-json: %v\n", err)
			return 2
		}
	} else {
		ep = pocketcasts.UpNextEpisode{
			UUID:      *uuid,
			Podcast:   strings.TrimSpace(*podcast),
			Title:     strings.TrimSpace(*title),
			Published: strings.TrimSpace(*published),
			URL:       strings.TrimSpace(*urlStr),
		}
	}
	ep.UUID = strings.TrimSpace(ep.UUID)
	if ep.UUID == "" {
		fmt.Fprintln(cli.stderr, "missing episode uuid; provide --uuid or --episode-json")
		return 2
	}

	client := cli.newAuthenticatedClient(cfg)
	body, err := client.UpNextPlayNext(ctx, ep, serverModified)
	if err != nil {
		cli.printQueueError("queue api add failed", err)
		return 1
	}
	return cli.renderQueueMutation("queue api add", body, *raw)
}

func (cli invocation) runQueueAPIRemove(args []string, cfg config.Config, ctx context.Context, serverModified string) int {
	fs := cli.commandFlags("queue api rm")
	raw := fs.Bool("raw", false, "output raw JSON response")
	dryRun := fs.Bool("dry-run", false, "print trimmed UUIDs without prompting or sending a removal request")
	force := fs.Bool("force", false, "remove without confirmation (required for non-interactive removal)")
	noInput := fs.Bool("no-input", false, "disable prompts (requires --force unless --dry-run)")
	if ok, code := cli.parseFlagsOrExit(fs, args); !ok {
		return code
	}
	cli.warnLegacyCredential(cfg)
	if fs.NArg() == 0 {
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
	if len(uuids) == 0 {
		fmt.Fprintln(cli.stderr, "no uuids provided")
		return 2
	}
	if *dryRun {
		return cli.renderEpisodeUUIDs("queue api rm", uuids...)
	}

	if !*force {
		if *noInput || !cli.stdinIsTTY() {
			fmt.Fprintln(cli.stderr, "queue api rm: non-interactive mode requires --force (or use --dry-run)")
			return 2
		}
		if _, err := fmt.Fprintf(cli.checkedStderr(), "Remove %d episode(s) from Up Next? [y/N]: ", len(uuids)); err != nil {
			cli.errf("\nqueue api rm: failed to write confirmation prompt: %v. No removal request sent.\n", err)
			return 1
		}
		line, err := bufio.NewReader(cli.stdin).ReadString('\n')
		answer := strings.ToLower(strings.TrimSpace(line))
		if err != nil || (answer != "y" && answer != "yes") {
			fmt.Fprintln(cli.stderr, "aborted")
			return 1
		}
	}

	client := cli.newQueueClient(cfg)
	mutationCtx, cancel := cli.queueOperationContext(ctx)
	defer cancel()
	body, err := client.UpNextRemove(mutationCtx, uuids, serverModified)
	if err != nil {
		cli.printQueueError("queue api rm failed", err)
		return 1
	}
	return cli.renderQueueMutation("queue api rm", body, *raw)
}

func (cli commandHost) renderQueueMutation(command string, body []byte, raw bool) int {
	if err := cli.printRawOrPrettyJSON(body, raw); err != nil {
		cli.errf("%s: request succeeded, but writing the response failed: %v. Check Up Next before retrying.\n", command, err)
		return 1
	}
	return 0
}
