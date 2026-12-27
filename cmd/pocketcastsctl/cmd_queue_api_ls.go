package main

import (
	"context"
	"flag"
	"fmt"
	"strconv"
	"strings"

	"golang.org/x/term"

	"pocketcastsctl/internal/authutil"
	"pocketcastsctl/internal/config"
	"pocketcastsctl/internal/pocketcasts"
	"pocketcastsctl/internal/upnextcache"
)

const emptyUpNextMessage = "Up Next is empty. Add an episode in Pocket Casts, then run pocketcastsctl queue api ls again."

func (cli invocation) runQueueAPILS(args []string, cfg config.Config, ctx context.Context, serverModified string) int {
	fs := flag.NewFlagSet("queue api ls", flag.ContinueOnError)
	fs.SetOutput(cli.stderr)
	raw := fs.Bool("raw", false, "output raw JSON response")
	jsonOut := fs.Bool("json", false, "output simplified JSON (episodes only)")
	plain := fs.Bool("plain", false, "plain tab-separated output (index, title, uuid, published)")
	limit := fs.Int("limit", 0, "limit output items (0 = no limit)")
	search := fs.String("search", "", "filter by substring in title")
	if ok, code := cli.parseFlagsOrExit(fs, args); !ok {
		return code
	}
	if ok, code := cli.requireExactPositionalArgsOrExit(fs, 0, "usage: "+usageText["queue api ls"]); !ok {
		return code
	}
	outputModes := 0
	if *raw {
		outputModes++
	}
	if *jsonOut {
		outputModes++
	}
	if *plain {
		outputModes++
	}
	if outputModes > 1 {
		fmt.Fprintln(cli.stderr, "queue api ls: use only one of --json, --plain, or --raw")
		return 2
	}

	if *raw {
		ctx = upnextcache.Live(ctx)
	}
	client, _ := cli.newAuthenticatedClient(cfg)
	snapshot, err := fetchUpNextWithRetry(ctx, client, serverModified)
	if err != nil {
		fmt.Fprintf(cli.stderr, "queue api ls failed: %v\n", err)
		if authutil.IsUnauthorizedError(err) {
			cli.printAuthRecoveryHint()
		}
		return 1
	}

	if *raw {
		if err := cli.writeLine(snapshot.RawResponse()); err != nil {
			cli.errf("queue api ls: failed to write raw response: %v\n", err)
			return 1
		}
		return 0
	}

	if err := snapshot.RequireCompleteQueue(); err != nil {
		if *jsonOut {
			fmt.Fprintln(cli.stderr, "error: Could not read the Up Next queue.")
			fmt.Fprintln(cli.stderr, "hint: Run pocketcastsctl queue --raw to inspect the response.")
			return 1
		}
		if diagnostic, ok := snapshot.ListingDiagnostic(); ok {
			if *plain {
				return cli.plainStatus("queue api ls", cli.writeLine(string(diagnostic)))
			}
			fmt.Fprintln(cli.stdout, string(diagnostic))
			return 0
		}
		fmt.Fprintf(cli.stderr, "queue api ls: %v. Use --raw to inspect the response.\n", err)
		return 1
	}

	occurrences := filterQueueOccurrences(queueOccurrences(snapshot.Episodes), *search)
	if len(occurrences) == 0 && !*plain && !*jsonOut {
		if len(snapshot.Episodes) == 0 {
			fmt.Fprintln(cli.stdout, emptyUpNextMessage)
		} else {
			fmt.Fprintln(cli.stdout, "No episodes matched your search. Run pocketcastsctl queue api ls to see all of Up Next.")
		}
		return 0
	}
	if *limit > 0 && *limit < len(occurrences) {
		occurrences = occurrences[:*limit]
	}

	width := 0
	if !*plain && !*jsonOut && len(occurrences) > 0 {
		if columns, _, err := term.GetSize(terminalFD(cli.stdout)); err == nil {
			width = columns
			if width == 0 {
				width = 80
			}
		}
	}
	var names map[string]string
	var rows []terminalQueueRow
	if *jsonOut || width > 0 {
		episodes := make([]pocketcasts.UpNextEpisode, len(occurrences))
		for i, row := range occurrences {
			episodes[i] = row.Episode
		}
		if *jsonOut {
			return cli.renderJSON("queue api ls", episodes)
		}
		names = client.PodcastNames(ctx, episodes)
		rows = make([]terminalQueueRow, 0, len(occurrences))
	}

	// Check the whole snapshot. A conflicting ID may be hidden by a filter.
	type prefixMatch struct {
		uuid      string
		ambiguous bool
	}
	ids := make(map[string]prefixMatch, len(snapshot.Episodes))
	for _, ep := range snapshot.Episodes {
		if width > 0 {
			ep.UUID = strings.TrimSpace(ep.UUID)
		}
		prefix := strings.ToLower(shortUUID(ep.UUID))
		match, seen := ids[prefix]
		if !seen {
			ids[prefix] = prefixMatch{uuid: ep.UUID}
		} else if !strings.EqualFold(match.uuid, ep.UUID) {
			match.ambiguous = true
			ids[prefix] = match
		}
	}
	out := cli.checkedStdout()
	for _, occurrence := range occurrences {
		ep := occurrence.Episode
		short := shortUUID(ep.UUID)
		// A zero-padded numeric prefix can also designate a position.
		var position int
		if strings.Trim(short, "0123456789") == "" {
			position, _ = strconv.Atoi(short)
		}
		if ids[strings.ToLower(short)].ambiguous || (position > 0 && position <= len(snapshot.Episodes)) {
			short = ep.UUID
		}
		if width > 0 {
			rows = append(rows, terminalQueueRow{occurrence, strings.TrimSpace(short)})
			continue
		}
		title := strings.TrimSpace(ep.Title)
		if title == "" {
			title = "(untitled)"
		}
		published := queueDate(strings.TrimSpace(ep.Published))
		if *plain {
			fmt.Fprintf(out, "%d\t%s\t%s\t%s\n", occurrence.QueueIndex+1,
				plainQueueField(title), plainQueueField(short), plainQueueField(published))
			if out.err != nil {
				return cli.plainStatus("queue api ls", out.err)
			}
			continue
		}
		if published != "" {
			fmt.Fprintf(cli.stdout, "%2d. %s  (%s)  %s\n", occurrence.QueueIndex+1, title, short, published)
		} else {
			fmt.Fprintf(cli.stdout, "%2d. %s  (%s)\n", occurrence.QueueIndex+1, title, short)
		}
	}
	if width > 0 {
		cli.printTerminalQueue(rows, names, width)
	}
	return 0
}

// Keep at most ten characters even when the API returns a non-ISO date.
func queueDate(value string) string {
	remaining := 10
	for i := range value {
		if remaining == 0 {
			return value[:i]
		}
		remaining--
	}
	return value
}
