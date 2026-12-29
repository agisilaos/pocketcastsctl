package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"pocketcastsctl/internal/browsercontrol"
	"pocketcastsctl/internal/config"
	"pocketcastsctl/internal/har"
)

func (cli invocation) runWeb(args []string, cfg config.Config) int {
	if len(args) == 0 || isHelpArg(args[0]) {
		return cli.runHelp([]string{"web"})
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

func (f *webControlFlags) registerBrowser(fs *flag.FlagSet) {
	fs.StringVar(&f.browser, "browser", f.browser, `browser name (overrides the configured application unless --browser-app is set)`)
	fs.StringVar(&f.browserApp, "browser-app", f.browserApp, `macOS application name (optional)`)
}

func (f *webControlFlags) register(fs *flag.FlagSet) {
	f.registerBrowser(fs)
	fs.StringVar(&f.urlContains, "url-contains", f.urlContains, `substring to match the Pocket Casts tab URL`)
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

func (cli invocation) runWebPlaybackAction(action browsercontrol.Action, args []string, cfg config.Config) int {
	command := "web " + string(action)
	fs := cli.commandFlags(command)
	controlFlags := newWebControlFlags(cfg)
	controlFlags.register(fs)
	if ok, code := cli.parseWebFlagsOrExit(fs, args, &controlFlags.browserApp); !ok {
		return code
	}
	if ok, code := cli.requireExactPositionalArgsOrExit(fs, 0); !ok {
		return code
	}

	controller, target, code := cli.prepareWebController(controlFlags, string(action))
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
	details := fs.Bool("details", false, "show rich playback details")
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
	if err := cli.writeLine(res.Label); err != nil {
		cli.errf("web %s: clicked the control, but writing the confirmation failed: %v. Check the Web Player before retrying.\n", action, err)
		return 1
	}
	return 0
}

func (cli invocation) runHAR(args []string) int {
	if len(args) == 0 || isHelpArg(args[0]) {
		return cli.runHelp([]string{"har"})
	}

	switch args[0] {
	case "summarize", "graphql", "hosts", "statuses", "stats", "compare", "measures", "timeline":
		return cli.runHARReport(args[0], args[1:])
	case "redact":
		return cli.runHARRedact(args[1:])
	default:
		return cli.unknownSubcommand("har", args[0])
	}
}

func registerTimelineFlags(fs *flag.FlagSet, timeline *har.TimelineOptions) {
	timeline.Measure, timeline.Window = "time", "1m"
	registerChoice(fs, "measure", &timeline.Measure, har.MeasureNames(), "select timing or byte measurement")
	registerChoice(fs, "rank", &timeline.Rank, har.MeasureRanks(), "rank windows by statistic instead of start time")
	registerChoice(fs, "window", &timeline.Window, har.TimelineWindows(), "UTC window width")
	registerTime := func(name, usage string, dst **time.Time) {
		fs.Func(name, usage, func(raw string) error {
			value, err := har.ParseTimelineTime(raw)
			if err == nil {
				*dst = &value
			}
			return err
		})
	}
	registerTime("from", "inclusive RFC3339 start", &timeline.From)
	registerTime("until", "exclusive RFC3339 end", &timeline.Until)
}

func (cli invocation) runHARReport(report string, args []string) int {
	fs := cli.commandFlags("har " + report)
	var opts har.ReportOptions
	defaultHost := ""
	var group har.StatusGrouping
	var section, baseline string
	var comparison har.CompareOptions
	var selection har.MeasureOptions
	var timeline har.TimelineOptions
	minHelp, topHelp := "show counted groups with at least this many requests", "show the N most frequent counted groups"
	switch report {
	case "timeline":
		registerTimelineFlags(fs, &timeline)
	case "measures":
		selection = har.MeasureOptions{Measure: "time", Group: "all", Rank: "count"}
		registerChoice(fs, "measure", &selection.Measure, har.MeasureNames(), "select timing or byte measurement")
		registerChoice(fs, "group", &selection.Group, har.MeasureGroups(), "group samples and print group keys")
		registerChoice(fs, "rank", &selection.Rank, har.MeasureRanks(), "sort descending by statistic")
	case "compare":
		fs.StringVar(&baseline, "baseline", "", "read the earlier capture from this file")
		comparison.Change, comparison.Order = "all", "magnitude"
		registerChoice(fs, "change", &comparison.Change, har.ChangeNames(), "select metrics by count change")
		registerChoice(fs, "order", &comparison.Order, har.OrderNames(), "choose ranking before applying --top")
		fs.IntVar(&comparison.MinDelta, "min-delta", 0, "minimum absolute count change")
		fallthrough
	case "stats":
		registerChoice(fs, "section", &section, har.StatsSections(), "limit metrics to one section")
	}
	if report == "compare" || report == "measures" || report == "timeline" {
		minHelp, topHelp = flagNote(fs.Name(), "--min-count"), flagNote(fs.Name(), "--top")
	}
	if report == "statuses" {
		fs.BoolVar(&group.ByHost, "by-host", false, "split each status by hostname and print the hostname")
		fs.BoolVar(&group.ByMethod, "by-method", false, "split each status by HTTP method and print the method")
	}
	if report == "summarize" || report == "graphql" {
		defaultHost = "api.pocketcasts.com"
	}
	fs.Func("status", "match an HTTP response code, class (4xx) or unknown", func(s string) error {
		status, err := har.ParseStatus(s)
		opts.Status = status
		return err
	})
	fs.StringVar(&opts.Host, "host", defaultHost, "match this hostname and its subdomains (use --host= for all hosts)")
	fs.StringVar(&opts.Method, "method", "", "match an HTTP method, ignoring case")
	fs.StringVar(&opts.PathPrefix, "path-prefix", "", "match the start of the escaped URL path, including the leading slash")
	fs.IntVar(&opts.MinCount, "min-count", 0, minHelp)
	fs.IntVar(&opts.Top, "top", 0, topHelp)
	stdin := fs.Bool("stdin", false, "read a HAR capture from standard input instead of a file")
	jsonOut := fs.Bool("json", false, "include total and matched request counts in a JSON report")
	table := registerTable(fs)
	plain := fs.Bool("plain", false, "write tab-separated rows without headings or totals")
	if ok, code := cli.parseFlagsOrExit(fs, args); !ok {
		return code
	}
	if *stdin && fs.NArg() != 0 {
		cli.errf("%s: use either --stdin or a file path\n", fs.Name())
		return 2
	}
	if !*stdin {
		if ok, code := cli.requireExactPositionalArgsOrExit(fs, 1); !ok {
			return code
		}
	}
	if opts.Top < 0 || opts.MinCount < 0 {
		cli.errf("%s: --top and --min-count must be nonnegative\n", fs.Name())
		return 2
	}
	if opts.PathPrefix != "" && !strings.HasPrefix(opts.PathPrefix, "/") {
		cli.errf("%s: start --path-prefix with /, for example /api\n", fs.Name())
		return 2
	}
	if err := table.selectRows(plain, *jsonOut); err != nil {
		cli.errf("%s: %v\n", fs.Name(), err)
		return 2
	}
	if *jsonOut && *plain {
		cli.errf("%s: use only one of --json or --plain\n", fs.Name())
		return 2
	}
	var f har.File
	var changes har.Comparison
	var measurements har.MeasureReport
	var windows har.TimelineReport
	var err error
	if report == "compare" {
		if baseline == "" {
			cli.errf("%s: supply --baseline before.har\n", fs.Name())
			return 2
		}
		if comparison.MinDelta < 0 {
			cli.errf("%s: --min-delta must be nonnegative\n", fs.Name())
			return 2
		}
		comparison.Section = section
		var input io.Reader
		if *stdin {
			input = cli.stdin
		}
		changes, err = har.Compare(baseline, fs.Arg(0), input, opts, comparison)
	} else if report == "measures" || report == "timeline" {
		if report == "timeline" {
			if err := timeline.Validate(); err != nil {
				cli.errf("%s: %v\n", fs.Name(), err)
				return 2
			}
		}
		input := cli.stdin
		if !*stdin {
			file, openErr := os.Open(fs.Arg(0))
			if openErr != nil {
				cli.errf("%s failed: %v\n", report, openErr)
				return 1
			}
			defer file.Close()
			input = file
		}
		if report == "timeline" {
			windows, err = har.ReadTimeline(input, opts, timeline)
		} else {
			measurements, err = har.ReadMeasures(input, opts, selection)
		}
	} else if *stdin {
		f, err = har.Read(cli.stdin)
	} else {
		f, err = har.ReadFile(fs.Arg(0))
	}
	if err != nil {
		cli.errf("%s failed: %v\n", report, err)
		return 1
	}
	out := cli.checkedStdout()
	if err := table.writeHeader(out); err != nil {
		return cli.plainStatus(fs.Name(), err)
	}
	dest := harOutput{cli: cli.commandHost, table: table, out: out, json: *jsonOut, plain: *plain}
	switch report {
	case "compare":
		return renderHAR(dest, changes, table.writeComparisonRows, har.FormatComparisonText)
	case "timeline":
		return renderHAR(dest, windows, table.writeTimelineRows, har.FormatTimelineText)
	case "measures":
		return renderHAR(dest, measurements, table.writeMeasureRows, har.FormatMeasuresText)
	case "stats":
		return renderHAR(dest, har.Stats(f, opts, section), table.writeMetricRows, har.FormatStatsText)
	case "statuses":
		return renderHAR(dest, har.Statuses(f, opts, group), table.writeStatusRows, har.FormatStatusesText)
	case "hosts":
		return renderHAR(dest, har.Hosts(f, opts), table.writeHostRows, har.FormatHostsText)
	case "graphql":
		return renderHAR(dest, har.GraphQLOps(f, opts), table.writeGraphQLRows, har.FormatGraphQLOpsText)
	default:
		return renderHAR(dest, har.Summarize(f, opts), table.writeEndpointRows, har.FormatSummaryText)
	}
}

func (cli invocation) runHARRedact(args []string) int {
	fs := cli.commandFlags("har redact")
	usage := "usage: " + usageText[fs.Name()]
	fs.Usage = func() { fmt.Fprintln(fs.Output(), usage) }
	if ok, code := cli.parseFlagsOrExit(fs, args); !ok {
		return code
	}
	if ok, code := cli.requireExactPositionalArgsOrExit(fs, 2); !ok {
		return code
	}

	inPath, outPath := fs.Arg(0), fs.Arg(1)
	if err := har.RedactFile(inPath, outPath); err != nil {
		fmt.Fprintf(cli.stderr, "redact failed: %v\n", err)
		return 1
	}
	if err := cli.writeLine("wrote: " + outPath); err != nil {
		cli.errf("har redact: the file was written, but writing the confirmation failed: %v. Check the output file before retrying.\n", err)
		return 1
	}
	return 0
}
