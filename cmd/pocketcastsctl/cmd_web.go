package main

import (
	"context"
	"flag"
	"fmt"
	"time"

	"pocketcastsctl/internal/browsercontrol"
	"pocketcastsctl/internal/config"
)

const episodeWebBase = "https://play.pocketcasts.com"

func (cli invocation) runWeb(args []string, cfg config.Config) int {
	if len(args) == 0 || isHelpArg(args[0]) {
		return cli.runHelp([]string{"web"})
	}

	switch args[0] {
	case "login":
		return cli.runWebLogin(args[1:], cfg)
	case "play":
		return cli.runPlay(args[1:], cfg, context.Background())
	case "pick":
		return cli.runPick(args[1:], cfg, context.Background(), false)
	case "continue":
		return cli.runContinue(args[1:], cfg, false)
	case "resume":
		return cli.runWebPlaybackAction(browsercontrol.ActionPlay, args[1:], cfg)
	case "pause":
		return cli.runWebPlaybackAction(browsercontrol.Action(args[0]), args[1:], cfg)
	case "status":
		return cli.runWebStatus(args[1:], cfg)
	default:
		return cli.unknownSubcommand("web", args[0])
	}
}

type webControlFlags struct {
	browser     string
	browserApp  string
	urlContains string
}

func newWebControlFlags(cfg config.Config) webControlFlags {
	return webControlFlags{
		browser:     cfg.Browser,
		browserApp:  cfg.BrowserApp,
		urlContains: cfg.URLContains,
	}
}

func (f *webControlFlags) register(fs *flag.FlagSet) {
	fs.StringVar(&f.browser, "browser", f.browser, "browser name")
}

func (f webControlFlags) controllerOptions() browsercontrol.Options {
	return browsercontrol.Options{
		Browser:     f.browser,
		BrowserApp:  f.browserApp,
		URLContains: f.urlContains,
	}
}

func (cli invocation) parseWebFlagsOrExit(fs *flag.FlagSet, args []string, app *string) (bool, int) {
	if ok, code := cli.parseFlagsOrExit(fs, args); !ok {
		return false, code
	}
	resolveBrowserFlags(fs, app)
	return true, 0
}

// An explicit browser supersedes a saved macOS application override.
func resolveBrowserFlags(fs *flag.FlagSet, appName *string) bool {
	explicit := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "browser" {
			explicit = true
			*appName = ""
		}
	})
	return explicit
}

func (cli invocation) prepareWebController(flags webControlFlags, operation string) (*browsercontrol.Controller, browserTarget, int) {
	controller, err := cli.webControllerFactory(flags.controllerOptions())
	if err != nil {
		fmt.Fprintf(cli.stderr, "invalid browser options: %v\n", err)
		return nil, browserTarget{}, 2
	}
	target := cli.newBrowserTarget(flags.browser, flags.browserApp, flags.urlContains)
	if err := target.applicationError(); err != nil {
		target.printFailure(cli.stderr, operation, err)
		return nil, browserTarget{}, 1
	}
	return controller, target, 0
}

func webActionName(action browsercontrol.Action) string {
	if action == browsercontrol.ActionPlay {
		return "resume"
	}
	return string(action)
}

func (cli invocation) runWebPlaybackAction(action browsercontrol.Action, args []string, cfg config.Config) int {
	command := "web " + webActionName(action)
	fs := cli.commandFlags(command)
	controlFlags := newWebControlFlags(cfg)
	controlFlags.register(fs)
	if ok, code := cli.parseWebFlagsOrExit(fs, args, &controlFlags.browserApp); !ok {
		return code
	}
	if ok, code := cli.requireExactPositionalArgsOrExit(fs, 0); !ok {
		return code
	}

	controller, target, code := cli.prepareWebController(controlFlags, webActionName(action))
	if code != 0 {
		return code
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	return cli.runWebAction(ctx, controller, action, target)
}

func (cli invocation) runWebStatus(args []string, cfg config.Config) int {
	const command = "web status"
	fs := cli.commandFlags(command)
	controlFlags := newWebControlFlags(cfg)
	controlFlags.register(fs)
	jsonOut := fs.Bool("json", false, "output JSON")
	plain := fs.Bool("plain", false, "plain output")
	if ok, code := cli.parseWebFlagsOrExit(fs, args, &controlFlags.browserApp); !ok {
		return code
	}
	if ok, code := cli.requireExactPositionalArgsOrExit(fs, 0); !ok {
		return code
	}
	if *jsonOut && *plain {
		fmt.Fprintln(cli.stderr, "web status: use only one of --json or --plain")
		return 2
	}

	controller, target, code := cli.prepareWebController(controlFlags, "status")
	if code != 0 {
		return code
	}

	st, err := readBrowser(controller.Status)
	if err != nil {
		target.printFailure(cli.stderr, "status", err)
		return 1
	}
	if *jsonOut {
		return cli.renderJSON("web status", st)
	}
	if *plain {
		return cli.plainStatus(command, cli.writeLine(string(st.State)))
	}
	out := cli.checkedStdout()
	cli.stdout = out
	cli.printWebStatusDetails(st)
	return cli.plainStatus(command, out.err)
}

func (cli commandHost) runWebAction(ctx context.Context, controller *browsercontrol.Controller, action browsercontrol.Action, target browserTarget) int {
	res, err := controller.Do(ctx, action)
	if err != nil {
		target.printFailure(cli.stderr, webActionName(action), err)
		return 1
	}
	label := res.Label
	if cli.stdoutIsTTY() {
		label = "Web Player: clicked “" + displayField(label) + "”."
	}
	if err := cli.writeLine(label); err != nil {
		cli.errf("web %s: clicked the control, but writing the confirmation failed: %v. Check the Web Player before retrying.\n", webActionName(action), err)
		return 1
	}
	return 0
}
