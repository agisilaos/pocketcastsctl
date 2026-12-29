package main

import (
	"fmt"

	"pocketcastsctl/internal/config"
)

func (cli invocation) runWebTabs(args []string, cfg config.Config) int {
	fs := cli.commandFlags("web tabs")
	web := newWebControlFlags(cfg)
	web.registerBrowser(fs)
	jsonOut := fs.Bool("json", false, "output JSON")
	plain := fs.Bool("plain", false, "plain line-oriented output")
	if ok, code := cli.parseWebFlagsOrExit(fs, args, &web.browserApp); !ok {
		return code
	}
	if ok, code := cli.requireExactPositionalArgsOrExit(fs, 0); !ok {
		return code
	}
	if *jsonOut && *plain {
		fmt.Fprintln(cli.stderr, "web tabs: use only one of --json or --plain")
		return 2
	}
	web.urlContains = "pocketcasts" // TabURLs lists every tab.
	controller, target, code := cli.prepareWebController(web, fs.Name())
	if code != 0 {
		return code
	}
	urls, err := readBrowser(controller.TabURLs)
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
		if *plain {
			u = plainQueueField(u)
		} else {
			u = displayField(u)
		}
		if err := cli.writeLine(u); err != nil {
			return cli.plainStatus("web tabs", err)
		}
	}
	return 0
}
