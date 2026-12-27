package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"strings"
	"time"

	"pocketcastsctl/internal/browsercontrol"
	"pocketcastsctl/internal/config"
	"pocketcastsctl/internal/har"
)

func (cli invocation) runWeb(args []string, cfg config.Config) int {
	if len(args) == 0 || isHelpArg(args[0]) {
		cli.printWebHelp()
		return 0
	}

	switch args[0] {
	case "login":
		return cli.runWebLogin(args[1:], cfg)
	case "tabs":
		return cli.runWebTabs(args[1:], cfg)
	case "play", "pause", "toggle", "next", "prev":
		return cli.runWebPlaybackAction(browsercontrol.Action(args[0]), args[1:], cfg)
	case "status":
		return cli.runWebStatus(args[1:], cfg)
	default:
		fmt.Fprintf(cli.stderr, "unknown web subcommand: %s\n", args[0])
		return 2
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
	fs.StringVar(&f.browser, "browser", f.browser, `browser name`)
	fs.StringVar(&f.browserApp, "browser-app", f.browserApp, `macOS application name (optional)`)
	fs.StringVar(&f.urlContains, "url-contains", f.urlContains, `substring to match the Pocket Casts tab URL`)
}

func (f webControlFlags) controllerOptions() browsercontrol.Options {
	return browsercontrol.Options{
		Browser:     f.browser,
		BrowserApp:  f.browserApp,
		URLContains: f.urlContains,
	}
}

func (cli invocation) webTarget(f webControlFlags) browserTarget {
	return cli.newBrowserTarget(f.browser, f.browserApp, f.urlContains)
}

func (cli invocation) parseWebFlagsOrExit(fs *flag.FlagSet, args []string, app *string) (bool, int) {
	if ok, code := cli.parseFlagsOrExit(fs, args); !ok {
		return false, code
	}
	resolveBrowserFlags(fs, app)
	return true, 0
}

func resolveBrowserFlags(fs *flag.FlagSet, appName *string) (browser, app bool) {
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "browser":
			browser = true
		case "browser-app":
			app = true
		}
	})
	if browser && !app {
		*appName = ""
	}
	return browser, app
}

func (cli invocation) runWebPlaybackAction(action browsercontrol.Action, args []string, cfg config.Config) int {
	command := "web " + string(action)
	fs := flag.NewFlagSet(command, flag.ContinueOnError)
	fs.SetOutput(cli.stderr)
	controlFlags := newWebControlFlags(cfg)
	controlFlags.register(fs)
	if ok, code := cli.parseWebFlagsOrExit(fs, args, &controlFlags.browserApp); !ok {
		return code
	}
	if ok, code := cli.requireNoPositionalArgsOrExit(fs, "usage: "+usageText[command]); !ok {
		return code
	}

	controller, err := cli.webControllerFactory(controlFlags.controllerOptions())
	if err != nil {
		fmt.Fprintf(cli.stderr, "invalid browser options: %v\n", err)
		return 2
	}
	target := cli.webTarget(controlFlags)
	if err := target.applicationError(); err != nil {
		target.printFailure(cli.stderr, string(action), err)
		return 1
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	return cli.runWebAction(ctx, controller, action, target)
}

func (cli invocation) runWebStatus(args []string, cfg config.Config) int {
	const command = "web status"
	fs := flag.NewFlagSet(command, flag.ContinueOnError)
	fs.SetOutput(cli.stderr)
	controlFlags := newWebControlFlags(cfg)
	controlFlags.register(fs)
	jsonOut := fs.Bool("json", false, "output JSON")
	plain := fs.Bool("plain", false, "plain output")
	details := fs.Bool("details", false, "show rich playback details")
	if ok, code := cli.parseWebFlagsOrExit(fs, args, &controlFlags.browserApp); !ok {
		return code
	}
	if ok, code := cli.requireNoPositionalArgsOrExit(fs, "usage: "+usageText[command]); !ok {
		return code
	}
	if *jsonOut && *plain {
		fmt.Fprintln(cli.stderr, "web status: use only one of --json or --plain")
		return 2
	}

	controller, err := cli.webControllerFactory(controlFlags.controllerOptions())
	if err != nil {
		fmt.Fprintf(cli.stderr, "invalid browser options: %v\n", err)
		return 2
	}
	target := cli.webTarget(controlFlags)
	if err := target.applicationError(); err != nil {
		target.printFailure(cli.stderr, "status", err)
		return 1
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var st browsercontrol.PlaybackSnapshot
	err = retryBrowserRead(ctx, func() error {
		var statusErr error
		st, statusErr = controller.Status(ctx)
		return statusErr
	})
	if err != nil {
		target.printFailure(cli.stderr, "status", err)
		return 1
	}
	if *jsonOut {
		return cli.renderJSON("web status", st)
	}
	if !*details {
		return cli.plainStatus(command, cli.writeLine(string(st.State)))
	}
	out := cli.checkedStdout()
	cli.stdout = out
	if *plain {
		cli.printWebStatusDetailsPlain(st)
	} else {
		cli.printWebStatusDetails(st)
	}
	return cli.plainStatus(command, out.err)
}

func (cli commandHost) runWebAction(ctx context.Context, controller *browsercontrol.Controller, action browsercontrol.Action, target browserTarget) int {
	res, err := controller.Do(ctx, action)
	if err != nil {
		target.printFailure(cli.stderr, string(action), err)
		return 1
	}
	label := res.Label
	if label == "" {
		label = "ok"
	}
	if err := cli.writeLine(label); err != nil {
		cli.errf("web %s: clicked the control, but writing the confirmation failed: %v. Check the Web Player before retrying.\n", action, err)
		return 1
	}
	return 0
}

func (cli invocation) runHAR(args []string) int {
	if len(args) == 0 || isHelpArg(args[0]) {
		cli.printHARHelp()
		return 0
	}

	switch args[0] {
	case "summarize":
		return cli.runHARSummarize(args[1:])
	case "graphql":
		return cli.runHARGraphQL(args[1:])
	case "redact":
		return cli.runHARRedact(args[1:])
	default:
		fmt.Fprintf(cli.stderr, "unknown har subcommand: %s\n", args[0])
		return 2
	}
}

func (cli invocation) runHARSummarize(args []string) int {
	fs := flag.NewFlagSet("har summarize", flag.ContinueOnError)
	fs.SetOutput(cli.stderr)
	host := fs.String("host", "api.pocketcasts.com", "filter requests by host (empty = no filter)")
	jsonOut := fs.Bool("json", false, "output JSON")
	if err := cli.parseCommandFlags(fs, args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		fmt.Fprintf(cli.stderr, "failed to parse flags: %v\n", err)
		return 2
	}
	if fs.NArg() != 1 {
		fmt.Fprintln(cli.stderr, "usage: pocketcastsctl har summarize [--host host] [--json] <file.har>")
		return 2
	}

	f := fs.Arg(0)
	sum, err := har.SummarizeFile(f, har.SummarizeOptions{Host: strings.TrimSpace(*host)})
	if err != nil {
		fmt.Fprintf(cli.stderr, "summarize failed: %v\n", err)
		return 1
	}

	if *jsonOut {
		return cli.renderJSON("har summarize", sum)
	}
	fmt.Fprint(cli.stdout, har.FormatSummaryText(sum))
	return 0
}

func (cli invocation) runHARRedact(args []string) int {
	fs := flag.NewFlagSet("har redact", flag.ContinueOnError)
	fs.SetOutput(cli.stderr)
	usage := "usage: " + usageText[fs.Name()]
	fs.Usage = func() { fmt.Fprintln(fs.Output(), usage) }
	if ok, code := cli.parseFlagsOrExit(fs, args); !ok {
		return code
	}
	if ok, code := cli.requireExactPositionalArgsOrExit(fs, 2, usage); !ok {
		return code
	}

	inPath, outPath := fs.Arg(0), fs.Arg(1)
	if err := har.RedactFile(inPath, outPath, har.DefaultRedactOptions()); err != nil {
		fmt.Fprintf(cli.stderr, "redact failed: %v\n", err)
		return 1
	}
	if err := cli.writeLine("wrote: " + outPath); err != nil {
		cli.errf("har redact: the file was written, but writing the confirmation failed: %v. Check the output file before retrying.\n", err)
		return 1
	}
	return 0
}

func (cli invocation) runHARGraphQL(args []string) int {
	fs := flag.NewFlagSet("har graphql", flag.ContinueOnError)
	fs.SetOutput(cli.stderr)
	host := fs.String("host", "api.pocketcasts.com", "filter requests by host (empty = no filter)")
	jsonOut := fs.Bool("json", false, "output JSON")
	if err := cli.parseCommandFlags(fs, args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		fmt.Fprintf(cli.stderr, "failed to parse flags: %v\n", err)
		return 2
	}
	if fs.NArg() != 1 {
		fmt.Fprintln(cli.stderr, "usage: pocketcastsctl har graphql [--host host] [--json] <file.har>")
		return 2
	}

	f := fs.Arg(0)
	sum, err := har.GraphQLOpsFile(f, har.GraphQLOpsOptions{Host: strings.TrimSpace(*host)})
	if err != nil {
		fmt.Fprintf(cli.stderr, "graphql failed: %v\n", err)
		return 1
	}
	if *jsonOut {
		return cli.renderJSON("har graphql", sum)
	}
	fmt.Fprint(cli.stdout, har.FormatGraphQLOpsText(sum))
	return 0
}
