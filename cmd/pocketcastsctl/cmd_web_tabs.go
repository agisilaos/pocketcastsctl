package main

import (
	"context"
	"flag"
	"fmt"
	"time"

	"pocketcastsctl/internal/config"
)

func (cli invocation) runWebTabs(args []string, cfg config.Config) int {
	fs := flag.NewFlagSet("web tabs", flag.ContinueOnError)
	fs.SetOutput(cli.stderr)
	browser := fs.String("browser", cfg.Browser, `browser name`)
	browserApp := fs.String("browser-app", cfg.BrowserApp, `macOS application name (optional)`)
	jsonOut := fs.Bool("json", false, "output JSON")
	plain := fs.Bool("plain", false, "plain line-oriented output")
	if ok, code := cli.parseWebFlagsOrExit(fs, args, browserApp); !ok {
		return code
	}
	if ok, code := cli.requireExactPositionalArgsOrExit(fs, 0, "usage: "+usageText["web tabs"]); !ok {
		return code
	}
	if *jsonOut && *plain {
		fmt.Fprintln(cli.stderr, "web tabs: use only one of --json or --plain")
		return 2
	}
	controller, target, code := cli.prepareWebController(webControlFlags{
		browser:     *browser,
		browserApp:  *browserApp,
		urlContains: "pocketcasts", // not used for TabURLs
	}, fs.Name())
	if code != 0 {
		return code
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var urls []string
	err := retryBrowserRead(ctx, func() error {
		var tabErr error
		urls, tabErr = controller.TabURLs(ctx)
		return tabErr
	})
	if err != nil {
		target.printFailure(cli.stderr, "web tabs", err)
		return 1
	}
	if *jsonOut {
		if urls == nil {
			urls = []string{}
		}
		return cli.renderJSON("web tabs", urls)
	}
	if len(urls) == 0 && !*plain {
		return cli.plainStatus("web tabs", cli.writeLine("(no tabs found)"))
	}
	for _, u := range urls {
		if err := cli.writeLine(u); err != nil {
			return cli.plainStatus("web tabs", err)
		}
	}
	return 0
}
