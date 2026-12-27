package main

import (
	"context"
	"flag"
	"fmt"
	"strconv"
	"strings"
	"time"

	"pocketcastsctl/internal/browsercontrol"
	"pocketcastsctl/internal/config"
	"pocketcastsctl/internal/upnextcache"
	"pocketcastsctl/internal/upnextretry"
)

const queueAPIOperationTimeout = upnextretry.QueueTimeout

func (cli invocation) runQueue(args []string, cfg config.Config) int {
	if len(args) == 0 || isHelpArg(args[0]) {
		cli.printQueueHelp()
		return 0
	}
	if args[0] == "api" {
		if len(args) > 1 && isHelpArg(args[1]) {
			cli.printQueueAPIHelp()
			return 0
		}
		return cli.runQueueAPI(args[1:], cfg)
	}
	if args[0] != "ls" {
		fmt.Fprintf(cli.stderr, "unknown queue subcommand: %s\n", args[0])
		return 2
	}

	fs := flag.NewFlagSet("queue ls", flag.ContinueOnError)
	fs.SetOutput(cli.stderr)
	jsonOut := fs.Bool("json", false, "output JSON (cannot combine with --plain)")
	plain := fs.Bool("plain", false, "tab-separated output (index, title, href), cannot combine with --json")
	search := fs.String("search", "", "filter by substring in title")
	limit := fs.Int("limit", 0, "limit output items (0 = no limit)")
	browser := fs.String("browser", cfg.Browser, `browser name`)
	browserApp := fs.String("browser-app", cfg.BrowserApp, `macOS application name (optional)`)
	urlContains := fs.String("url-contains", cfg.URLContains, `substring to match the Pocket Casts tab URL`)
	if ok, code := cli.parseWebFlagsOrExit(fs, args[1:], browserApp); !ok {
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

	controller, err := cli.webControllerFactory(browsercontrol.Options{
		Browser:     *browser,
		BrowserApp:  *browserApp,
		URLContains: *urlContains,
	})
	if err != nil {
		fmt.Fprintf(cli.stderr, "invalid browser options: %v\n", err)
		return 2
	}
	target := cli.newBrowserTarget(*browser, *browserApp, *urlContains)
	if err := target.applicationError(); err != nil {
		target.printFailure(cli.stderr, "queue ls", err)
		return 1
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var items []browsercontrol.QueueItem
	err = retryBrowserRead(ctx, func() error {
		var listErr error
		items, listErr = controller.QueueList(ctx)
		return listErr
	})
	if err != nil {
		target.printFailure(cli.stderr, "queue ls", err)
		return 1
	}
	rows := filterQueueItems(items, *search)
	if *limit > 0 && *limit < len(rows) {
		rows = rows[:*limit]
	}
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
		if strings.TrimSpace(title) == "" {
			title = "(untitled)"
		}
		if *plain {
			fmt.Fprintf(out, "%d\t%s\t%s\n", it.number,
				plainQueueField(strings.TrimSpace(title)), plainQueueField(strings.TrimSpace(it.Href)))
			if out.err != nil {
				return cli.plainStatus("queue ls", out.err)
			}
			continue
		}
		if it.Href != "" {
			fmt.Fprintf(cli.stdout, "%2d. %s  %s\n", it.number, title, it.Href)
		} else {
			fmt.Fprintf(cli.stdout, "%2d. %s\n", it.number, title)
		}
	}
	return 0
}

func (cli invocation) runQueueAPI(args []string, cfg config.Config) int {
	if len(args) == 0 || isHelpArg(args[0]) {
		cli.printQueueAPIHelp()
		return 0
	}

	// Interactive commands bound each operation separately so human input does
	// not consume the subsequent request or playback deadline.
	ctx := context.Background()
	if args[0] != "play" && args[0] != "pick" && args[0] != "rm" {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, queueAPIOperationTimeout)
		defer cancel()
	}

	serverModified := strconv.FormatInt(time.Now().UnixMilli(), 10)
	switch args[0] {
	case "rm":
		return cli.runQueueAPIRemove(args[1:], cfg, ctx, serverModified)
	case "bump":
		return cli.runQueueAPIBump(args[1:], cfg, ctx)
	case "move":
		return cli.runQueueAPIMove(args[1:], cfg, ctx)
	case "dedupe":
		return cli.runQueueAPIDedupe(args[1:], cfg, ctx)
	}
	switch args[0] {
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
