package main

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"pocketcastsctl/internal/browsercontrol"
	"pocketcastsctl/internal/config"
	"pocketcastsctl/internal/upnextcache"
)

func (cli invocation) runQueue(args []string, cfg config.Config) int {
	if len(args) == 0 || isHelpArg(args[0]) {
		return cli.runHelp([]string{"queue"})
	}
	if args[0] == "api" {
		return cli.runQueueAPI(args[1:], cfg)
	}
	if args[0] != "ls" {
		fmt.Fprintf(cli.stderr, "unknown queue subcommand: %s\n", args[0])
		return 2
	}

	fs := cli.commandFlags("queue ls")
	jsonOut := fs.Bool("json", false, "output JSON (cannot combine with --plain)")
	plain := fs.Bool("plain", false, "tab-separated output (index, title, href), cannot combine with --json")
	search := fs.String("search", "", "filter by substring in title")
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
	if *jsonOut && *plain {
		cli.errln("error: Choose either --json or --plain.")
		return 2
	}

	controller, target, code := cli.prepareWebController(web, "queue ls")
	if code != 0 {
		return code
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var items []browsercontrol.QueueItem
	err := retryBrowserRead(ctx, func() error {
		var listErr error
		items, listErr = controller.QueueList(ctx)
		return listErr
	})
	if err != nil {
		target.printFailure(cli.stderr, "queue ls", err)
		return 1
	}
	if *jsonOut && strings.TrimSpace(*search) == "" && len(items) > 0 {
		return cli.renderJSON(fs.Name(), items[:limitedCount(len(items), *limit)])
	}
	rows := filterQueueItems(items, *search, *limit)
	if len(rows) == 0 {
		fmt.Fprintln(cli.stderr, "queue ls: no items matched")
		return 1
	}

	if *jsonOut {
		return cli.renderJSON("queue ls", rows)
	}

	out := cli.checkedStdout()
	for _, it := range rows {
		title := it.Title
		trimmed := strings.TrimSpace(title)
		if trimmed == "" {
			title = "(untitled)"
			trimmed = title
		}
		if *plain {
			fmt.Fprintf(out, "%d\t%s\t%s\n", it.number,
				plainQueueField(trimmed), plainQueueField(strings.TrimSpace(it.Href)))
			if out.err != nil {
				return cli.plainStatus("queue ls", out.err)
			}
			continue
		}
		if it.Href != "" {
			fmt.Fprintf(out, "%2d. %s  %s\n", it.number, title, it.Href)
		} else {
			fmt.Fprintf(out, "%2d. %s\n", it.number, title)
		}
		if out.err != nil {
			break
		}
	}
	return cli.outputStatus(fs.Name(), out.err)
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

	serverModified := strconv.FormatInt(time.Now().UnixMilli(), 10)
	switch args[0] {
	case "rm":
		return cli.runQueueAPIRemove(args[1:], cfg, ctx, serverModified)
	case "bump", "move", "dedupe":
		return cli.runQueueAPIReorder(args[0], args[1:], cfg, ctx)
	case "ls":
		ctx = upnextcache.ReadOnly(ctx, cfg, cli.listing)
		return cli.runQueueAPILS(args[1:], cfg, ctx, serverModified)
	case "add":
		return cli.runQueueAPIAdd(args[1:], cfg, ctx, serverModified)
	case "play":
		return cli.runQueueAPIPlay(args[1:], cfg, ctx)
	case "pick":
		return cli.runQueueAPIPick(args[1:], cfg, ctx)
	default:
		fmt.Fprintf(cli.stderr, "unknown queue api subcommand: %s\n", args[0])
		return 2
	}
}
