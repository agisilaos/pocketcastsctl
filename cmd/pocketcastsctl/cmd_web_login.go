package main

import (
	"flag"
	"fmt"

	"pocketcastsctl/internal/config"
)

func (cli invocation) runWebLogin(args []string, cfg config.Config) int {
	fs := flag.NewFlagSet("web login", flag.ContinueOnError)
	fs.SetOutput(cli.stderr)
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
	explicitBrowser := false
	explicitBrowserApp := false
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "browser":
			explicitBrowser = true
		case "browser-app":
			explicitBrowserApp = true
		}
	})
	if explicitBrowser && !explicitBrowserApp {
		*browserApp = ""
	}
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
		update := config.BrowserUpdate{}
		if explicitBrowser {
			update.Browser = &target.Name
			emptyApp := ""
			update.BrowserApp = &emptyApp
		}
		if explicitBrowserApp {
			update.BrowserApp = browserApp
		}
		if _, err := config.UpdateBrowser(update); err != nil {
			fmt.Fprintf(cli.stderr, "web login: failed to save browser preference: %v\n", err)
			return 1
		}
	}
	fmt.Fprintf(cli.stdout, "opened Pocket Casts in %s\n", target.AppName)
	return 0
}
