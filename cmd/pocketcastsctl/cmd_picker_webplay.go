package main

import (
	"bufio"
	"bytes"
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

func (cli invocation) playEpisodeInWebPlayer(ctx context.Context, web webControlFlags, ep pocketcasts.UpNextEpisode) int {
	if code := cli.startWebEpisode(ctx, web, ep); code != 0 {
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

func (cli invocation) startWebEpisode(ctx context.Context, web webControlFlags, ep pocketcasts.UpNextEpisode) int {
	controller, target, code := cli.prepareWebController(web, "web player playback")
	if code != 0 {
		return code
	}

	destination, err := controller.NavigateForEpisode(ctx, ep, cli.shareTransport)
	if err != nil {
		target.printFailure(cli.stderr, "web player navigation", err)
		return 1
	}

	if err := startPlayback(ctx, destination); err != nil {
		if errors.Is(err, browsercontrol.ErrEpisodeUnconfirmed) || errors.Is(err, context.DeadlineExceeded) {
			cli.errf("Could not confirm playback of “%s”.\nCheck the Web Player before retrying.\n", displayField(safeEpisodeTitle(ep)))
		} else {
			target.printFailure(cli.stderr, "web player playback", err)
		}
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

type pickerMenu struct {
	local, fromStart, removal bool
	plans                     map[string]resumePlan
}

func (m pickerMenu) action() string {
	switch {
	case m.removal:
		return "Select for removal,"
	case m.local && m.fromStart:
		return "Play from start on this Mac,"
	case m.local:
		return "Play on this Mac,"
	default:
		return "Play in the Web Player,"
	}
}

func startDescription(offset int) string {
	if offset > 0 {
		return "Resume at " + formatHMS(int64(offset)) + " (requires mpv)"
	}
	return "From start"
}

func (cli commandHost) pickQueueEpisode(snapshot pocketcasts.UpNextSnapshot, search string, menu pickerMenu) (queueOccurrence, error) {
	candidates := pickerCandidates(snapshot, search)
	if len(candidates) == 0 {
		return queueOccurrence{}, errors.New("no episodes matched")
	}
	return cli.pickEpisodeInteractive(candidates, menu)
}

func (cli commandHost) pickEpisodeInteractive(candidates []queueOccurrence, menu pickerMenu) (queueOccurrence, error) {
	fzfPath, err := cli.lookPath("fzf")
	if err != nil {
		return cli.pickWithPrompt(candidates, menu)
	}

	occurrence, err := cli.pickWithFZF(fzfPath, candidates, menu)
	if errors.Is(err, errPickerCanceled) {
		return queueOccurrence{}, err
	}
	if err != nil {
		// If fzf fails (e.g. not running in a TTY), fall back to prompt mode.
		return cli.pickWithPrompt(candidates, menu)
	}
	return occurrence, nil
}

func (cli commandHost) pickWithFZF(fzfPath string, candidates []queueOccurrence, menu pickerMenu) (queueOccurrence, error) {
	prompt := "Play> "
	if menu.removal {
		prompt = "Select for removal> "
	}
	cmd := exec.Command(fzfPath, "--prompt="+prompt, "--no-multi", "--ansi")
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
	menu.writePickerRows(rows, candidates, "  ")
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
		chosen, ok := queuePosition(candidates, n)
		if err != nil || !ok {
			return queueOccurrence{}, errors.New("could not parse fzf selection")
		}
		return chosen, nil
	}
	return queueOccurrence{}, errors.New("fzf returned an empty selection")
}

// fzf treats each line as a candidate. Keep embedded line breaks and control
// characters out of both menus so only the picker can supply a row number.
func (m pickerMenu) writePickerRows(w io.Writer, candidates []queueOccurrence, separator string) {
	for i := range candidates {
		ep := &candidates[i].Episode
		title := queueText(ep.Title, "(untitled)")
		if m.local {
			plan := m.plans[ep.EpisodeKey()]
			if plan.blocked != "" {
				title += " · Progress unavailable"
			} else if plan.conflict() {
				title += " · " + plan.positions()
			} else {
				title += " · " + startDescription(plan.start)
			}
		}
		if _, err := fmt.Fprintf(w, "%2d%s%s  (%s)\n", candidates[i].queueNumber(), separator, title, shortUUID(ep.UUID)); err != nil {
			return
		}
	}
}

func (cli commandHost) pickWithPrompt(candidates []queueOccurrence, menu pickerMenu) (queueOccurrence, error) {
	out := cli.checkedStderr()
	menu.writePickerRows(out, candidates, ". ")
	reader := bufio.NewReader(cli.stdin)
	for {
		fmt.Fprint(out, menu.action(), " number (Enter to cancel): ")
		if out.err != nil {
			return queueOccurrence{}, fmt.Errorf("write picker: %w", out.err)
		}
		chosen, err := readQueuePosition(candidates, reader)
		if menu.removal || !errors.Is(err, errInvalidPosition) {
			return chosen, err
		}
		fmt.Fprintln(out, "Choose one of the displayed queue numbers.")
	}
}
