package main

import (
	"fmt"

	"pocketcastsctl/internal/browsercontrol"
	"pocketcastsctl/internal/config"
)

func (cli invocation) runWebLogin(args []string, cfg config.Config) int {
	fs := cli.commandFlags("web login")
	web := newWebControlFlags(cfg)
	web.registerBrowser(fs)
	openURL := fs.String("url", defaultWebPlayerURL, "URL to open once (explicit browser preferences are saved)")
	if ok, code := cli.parseFlagsOrExit(fs, args); !ok {
		return code
	}
	if ok, code := cli.requireExactPositionalArgsOrExit(fs, 0); !ok {
		return code
	}
	explicitBrowser, explicitBrowserApp := resolveBrowserFlags(fs, &web.browserApp)
	target := cli.newBrowserTarget(web.browser, web.browserApp, web.urlContains)
	if err := target.Validate(); err != nil {
		fmt.Fprintln(cli.stderr, "web login:", err)
		return 2
	}
	if err := target.applicationError(); err != nil {
		target.printFailure(cli.stderr, "web login", err)
		return 1
	}
	launchArgs, err := target.launchArguments()
	if err != nil {
		target.printFailure(cli.stderr, "web login", err)
		return 1
	}
	open := cli.openWebLoginBrowser
	if open == nil {
		open = cli.openInBrowser
	}
	if err := open(target.AppName, *openURL, launchArgs...); err != nil {
		target.printFailure(cli.stderr, "web login", err)
		return 1
	}
	if explicitBrowser || explicitBrowserApp {
		update := config.BrowserUpdate{BrowserApp: &web.browserApp}
		if explicitBrowser {
			// The app override may select a different scripting target.
			name := browsercontrol.ResolveBrowser(web.browser, "").Name
			update.Browser = &name
		}
		if _, err := config.UpdateBrowser(update); err != nil {
			fmt.Fprintf(cli.stderr, "web login: browser opened, but failed to save browser preference: %v. Check config show --saved before retrying.\n", err)
			return 1
		}
	}
	if err := cli.writeLine("opened Pocket Casts in " + target.AppName); err != nil {
		cli.errf("web login: browser opened, but writing the confirmation failed: %v. Check the browser and config show --saved before retrying.\n", err)
		return 1
	}
	return 0
}
