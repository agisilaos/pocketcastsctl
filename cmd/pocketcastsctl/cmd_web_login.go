package main

import (
	"fmt"

	"pocketcastsctl/internal/browsercontrol"
	"pocketcastsctl/internal/config"
)

func (cli invocation) runWebLogin(args []string, cfg config.Config) int {
	fs := cli.commandFlags("web login")
	browser := fs.String("browser", cfg.Browser, "browser name")
	browserApp := fs.String("browser-app", cfg.BrowserApp, "macOS application name")
	openURL := fs.String("url", defaultWebPlayerURL, "Pocket Casts URL to open")
	if ok, code := cli.parseFlagsOrExit(fs, args); !ok {
		return code
	}
	if fs.NArg() != 0 {
		fmt.Fprintln(cli.stderr, "usage: pocketcastsctl web login [--browser name] [--browser-app app] [--url url]")
		return 2
	}
	explicitBrowser, explicitBrowserApp := resolveBrowserFlags(fs, browserApp)
	target := cli.newBrowserTarget(*browser, *browserApp, cfg.URLContains)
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
		update := config.BrowserUpdate{BrowserApp: browserApp}
		if explicitBrowser {
			// The app override may select a different scripting target.
			name := browsercontrol.ResolveBrowser(*browser, "").Name
			update.Browser = &name
		}
		if _, err := config.UpdateBrowser(update); err != nil {
			fmt.Fprintf(cli.stderr, "web login: failed to save browser preference: %v\n", err)
			return 1
		}
	}
	if err := cli.writeLine("opened Pocket Casts in " + target.AppName); err != nil {
		cli.errf("web login: browser opened, but writing the confirmation failed: %v. Check the browser and config show --saved before retrying.\n", err)
		return 1
	}
	return 0
}
