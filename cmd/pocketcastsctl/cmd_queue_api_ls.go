package main

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"golang.org/x/term"

	"pocketcastsctl/internal/config"
	"pocketcastsctl/internal/pocketcasts"
	"pocketcastsctl/internal/upnextcache"
)

const emptyUpNextMessage = "Up Next is empty. Add an episode in Pocket Casts, then run pocketcastsctl queue api ls again."

func (cli invocation) runQueueAPILS(args []string, cfg config.Config, ctx context.Context, serverModified string) int {
	fs := cli.commandFlags("queue api ls")
	raw := fs.Bool("raw", false, "fetch the original live response (ignores --search and --limit)")
	jsonOut := fs.Bool("json", false, "print an episode array with full UUIDs, or [] for no matches")
	plain := fs.Bool("plain", false, "print tab-separated position, title, ID and date (IDs expand when ambiguous)")
	countOnly := fs.Bool("count", false, "print only the number of episodes after filtering and paging")
	offset := fs.Int("offset", 0, "skip this many matches before applying the limit")
	show := fs.String("show-id", "", "match the full podcast UUID, ignoring case")
	unplayed := fs.Bool("unplayed", false, "only episodes without saved progress")
	inProgress := fs.Bool("in-progress", false, "only episodes with saved progress")
	limit := fs.Int("limit", 0, "limit matches after filtering (zero or negative means unlimited)")
	search := fs.String("search", "", "match a title substring, keeping original Up Next positions in numbered output")
	if ok, code := cli.parseFlagsOrExit(fs, args); !ok {
		return code
	}
	if ok, code := cli.requireExactPositionalArgsOrExit(fs, 0); !ok {
		return code
	}
	if *offset < 0 {
		cli.errln("queue api ls: --offset must be nonnegative")
		return 2
	}
	if *unplayed && *inProgress {
		cli.errln("queue api ls: choose either --unplayed or --in-progress")
		return 2
	}
	if *countOnly && (*plain || *jsonOut || *raw) {
		cli.errln("queue api ls: use --count without --plain, --json or --raw")
		return 2
	}
	if *raw && (*offset != 0 || *show != "" || *unplayed || *inProgress) {
		cli.errln("queue api ls: remove --raw to filter by show, progress or offset")
		return 2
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
	} else {
		ctx = upnextcache.ReadOnly(ctx, cfg, cli.listing)
	}
	client := cli.newAuthenticatedClient(cfg)
	snapshot, err := fetchUpNextWithRetry(ctx, client, serverModified)
	if err != nil {
		cli.printQueueError("queue api ls failed", err)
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
		if *jsonOut || *countOnly {
			fmt.Fprintln(cli.stderr, "error: Could not read the Up Next queue.")
			fmt.Fprintln(cli.stderr, "hint: Run pocketcastsctl queue --raw to inspect the response.")
			return 1
		}
		if diagnostic, ok := snapshot.ListingDiagnostic(); ok {
			if *plain {
				return cli.plainStatus("queue api ls", cli.writeLine(string(diagnostic)))
			}
			return cli.outputStatus(fs.Name(), cli.writeLine(string(diagnostic)))
		}
		fmt.Fprintf(cli.stderr, "queue api ls: %v. Use --raw to inspect the response.\n", err)
		return 1
	}

	episodes := snapshot.Episodes
	page := newQueuePage(len(episodes), *offset, *limit, episodeFilter(snapshot, *search, *show, *unplayed, *inProgress))
	if *countOnly {
		return cli.printPageCount(fs.Name(), page)
	}
	if *jsonOut {
		// Keep the original UUID spelling and encode an empty result as [].
		if page.match == nil && episodes != nil {
			return cli.renderJSON(fs.Name(), episodes[page.offset:page.offset+page.size])
		}
		matches := make([]pocketcasts.UpNextEpisode, 0, page.capacity())
		for i := range page.indices() {
			matches = append(matches, episodes[i])
		}
		return cli.renderJSON(fs.Name(), matches)
	}

	// Numbered output needs only the matching positions. Episode records
	// stay in the snapshot for prefix checks and formatting.
	positions := make([]int, 0, page.capacity())
	for i := range page.indices() {
		positions = append(positions, i)
	}
	if len(positions) == 0 {
		if *plain {
			return 0
		}
		message := emptyUpNextMessage
		if len(episodes) > 0 {
			message = "No episodes matched your search. Run pocketcastsctl queue api ls to see all of Up Next."
		}
		if *offset > 0 && len(episodes) > 0 {
			message = "No episodes on this page. Try a smaller --offset or omit it."
		}
		return cli.outputStatus(fs.Name(), cli.writeLine(message))
	}

	width := 0
	if !*plain {
		if columns, _, err := term.GetSize(terminalFD(cli.stdout)); err == nil {
			width = columns
			if width == 0 {
				width = 80
			}
		}
	}
	var names map[string]string
	var rows []terminalQueueRow
	if width > 0 {
		visible := episodes[:len(positions)]
		// Matches are strictly increasing. A leading run can borrow the snapshot.
		if positions[len(positions)-1] != len(positions)-1 {
			visible = make([]pocketcasts.UpNextEpisode, len(positions))
			for i, pos := range positions {
				visible[i] = episodes[pos]
			}
		}
		names = client.PodcastNames(ctx, visible)
		rows = make([]terminalQueueRow, 0, len(positions))
	}

	showIDs := width == 0 || width-queueIndent(positions[len(positions)-1]+1) >= minMetaRoom
	var ids map[string]prefixMatch
	if showIDs {
		ids = displayedPrefixes(episodes, positions, width > 0)
	}
	out := cli.checkedStdout()
	for _, pos := range positions {
		ep := &episodes[pos]
		var short string
		if showIDs {
			short = listingID(ep.UUID, len(episodes), ids)
		}
		if width > 0 {
			rows = append(rows, terminalQueueRow{episode: ep, number: pos + 1, id: strings.TrimSpace(short)})
			continue
		}

		title := safeEpisodeTitle(*ep)
		published := queueDate(strings.TrimSpace(ep.Published))
		if *plain {
			fmt.Fprintf(out, "%d\t%s\t%s\t%s\n", pos+1,
				plainQueueField(title), plainQueueField(short), plainQueueField(published))
			if out.err != nil {
				return cli.plainStatus("queue api ls", out.err)
			}
			continue
		}
		title = displayField(title)
		published = displayField(published)
		if published != "" {
			fmt.Fprintf(out, "%2d. %s  (%s)  %s\n", pos+1, title, short, published)
		} else {
			fmt.Fprintf(out, "%2d. %s  (%s)\n", pos+1, title, short)
		}
		if out.err != nil {
			break
		}
	}
	if width > 0 {
		cli.stdout = out
		cli.printTerminalQueue(rows, names, width)
	}
	return cli.outputStatus(fs.Name(), out.err)
}

func listingID(uuid string, count int, ids map[string]prefixMatch) string {
	short := shortUUID(uuid)
	// A zero-padded numeric prefix can also designate a position.
	var position int
	if len(short) > 0 && short[0] >= '0' && short[0] <= '9' && strings.Trim(short, "0123456789") == "" {
		position, _ = strconv.Atoi(short)
	}
	if (position > 0 && position <= count) || (ids != nil && ids[strings.ToLower(short)].ambiguous) {
		short = uuid
	}
	return short
}

// Keep at most ten characters even when the API returns a non-ISO date.
func queueDate(value string) string {
	if len(value) <= 10 {
		return value
	}
	remaining := 10
	for i := range value {
		if remaining == 0 {
			return value[:i]
		}
		remaining--
	}
	return value
}

// Only retain prefixes that can appear in the output. A hidden episode
// can still force a displayed match to use its full ID.
type prefixMatch struct {
	uuid      string
	ambiguous bool
}

func displayedPrefixes(episodes []pocketcasts.UpNextEpisode, visible []int, terminal bool) map[string]prefixMatch {
	if len(episodes) < 2 {
		return nil
	}
	ids := make(map[string]prefixMatch, len(visible))
	filtered := len(visible) < len(episodes)
	if filtered {
		for _, pos := range visible {
			id := episodes[pos].UUID
			if terminal {
				id = strings.TrimSpace(id)
			}
			ids[strings.ToLower(shortUUID(id))] = prefixMatch{uuid: id}
		}
	}
	remaining := len(ids)
	for i := range episodes {
		ep := &episodes[i]
		prefix := strings.ToLower(shortUUID(ep.UUID))
		match, seen := ids[prefix]
		if (!seen && filtered) || match.ambiguous {
			continue
		}
		id := ep.UUID
		if terminal {
			id = strings.TrimSpace(id)
		}
		if !seen {
			ids[prefix] = prefixMatch{uuid: id}
			continue
		}
		if !strings.EqualFold(match.uuid, id) {
			match.ambiguous = true
			ids[prefix] = match
			if filtered {
				remaining--
				if remaining == 0 {
					break
				}
			}
		}
	}
	return ids
}
