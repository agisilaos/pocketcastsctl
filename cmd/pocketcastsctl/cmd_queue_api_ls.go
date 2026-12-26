package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"

	"golang.org/x/term"

	"pocketcastsctl/internal/authutil"
	"pocketcastsctl/internal/pocketcasts"
	"pocketcastsctl/internal/upnextcache"
)

const emptyUpNextMessage = "Up Next is empty. Add an episode in Pocket Casts, then run pocketcastsctl queue api ls again."

func runQueueAPILS(args []string, client *pocketcasts.Client, ctx context.Context, serverModified string) int {
	fs := flag.NewFlagSet("queue api ls", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	raw := fs.Bool("raw", false, "output raw JSON response")
	jsonOut := fs.Bool("json", false, "output simplified JSON (episodes only)")
	plain := fs.Bool("plain", false, "plain tab-separated output (index, title, uuid, published)")
	limit := fs.Int("limit", 0, "limit output items (0 = no limit)")
	search := fs.String("search", "", "filter by substring in title")
	if ok, code := parseFlagsOrExit(fs, args); !ok {
		return code
	}
	if ok, code := requireNoPositionalArgsOrExit(fs, "usage: "+usageText["queue api ls"]); !ok {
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
		fmt.Fprintln(os.Stderr, "queue api ls: use only one of --json, --plain, or --raw")
		return 2
	}

	if *raw {
		ctx = upnextcache.Live(ctx)
	}
	snapshot, err := fetchUpNextWithRetry(ctx, client, serverModified)
	if err != nil {
		fmt.Fprintf(os.Stderr, "queue api ls failed: %v\n", err)
		if authutil.IsUnauthorizedError(err) {
			printAuthRecoveryHint()
		}
		return 1
	}

	if *raw {
		fmt.Println(snapshot.RawResponse())
		return 0
	}

	if err := snapshot.RequireCompleteQueue(); err != nil {
		if *jsonOut {
			fmt.Fprintln(os.Stderr, "error: Could not read the Up Next queue.")
			fmt.Fprintln(os.Stderr, "hint: Run pocketcastsctl queue --raw to inspect the response.")
			return 1
		}
		if diagnostic, ok := snapshot.ListingDiagnostic(); ok {
			fmt.Println(string(diagnostic))
			return 0
		}
		fmt.Fprintf(os.Stderr, "queue api ls: %v. Use --raw to inspect the response.\n", err)
		return 1
	}

	occurrences := filterQueueOccurrences(queueOccurrences(snapshot.Episodes), *search)
	if len(occurrences) == 0 && !*plain && !*jsonOut {
		if len(snapshot.Episodes) == 0 {
			fmt.Println(emptyUpNextMessage)
		} else {
			fmt.Println("No episodes matched your search. Run pocketcastsctl queue api ls to see all of Up Next.")
		}
		return 0
	}
	if *limit > 0 && *limit < len(occurrences) {
		occurrences = occurrences[:*limit]
	}

	width := 0
	if !*plain && !*jsonOut && len(occurrences) > 0 {
		if columns, _, err := term.GetSize(int(os.Stdout.Fd())); err == nil {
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
			b, _ := json.MarshalIndent(episodes, "", "  ")
			fmt.Println(string(b))
			return 0
		}
		names = client.PodcastNames(ctx, episodes)
		rows = make([]terminalQueueRow, 0, len(occurrences))
	}

	// Check the whole snapshot. A conflicting ID may be hidden by a filter.
	ids := make(map[string]string, len(snapshot.Episodes))
	for _, ep := range snapshot.Episodes {
		if width > 0 {
			ep.UUID = strings.TrimSpace(ep.UUID)
		}
		prefix := strings.ToLower(shortUUID(ep.UUID))
		if previous, ok := ids[prefix]; ok && !strings.EqualFold(previous, ep.UUID) {
			ids[prefix] = ""
		} else {
			ids[prefix] = ep.UUID
		}
	}
	for _, occurrence := range occurrences {
		ep := occurrence.Episode
		short := shortUUID(ep.UUID)
		// A zero-padded numeric prefix can also designate a position.
		var position int
		if strings.Trim(short, "0123456789") == "" {
			position, _ = strconv.Atoi(short)
		}
		if ids[strings.ToLower(short)] == "" || (position > 0 && position <= len(snapshot.Episodes)) {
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
			fmt.Printf("%d\t%s\t%s\t%s\n", occurrence.QueueIndex+1,
				plainQueueField(title), plainQueueField(short), plainQueueField(published))
			continue
		}
		if published != "" {
			fmt.Printf("%2d. %s  (%s)  %s\n", occurrence.QueueIndex+1, title, short, published)
		} else {
			fmt.Printf("%2d. %s  (%s)\n", occurrence.QueueIndex+1, title, short)
		}
	}
	if width > 0 {
		printTerminalQueue(rows, names, width)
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
