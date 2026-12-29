package main

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"pocketcastsctl/internal/config"
)

func (cli invocation) runQueue(args []string, cfg config.Config) int {
	if len(args) == 0 || isHelpArg(args[0]) {
		return cli.runHelp([]string{"queue"})
	}
	if args[0] == "inspect" {
		return cli.runQueueInspect(args[1:])
	}
	if args[0] == "compare" {
		return cli.runQueueCompare(args[1:])
	}
	if args[0] == "api" {
		return cli.runQueueAPI(args[1:], cfg)
	}
	if args[0] != "ls" {
		return cli.unknownSubcommand("queue", args[0])
	}

	fs := cli.commandFlags("queue ls")
	jsonOut := fs.Bool("json", false, "output JSON (cannot combine with --plain)")
	table := registerTable(fs)
	plain := fs.Bool("plain", false, "tab-separated output (index, title, href), cannot combine with --json")
	search := fs.String("search", "", "filter by substring in title")
	offset := fs.Int("offset", 0, "skip this many matching links before applying the limit")
	countOnly := fs.Bool("count", false, "print only the number of links after filtering and paging")
	limit := fs.Int("limit", 0, "limit output items (0 = no limit)")
	web := newWebControlFlags(cfg)
	web.register(fs)
	if ok, code := cli.parseWebFlagsOrExit(fs, args[1:], &web.browserApp); !ok {
		return code
	}

	if fs.NArg() != 0 {
		arg := fs.Arg(0)
		cli.errf("error: Unexpected argument %q.\n", arg)
		if len(args) == 2 && strings.TrimSpace(arg) != "" {
			cli.errln("hint: To search episodes, use --search.")
			// Only suggest a command when the quoted title is literal shell text.
			quoted := strconv.Quote(arg)
			if !strings.ContainsAny(quoted, "$`!\\") {
				cli.errf("\n  pocketcastsctl queue ls --search %s\n", quoted)
			}
		} else {
			cli.errln("hint: Run pocketcastsctl help queue ls for usage.")
		}
		return 2
	}
	if *offset < 0 {
		cli.errln("queue ls: --offset must be nonnegative")
		return 2
	}
	if err := table.selectRows(plain, *jsonOut || *countOnly); err != nil {
		cli.errf("%s: %v\n", fs.Name(), err)
		return 2
	}
	if *countOnly && (*plain || *jsonOut) {
		cli.errln("queue ls: use --count without --plain or --json")
		return 2
	}
	if *jsonOut && *plain {
		cli.errln("error: Choose either --json or --plain.")
		return 2
	}

	controller, target, code := cli.prepareWebController(web, "queue ls")
	if code != 0 {
		return code
	}

	items, err := readBrowser(controller.QueueList)
	if err != nil {
		target.printFailure(cli.stderr, "queue ls", err)
		return 1
	}
	page := webQueuePage(items, *search, *offset, *limit)
	if *countOnly {
		return cli.printPageCount(fs.Name(), page)
	}
	if *jsonOut {
		matches := pageValues(items, page)
		if len(matches) == 0 {
			return cli.noWebQueueMatches()
		}
		return cli.renderJSON(fs.Name(), matches)
	}
	out := cli.checkedStdout()
	found := false
	for i := range page.indices() {
		it := &items[i]
		if !found {
			if err := table.writeHeader(out); err != nil {
				return cli.plainStatus(fs.Name(), err)
			}
		}
		found = true
		title := it.Title
		trimmed := strings.TrimSpace(title)
		if trimmed == "" {
			title = "(untitled)"
			trimmed = title
		}
		if *plain {
			table.writeRow(out, strconv.Itoa(i+1), plainQueueField(trimmed), plainQueueField(strings.TrimSpace(it.Href)))
			if out.err != nil {
				return cli.tableStatus(table, out.err)
			}
			continue
		}
		title = displayField(title)
		if it.Href != "" {
			fmt.Fprintf(out, "%2d. %s  %s\n", i+1, title, displayField(it.Href))
		} else {
			fmt.Fprintf(out, "%2d. %s\n", i+1, title)
		}
		if out.err != nil {
			break
		}
	}
	if !found {
		return cli.noWebQueueMatches()
	}
	return cli.outputStatus(fs.Name(), out.err)
}

func (cli commandHost) noWebQueueMatches() int {
	cli.errln("queue ls: no items matched")
	return 1
}

func (cli invocation) runQueueAPI(args []string, cfg config.Config) int {
	if len(args) == 0 || isHelpArg(args[0]) {
		return cli.runHelp([]string{"queue", "api"})
	}

	// Interactive commands bound each operation separately so human input does
	// not consume the subsequent request or playback deadline.
	ctx := context.Background()
	if args[0] != "play" && args[0] != "pick" && args[0] != "rm" {
		var cancel context.CancelFunc
		ctx, cancel = cli.queueOperationContext(ctx)
		defer cancel()
	}

	serverModified := func() string { return strconv.FormatInt(time.Now().UnixMilli(), 10) }
	switch args[0] {
	case "rm":
		return cli.runQueueAPIRemove(args[1:], cfg, ctx, serverModified())
	case "bump", "move", "dedupe":
		return cli.runQueueAPIReorder(args[0], args[1:], cfg, ctx)
	case "stats", "shows", "periods", "repeats":
		return cli.runQueueSummary(ctx, cfg, args[0], args[1:], serverModified())
	case "ls":
		return cli.runQueueAPILS(args[1:], cfg, ctx, serverModified())
	case "add":
		return cli.runQueueAPIAdd(args[1:], cfg, ctx, serverModified())
	case "play":
		return cli.runQueueAPIPlay(args[1:], cfg, ctx)
	case "pick":
		return cli.runQueueAPIPick(args[1:], cfg, ctx)
	default:
		return cli.unknownSubcommand("queue api", args[0])
	}
}
