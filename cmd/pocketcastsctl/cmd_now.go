package main

import (
	"context"
	"errors"
	"fmt"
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

func (cli invocation) runNow(args []string, loadConfig configLoader) int {
	return cli.nowWithSchedule(args, loadConfig, 5*time.Second, 0)
}
func (cli invocation) nowWithSchedule(args []string, loadConfig configLoader, interval time.Duration, limit int) int {
	fs := cli.commandFlags("now")
	jsonOut := fs.Bool("json", false, "output JSON")
	plain := fs.Bool("plain", false, "plain tab-separated output")
	offline := fs.Bool("offline", false, "show only local playback without accessing credentials or Up Next")
	watch := fs.Bool("watch", false, "refresh continuously")
	if ok, code := cli.parseFlagsOrExit(fs, args); !ok {
		return code
	}
	if *jsonOut && *plain {
		fmt.Fprintln(cli.stderr, "now: use only one of --json or --plain")
		return 2
	}
	if ok, code := cli.requireExactPositionalArgsOrExit(fs, 0); !ok {
		return code
	}
	if *watch && (*jsonOut || *plain) {
		fmt.Fprintln(cli.stderr, "now: --watch supports human output only (omit --json/--plain)")
		return 2
	}
	if *offline {
		if *watch {
			cli.errln("now: --offline cannot be combined with --watch")
			return 2
		}
		return cli.runLocalStatus(*jsonOut, *plain)
	}
	cfg, err := loadConfig()
	if err != nil {
		return cli.configLoadFailure(err)
	}
	cli.warnLegacyCredential(cfg)
	clearScreen := *watch && cli.stdoutIsTTY()
	renderHuman := func(s app.NowSnapshot) error {
		out := cli.checkedStdout()
		if clearScreen {
			fmt.Fprint(out, "\033[H\033[2J")
		}
		view := cli
		view.stdout = out
		view.printNowHuman(s, cfg)
		cli.printWarnings("now", s.Warnings)
		if out.err != nil {
			return fmt.Errorf("failed to write dashboard: %w", out.err)
		}
		return nil
	}

	opts := app.NowOptions{}
	if *watch {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()
		// Let a second interrupt terminate even if stdout is blocked.
		unregister := context.AfterFunc(ctx, stop)
		defer unregister()
		// Dispatch loaded the first snapshot's profile. Subsequent probes must
		// observe logout without changing the API endpoint.
		baseURL := config.NormalizeAPIBaseURL(cfg.APIBaseURL)
		first := true
		err := watchNow(ctx, interval, limit, func(ctx context.Context) (app.NowSnapshot, error) {
			if !first {
				current, err := loadConfig()
				if err != nil {
					return app.NowSnapshot{}, fmt.Errorf("%w: %w", errWatchConfig, err)
				}
				if config.NormalizeAPIBaseURL(current.APIBaseURL) != baseURL {
					return app.NowSnapshot{}, fmt.Errorf("%w: API base URL changed, restart watch", errWatchConfig)
				}
				cfg.Auth, cfg.APIHeaders = current.Auth, current.APIHeaders
			}
			first = false
			return cli.appRuntime().CollectLiveNowSnapshot(ctx, cfg, opts)
		}, renderHuman)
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
	ctx = upnextcache.ReadOnly(ctx, cfg, upnextcache.Dashboard)
	s := cli.appRuntime().CollectNowSnapshot(ctx, cfg, opts)
	cancel()
	if *jsonOut {
		return cli.renderJSON("now", s)
	}
	if *plain {
		out := cli.checkedStdout()
		cli.stdout = out
		cli.printNowPlain(s)
		cli.printWarnings("now", s.Warnings)
		return cli.plainStatus("now", out.err)
	}
	if err := renderHuman(s); err != nil {
		fmt.Fprintln(cli.stderr, "now:", err)
		return 1
	}
	return 0
}

func watchNow(ctx context.Context, interval time.Duration, limit int, collect func(context.Context) (app.NowSnapshot, error), render func(app.NowSnapshot) error) error {
	var timer *time.Timer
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
		renderErr := render(s)
		if err := ctx.Err(); err != nil {
			return err
		}
		if renderErr != nil || updates == limit {
			return renderErr
		}

		// Skip elapsed slots, including time spent rendering. Rebase on
		// each actual start so a late wakeup never causes a catch-up burst.
		elapsed := time.Since(start)
		wait := interval - elapsed%interval
		// Keep at least half the interval idle even on near misses. This
		// bounds the cadence increase over work + interval to 1.5x.
		remaining := interval - (elapsed - time.Duration(lastWrite.Load()))
		wait = max(wait, interval/2, remaining)
		if apiErr != nil || !s.Queue.Status.Known() {
			// Failed probes retain the full post-render pause.
			delay, ok := retryafter.Delay(apiErr, 0, time.Time{})
			if !ok {
				return errors.New("stopping watch because Retry-After is invalid or exceeds the safe wait")
			}
			wait = max(interval, delay)
		}
		if timer == nil {
			timer = time.NewTimer(wait)
			defer timer.Stop()
		} else {
			// The preceding select drained the timer before this iteration.
			timer.Reset(wait)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
		}
	}
}

func (cli invocation) printNowHuman(s app.NowSnapshot, cfg config.Config) {
	fmt.Fprintf(cli.stdout, "Now playing · Updated %s\n", s.GeneratedAt.Local().Format("15:04:05"))
	local := string(s.Local.Status)
	if title := strings.TrimSpace(s.Local.Title); title != "" {
		local += " - " + displayField(title)
	}
	fmt.Fprintf(cli.stdout, "\nThis Mac: %s%s\n", local, formatInlineErr(s.Local.Error))
	queue := string(s.Queue.Status)
	if s.Queue.Status.Known() {
		queue = strconv.Itoa(s.Queue.Total) + " item"
		if s.Queue.Total != 1 {
			queue += "s"
		}
		if s.Queue.InProgressCount > 0 {
			queue += ", " + strconv.Itoa(s.Queue.InProgressCount) + " in progress"
		}

		if title := strings.TrimSpace(s.Queue.NextTitle); title != "" {
			queue += " | next: " + displayField(title)
		}
	}
	if s.Auth.Status == app.AuthMissing && !s.Queue.Status.Known() {
		fmt.Fprintln(cli.stdout, "Up Next: sign in to the CLI with pocketcastsctl setup")
	} else {
		fmt.Fprintf(cli.stdout, "Up Next: %s%s\n", queue, formatInlineErr(s.Queue.Error))
		authLine := strings.ToUpper(string(s.Auth.Status))
		if s.Auth.Source != "" {
			authLine += " | source " + string(s.Auth.Source)
		}
		if s.Auth.TokenExpiryKnown {
			authLine += " | expiry " + formatRelativeExpiry(s.Auth.TokenExpiryUnix)
		}
		fmt.Fprintf(cli.stdout, "CLI: %s%s\n", authLine, formatInlineErr(s.Auth.Error))
	}

}

func (cli commandHost) printNowPlain(s app.NowSnapshot) {
	fmt.Fprintf(cli.stdout, "generated_at\t%s\n", s.GeneratedAt.Format(time.RFC3339))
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

func formatInlineErr(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	return " (" + displayField(s) + ")"
}
