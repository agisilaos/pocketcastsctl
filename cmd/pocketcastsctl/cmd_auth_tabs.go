package main

import (
	"context"
	"flag"
	"fmt"
	"time"

	"pocketcastsctl/internal/browsercontrol"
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
	if ok, code := cli.requireNoPositionalArgsOrExit(fs, "usage: "+usageText["web tabs"]); !ok {
		return code
	}
	if *jsonOut && *plain {
		fmt.Fprintln(cli.stderr, "web tabs: use only one of --json or --plain")
		return 2
	}
	controller, err := cli.webControllerFactory(browsercontrol.Options{
		Browser:     *browser,
		BrowserApp:  *browserApp,
		URLContains: "pocketcasts", // not used for TabURLs
	})
	if err != nil {
		fmt.Fprintf(cli.stderr, "invalid browser options: %v\n", err)
		return 2
	}
	target := cli.newBrowserTarget(*browser, *browserApp, "pocketcasts")
	if err := target.applicationError(); err != nil {
		target.printFailure(cli.stderr, "web tabs", err)
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var urls []string
	err = retryBrowserRead(ctx, func() error {
		var tabErr error
		urls, tabErr = controller.TabURLs(ctx)
		return tabErr
	})
	if err != nil {
		target.printFailure(cli.stderr, "web tabs", err)
		return 1
	}
	if len(urls) == 0 {
		if *jsonOut {
			fmt.Fprintln(cli.stdout, "[]")
			return 0
		}
		if *plain {
			return 0
		}
		fmt.Fprintln(cli.stdout, "(no tabs found)")
		return 0
	}
	if *jsonOut {
		if err := cli.printJSON(urls); err != nil {
			cli.errf("failed to render web tabs JSON: %v\n", err)
			return 1
		}
		return 0
	}
	for _, u := range urls {
		fmt.Fprintln(cli.stdout, u)
	}
	return 0
}
