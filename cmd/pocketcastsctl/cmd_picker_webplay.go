package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"pocketcastsctl/internal/browsercontrol"
	"pocketcastsctl/internal/pocketcasts"
)

var errPickerCanceled = errors.New("canceled")

func (cli invocation) playEpisodeInWebPlayer(ctx context.Context, browser, browserApp, urlContains, webBase string, ep pocketcasts.UpNextEpisode) int {
	code := cli.startWebEpisode(ctx, browser, browserApp, urlContains, webBase, ep)
	if code == 0 {
		fmt.Fprintf(cli.stdout, "playing: %s\n", strings.TrimSpace(ep.Title))
	}
	return code
}

func (cli invocation) startWebEpisode(ctx context.Context, browser, browserApp, urlContains, webBase string, ep pocketcasts.UpNextEpisode) int {
	target := cli.newBrowserTarget(browser, browserApp, urlContains)
	controller, err := cli.webControllerFactory(browsercontrol.Options{
		Browser:     browser,
		BrowserApp:  browserApp,
		URLContains: urlContains,
	})
	if err != nil {
		fmt.Fprintf(cli.stderr, "invalid browser options: %v\n", err)
		return 2
	}
	if err := target.applicationError(); err != nil {
		target.printFailure(cli.stderr, "web player playback", err)
		return 1
	}

	episodeURL := strings.TrimRight(strings.TrimSpace(webBase), "/") + "/episode/" + ep.UUID
	destination, err := controller.NavigateForPlayback(ctx, episodeURL)
	if err != nil {
		target.printFailure(cli.stderr, "web player navigation", err)
		return 1
	}

	if err := startPlayback(ctx, destination); err != nil {
		target.printFailure(cli.stderr, "web player playback", err)
		return 1
	}
	return 0
}

func startPlayback(ctx context.Context, destination browsercontrol.PlayTarget) error {
	return retryPlaybackStart(ctx, func(ctx context.Context) error {
		_, err := destination.Play(ctx)
		return err
	})
}

// Retry only when the page confirms it did not click anything. A timeout,
// malformed reply or failed state verification can follow a successful click.
func retryPlaybackStart(ctx context.Context, play func(context.Context) error) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	// Check frequently during initial rendering, then back off for slow pages.
	start := time.Now()
	var delay time.Duration
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		err := play(ctx)
		var pending interface{ ControlMissing() bool }
		if !errors.As(err, &pending) || !pending.ControlMissing() {
			return err
		}
		// The first round trip itself gives a new document time to render.
		if delay == 0 {
			delay = 10 * time.Millisecond
			continue
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(delay):
			if time.Since(start) >= 300*time.Millisecond {
				delay = min(2*delay, 300*time.Millisecond)
			}
		}
	}
}

func (cli commandHost) pickEpisodeInteractive(candidates []queueOccurrence) (queueOccurrence, error) {
	fzfPath, err := cli.lookPath("fzf")
	if err != nil {
		return cli.pickWithPrompt(candidates)
	}

	occurrence, err := cli.pickWithFZF(fzfPath, candidates)
	if errors.Is(err, errPickerCanceled) {
		return queueOccurrence{}, err
	}
	if err != nil {
		// If fzf fails (e.g. not running in a TTY), fall back to prompt mode.
		return cli.pickWithPrompt(candidates)
	}
	return occurrence, nil
}

func (cli commandHost) pickWithFZF(fzfPath string, candidates []queueOccurrence) (queueOccurrence, error) {
	cmd := exec.Command(fzfPath, "--prompt=Play> ", "--no-multi", "--ansi")
	in, err := cmd.StdinPipe()
	if err != nil {
		return queueOccurrence{}, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return queueOccurrence{}, err
	}
	cmd.Stderr = cli.stderr

	if err := cmd.Start(); err != nil {
		return queueOccurrence{}, err
	}

	go func() {
		defer in.Close()
		for i, occurrence := range candidates {
			ep := occurrence.Episode
			title := strings.TrimSpace(ep.Title)
			if title == "" {
				title = "(untitled)"
			}
			short := ep.UUID
			if len(short) > 8 {
				short = short[:8]
			}
			fmt.Fprintf(in, "%2d  %s  (%s)\n", i+1, title, short)
		}
	}()
	b, readErr := io.ReadAll(out)
	if err := cmd.Wait(); err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && exitErr.ExitCode() == 130 {
			return queueOccurrence{}, errPickerCanceled
		}
		return queueOccurrence{}, fmt.Errorf("fzf failed: %w", err)
	}
	if readErr != nil {
		return queueOccurrence{}, fmt.Errorf("read fzf selection: %w", readErr)
	}
	sel := strings.TrimSpace(string(b))
	if sel == "" {
		return queueOccurrence{}, errors.New("fzf returned an empty selection")
	}

	// Parse leading index.
	fields := strings.Fields(sel)
	n, err := strconv.Atoi(fields[0])
	if err != nil || n <= 0 || n > len(candidates) {
		return queueOccurrence{}, fmt.Errorf("could not parse selection: %q", sel)
	}
	return candidates[n-1], nil
}

func (cli commandHost) pickWithPrompt(candidates []queueOccurrence) (queueOccurrence, error) {
	return pickWithPromptIO(candidates, cli.stdin, cli.stderr, cli.stderr)
}

func pickWithPromptIO(candidates []queueOccurrence, input io.Reader, output, prompt io.Writer) (queueOccurrence, error) {
	for i, occurrence := range candidates {
		ep := occurrence.Episode
		title := strings.TrimSpace(ep.Title)
		if title == "" {
			title = "(untitled)"
		}
		short := ep.UUID
		if len(short) > 8 {
			short = short[:8]
		}
		fmt.Fprintf(output, "%2d. %s  (%s)\n", i+1, title, short)
	}
	fmt.Fprint(prompt, "Pick number (or blank to cancel): ")
	line, err := bufio.NewReader(input).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return queueOccurrence{}, fmt.Errorf("read selection: %w", err)
	}
	line = strings.TrimSpace(line)
	if line == "" {
		return queueOccurrence{}, errPickerCanceled
	}
	n, err := strconv.Atoi(line)
	if err != nil || n <= 0 || n > len(candidates) {
		return queueOccurrence{}, fmt.Errorf("invalid selection: %q", line)
	}
	return candidates[n-1], nil
}
