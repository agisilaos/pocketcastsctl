package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http/httptrace"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"pocketcastsctl/internal/app"
	"pocketcastsctl/internal/config"
	"pocketcastsctl/internal/retryafter"
	"pocketcastsctl/internal/upnextcache"
)

const nowSnapshotTimeout = 12 * time.Second

var errWatchConfig = errors.New("cannot reload watch configuration")

func (cli invocation) runNow(args []string, cfg config.Config, loadConfig configLoader) int {
	cli.warnLegacyCredential(cfg)
	fs := flag.NewFlagSet("now", flag.ContinueOnError)
	fs.SetOutput(cli.stderr)
	jsonOut := fs.Bool("json", false, "output JSON")
	plain := fs.Bool("plain", false, "plain tab-separated output")
	watch := fs.Bool("watch", false, "refresh continuously")
	interactive := fs.Bool("interactive", false, "prompt to run a suggested next action")
	interval := fs.Duration("interval", 5*time.Second, "refresh interval in watch mode")
	verifyAuth := fs.Bool("verify-auth", false, "verify auth with API (slower)")
	maxUpdates := fs.Int("max-updates", 0, "max snapshots in watch mode (0 = unlimited)")
	if err := cli.parseCommandFlags(fs, args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		fmt.Fprintf(cli.stderr, "failed to parse flags: %v\n", err)
		return 2
	}
	if *jsonOut && *plain {
		fmt.Fprintln(cli.stderr, "now: use only one of --json or --plain")
		return 2
	}
	if fs.NArg() != 0 {
		fmt.Fprintln(cli.stderr, "usage: pocketcastsctl now [--watch] [--interactive] [--interval 5s] [--max-updates N] [--verify-auth] [--json|--plain]")
		return 2
	}
	if *interval <= 0 {
		fmt.Fprintln(cli.stderr, "now: --interval must be > 0")
		return 2
	}
	if *maxUpdates < 0 {
		fmt.Fprintln(cli.stderr, "now: --max-updates must be >= 0")
		return 2
	}
	if *watch && (*jsonOut || *plain) {
		fmt.Fprintln(cli.stderr, "now: --watch supports human output only (omit --json/--plain)")
		return 2
	}
	if *interactive && (*jsonOut || *plain || *watch) {
		fmt.Fprintln(cli.stderr, "now: --interactive requires non-watch human output (omit --json/--plain/--watch)")
		return 2
	}

	renderHuman := func(s app.NowSnapshot) {
		cli.printNowHuman(s, cfg)
		printNowWarnings(cli.stderr, s.Warnings)
	}

	opts := app.NowOptions{VerifyAuth: *verifyAuth}
	if *watch {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()
		// Let a second interrupt terminate even if stdout is blocked.
		unregister := context.AfterFunc(ctx, stop)
		defer unregister()
		// Dispatch loaded the first snapshot's profile. Subsequent probes must
		// observe logout without changing the selected browser or API endpoint.
		first := true
		err := watchNow(ctx, *interval, *maxUpdates, func(ctx context.Context) (app.NowSnapshot, error) {
			if !first {
				current, err := loadConfig()
				if err != nil {
					return app.NowSnapshot{}, fmt.Errorf("%w: %w", errWatchConfig, err)
				}
				if config.NormalizeAPIBaseURL(current.APIBaseURL) != config.NormalizeAPIBaseURL(cfg.APIBaseURL) {
					return app.NowSnapshot{}, fmt.Errorf("%w: API base URL changed, restart watch", errWatchConfig)
				}
				cfg.Auth, cfg.APIHeaders = current.Auth, current.APIHeaders
			}
			first = false
			return cli.appRuntime().CollectLiveNowSnapshot(ctx, cfg, opts)
		}, func(s app.NowSnapshot) {
			if cli.stdoutIsTTY() {
				fmt.Fprint(cli.stdout, "\033[H\033[2J")
			}
			renderHuman(s)
		})
		if errors.Is(err, context.Canceled) {
			return 130
		}
		if err != nil {
			fmt.Fprintln(cli.stderr, "now:", err)
			return 1
		}
		return 0
	}

	ctx, cancel := context.WithTimeout(context.Background(), nowSnapshotTimeout)
	if !*interactive && !*verifyAuth {
		ctx = upnextcache.ReadOnly(ctx, cfg, upnextcache.Dashboard)
	}
	s := cli.appRuntime().CollectNowSnapshot(ctx, cfg, opts)
	cancel()
	if *jsonOut {
		return cli.renderJSON("now", s)
	}
	if *plain {
		out := cli.checkedStdout()
		cli.stdout = out
		cli.printNowPlain(s)
		printNowWarnings(cli.stderr, s.Warnings)
		return cli.plainStatus("now", out.err)
	}
	renderHuman(s)
	if *interactive {
		return cli.runNowInteractive(s.SuggestedCommands())
	}
	return 0
}

func watchNow(ctx context.Context, interval time.Duration, limit int, collect func(context.Context) (app.NowSnapshot, error), render func(app.NowSnapshot)) error {
	for updates := 1; ; updates++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		start := time.Now()
		probe, cancel := context.WithTimeout(ctx, nowSnapshotTimeout)
		// A late credential lookup, retry or authenticated replay can put
		// the last request just before the next scheduled refresh.
		var lastWrite atomic.Int64
		probe = httptrace.WithClientTrace(probe, &httptrace.ClientTrace{
			WroteHeaders: func() { lastWrite.Store(int64(time.Since(start))) },
		})
		s, apiErr := collect(probe)
		cancel()
		if err := ctx.Err(); err != nil {
			return err
		}
		if errors.Is(apiErr, errWatchConfig) {
			return apiErr
		}
		render(s)
		if err := ctx.Err(); err != nil {
			return err
		}
		if updates == limit {
			return nil
		}

		// Skip elapsed slots, including time spent rendering. Rebase on
		// each actual start so a late wakeup never causes a catch-up burst.
		elapsed := time.Since(start)
		wait := interval - elapsed%interval
		// Keep at least half the interval idle even on near misses. This
		// bounds the cadence increase over work + interval to 1.5x.
		if wait < interval/2 {
			wait = interval / 2
		}
		if remaining := interval - (elapsed - time.Duration(lastWrite.Load())); remaining > wait {
			wait = remaining
		}
		if apiErr != nil || !s.Queue.Status.Known() {
			// Failed probes retain the full post-render pause.
			delay, ok := retryafter.Delay(apiErr, 0, time.Time{})
			if !ok {
				return errors.New("stopping watch because Retry-After is invalid or exceeds the safe wait")
			}
			wait = interval
			if delay > wait {
				wait = delay
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
		}
	}
}

func (cli invocation) runNowInteractive(actions [][]string) int {
	if len(actions) == 0 {
		fmt.Fprintln(cli.stderr, "now: no suggested actions available")
		return 0
	}
	fmt.Fprint(cli.stderr, "Run suggested action number (or press Enter to skip): ")
	input := bufio.NewReader(cli.stdin)
	line, err := input.ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		fmt.Fprintf(cli.stderr, "now: read selection: %v\n", err)
		return 1
	}
	sel := strings.TrimSpace(line)
	if sel == "" {
		fmt.Fprintln(cli.stderr, "now: skipped")
		return 0
	}
	n, err := strconv.Atoi(sel)
	if err != nil || n <= 0 || n > len(actions) {
		fmt.Fprintln(cli.stderr, "now: invalid selection")
		return 2
	}
	actionArgs := actions[n-1]
	if len(actionArgs) == 0 {
		fmt.Fprintln(cli.stderr, "now: selected action is empty")
		return 2
	}
	fmt.Fprintf(cli.stderr, "now: running `%s`\n", strings.Join(actionArgs, " "))
	// A pipe can supply both answers in one read. Keep terminal files
	// intact so interactive commands can still check their descriptors.
	if !cli.stdinIsTTY() {
		cli.stdin = input
	}
	// A suggested listing must stay live, just like the interactive probe.
	cli.listing = upnextcache.LiveOnly
	return cli.run(actionArgs)
}

func (cli invocation) printNowHuman(s app.NowSnapshot, cfg config.Config) {
	fmt.Fprintln(cli.stdout, "POCKETCASTS NOW")
	fmt.Fprintln(cli.stdout, strings.Repeat("=", 72))
	fmt.Fprintf(cli.stdout, "Updated: %s\n", s.GeneratedAt.Local().Format("2006-01-02 15:04:05"))
	webError := strings.TrimSpace(s.Web.Error)
	webHint := ""
	if webError != "" {
		target := cli.newBrowserTarget(cfg.Browser, cfg.BrowserApp, cfg.URLContains)
		webError, webHint = target.failure(errors.New(webError))
	}
	fmt.Fprintf(cli.stdout, "Web    : %s%s\n", strings.ToUpper(string(s.Web.State)), formatInlineErr(webError))
	if webHint != "" {
		fmt.Fprintln(cli.stdout, "         next:", webHint)
	}
	cli.printPlaybackDetailsHuman(s.Web.PlaybackDetails)
	local := strings.ToUpper(string(s.Local.Status))
	if strings.TrimSpace(s.Local.Title) != "" {
		local += " - " + strings.TrimSpace(s.Local.Title)
	}
	fmt.Fprintf(cli.stdout, "Local  : %s%s\n", local, formatInlineErr(s.Local.Error))
	queue := strings.ToUpper(string(s.Queue.Status))
	if s.Queue.Status.Known() {
		queue += fmt.Sprintf(" (%d items", s.Queue.Total)
		if s.Queue.InProgressCount > 0 {
			queue += fmt.Sprintf(", %d in progress", s.Queue.InProgressCount)
		}
		queue += ")"
		if strings.TrimSpace(s.Queue.NextTitle) != "" {
			queue += " | next: " + strings.TrimSpace(s.Queue.NextTitle)
		}
	}
	fmt.Fprintf(cli.stdout, "Queue  : %s%s\n", queue, formatInlineErr(s.Queue.Error))
	authLine := fmt.Sprintf("%s", strings.ToUpper(string(s.Auth.Status)))
	if s.Auth.Source != "" {
		authLine += " | source " + string(s.Auth.Source)
	}
	if s.Auth.TokenExpiryKnown {
		authLine += fmt.Sprintf(" | expiry %s", formatRelativeExpiry(s.Auth.TokenExpiryUnix))
	}
	fmt.Fprintf(cli.stdout, "Auth   : %s%s\n", authLine, formatInlineErr(s.Auth.Error))
	fmt.Fprintln(cli.stdout, strings.Repeat("-", 72))
	fmt.Fprintln(cli.stdout, "Recommended next actions:")
	for i, args := range s.SuggestedCommands() {
		fmt.Fprintf(cli.stdout, "  %d. %s\n", i+1, cli.cliCommand(strings.Join(args, " ")))
		if i >= 4 {
			break
		}
	}
}

func (cli commandHost) printNowPlain(s app.NowSnapshot) {
	fmt.Fprintf(cli.stdout, "generated_at\t%s\n", s.GeneratedAt.Format(time.RFC3339))
	fmt.Fprintf(cli.stdout, "web_status\t%s\n", s.Web.State)
	if strings.TrimSpace(s.Web.Error) != "" {
		fmt.Fprintf(cli.stdout, "web_error\t%s\n", plainQueueField(s.Web.Error))
	}
	cli.printPlaybackDetailsPlain("web_", s.Web.PlaybackDetails)
	fmt.Fprintf(cli.stdout, "local_status\t%s\n", s.Local.Status)
	if strings.TrimSpace(s.Local.Title) != "" {
		fmt.Fprintf(cli.stdout, "local_title\t%s\n", plainQueueField(s.Local.Title))
	}
	fmt.Fprintf(cli.stdout, "queue_status\t%s\n", s.Queue.Status)
	fmt.Fprintf(cli.stdout, "queue_total\t%d\n", s.Queue.Total)
	fmt.Fprintf(cli.stdout, "queue_in_progress\t%d\n", s.Queue.InProgressCount)
	if strings.TrimSpace(s.Queue.NextTitle) != "" {
		fmt.Fprintf(cli.stdout, "queue_next_title\t%s\n", plainQueueField(s.Queue.NextTitle))
	}
	fmt.Fprintf(cli.stdout, "auth_status\t%s\n", s.Auth.Status)
	fmt.Fprintf(cli.stdout, "auth_present\t%v\n", s.Auth.AuthorizationExists)
	if s.Auth.Source != "" {
		fmt.Fprintf(cli.stdout, "auth_source\t%s\n", s.Auth.Source)
	}
	for i, a := range s.Actions {
		fmt.Fprintf(cli.stdout, "action_%d\t%s\n", i+1, a)
	}
}

func printNowWarnings(writer io.Writer, warnings []string) {
	for _, warning := range warnings {
		fmt.Fprintf(writer, "now: warning: %s\n", warning)
	}
}

func formatInlineErr(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	return " (" + s + ")"
}
