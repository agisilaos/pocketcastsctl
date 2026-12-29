package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"flag"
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

func (cli invocation) playEpisodeInWebPlayer(ctx context.Context, web webControlFlags, webBase string, ep pocketcasts.UpNextEpisode) int {
	if code := cli.startWebEpisode(ctx, web, webBase, ep); code != 0 {
		return code
	}
	return cli.webPlaybackConfirmation("playback", cli.writeLine("playing: "+displayField(strings.TrimSpace(ep.Title))))
}

func (cli commandHost) webPlaybackConfirmation(command string, err error) int {
	if err != nil {
		cli.errf("%s: clicked Play, but writing the confirmation failed: %v. Check the Web Player before retrying.\n", command, err)
		return 1
	}
	return 0
}

func (cli invocation) startWebEpisode(ctx context.Context, web webControlFlags, webBase string, ep pocketcasts.UpNextEpisode) int {
	controller, target, code := cli.prepareWebController(web, "web player playback")
	if code != 0 {
		return code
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

type pickerFilters struct {
	search     string
	limit      int
	recent     bool
	unplayed   bool
	inProgress bool
}

func (f *pickerFilters) register(fs *flag.FlagSet) {
	fs.StringVar(&f.search, "search", "", "filter by substring in title before showing picker")
	fs.IntVar(&f.limit, "limit", 0, "limit results after filtering and sorting (0 = no limit)")
	fs.BoolVar(&f.recent, "recent", false, "newest first, keeping queue order for ties and putting undated episodes last")
	fs.BoolVar(&f.unplayed, "unplayed", false, "show episodes with no saved progress (conflicting positions are excluded)")
	fs.BoolVar(&f.inProgress, "in-progress", false, "show episodes with a saved position (conflicting positions are excluded)")
}

func (f pickerFilters) conflict() bool {
	return f.unplayed && f.inProgress
}

func (cli commandHost) pickQueueEpisode(snapshot pocketcasts.UpNextSnapshot, filters pickerFilters) (queueOccurrence, error) {
	eps := snapshot.Episodes
	if !filters.recent && !filters.unplayed && !filters.inProgress && strings.TrimSpace(filters.search) == "" {
		eps = eps[:limitedCount(len(eps), filters.limit)]
	}
	// The picker owns these rows and can compact them without changing the snapshot.
	rows := playbackOccurrences(eps)
	candidates := filterOccurrencesInto(rows[:0], rows, snapshot.Progress, filters)
	if len(candidates) == 0 {
		return queueOccurrence{}, errors.New("no episodes matched")
	}
	return cli.pickEpisodeInteractive(candidates)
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
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = cli.stderr
	if err := cmd.Start(); err != nil {
		return queueOccurrence{}, err
	}

	// os/exec drains stdout concurrently. Finish producing rows before
	// returning, even when fzf exits without reading the whole queue.
	rows := bufio.NewWriter(in)
	writePickerRows(rows, candidates, "  ")
	_ = rows.Flush()
	_ = in.Close()
	if err := cmd.Wait(); err != nil {
		if exitErr, ok := errors.AsType[*exec.ExitError](err); ok && exitErr.ExitCode() == 130 {
			return queueOccurrence{}, errPickerCanceled
		}
		return queueOccurrence{}, fmt.Errorf("fzf failed: %w", err)
	}
	for field := range bytes.FieldsSeq(out.Bytes()) {
		n, err := strconv.Atoi(string(field))
		if err != nil || n <= 0 || n > len(candidates) {
			return queueOccurrence{}, errors.New("could not parse fzf selection")
		}
		return candidates[n-1], nil
	}
	return queueOccurrence{}, errors.New("fzf returned an empty selection")
}

// fzf treats each line as a candidate. Keep embedded line breaks and control
// characters out of both menus so only the picker can supply a row number.
func writePickerRows(w io.Writer, candidates []queueOccurrence, separator string) {
	for i := range candidates {
		ep := &candidates[i].Episode
		title := queueText(ep.Title, "(untitled)")
		if _, err := fmt.Fprintf(w, "%2d%s%s  (%s)\n", i+1, separator, title, shortUUID(ep.UUID)); err != nil {
			return
		}
	}
}

func (cli commandHost) pickWithPrompt(candidates []queueOccurrence) (queueOccurrence, error) {
	out := cli.checkedStderr()
	writePickerRows(out, candidates, ". ")
	fmt.Fprint(out, "Pick number (or blank to cancel): ")
	if out.err != nil {
		return queueOccurrence{}, fmt.Errorf("write picker: %w", out.err)
	}
	line, err := bufio.NewReader(cli.stdin).ReadString('\n')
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
