//go:build darwin || linux

package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/creack/pty"

	"pocketcastsctl/internal/config"
)

const previewOne = `{"episodes":[` + legoRow + `],"episodeSync":[{"uuid":"` + firstID + `","playedUpTo":4545,"duration":5565}]}`

func TestContinueTerminalPreview(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	// An inherited API override must never redirect fixture traffic.
	t.Setenv(config.EnvAPIBaseURL, "http://127.0.0.1:1")
	t.Setenv("NO_COLOR", "1")
	queueFixture(t, previewOne, func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, acquired) })
	code, out := cli.terminalCommand(t, 80, "", "web", "continue", "--dry-run")
	if code != 0 || out != "Continue listening · Web Player (dry run)\n\n 1. LEGO\n    Acquired · 82% played · 17m left\n    Saved at 1:15:45\n" {
		t.Fatalf("%d %q", code, out)
	}
}

func TestContinueTerminalPreviewOutputFailure(t *testing.T) {
	cli := newInvocation("pc")
	calls := cli.continueFixture(t, continueOne)
	master, slave, err := pty.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer master.Close()
	defer slave.Close()
	// Keep all three streams on a terminal while making only stdout unwritable.
	out, err := os.Open(slave.Name())
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	cli.stdin, cli.stdout, cli.stderr = slave, out, slave
	if !cli.playbackTerminal() {
		t.Fatal("expected a terminal preview")
	}
	if code := cli.run([]string{"web", "continue", "--dry-run"}); code != 1 || calls.Load() != 1 {
		t.Errorf("exit %d, list requests %d, want 1 each", code, calls.Load())
	}
}

func TestPlaybackSelectionRequiresWritableTerminal(t *testing.T) {
	const queue = `{"episodes":[
		{"uuid":"` + continueA + `","title":"Pilot","playedUpTo":31,"url":"https://example.invalid/a"},
		{"uuid":"` + continueB + `","title":"Pilot","playedUpTo":11}]}`
	for _, command := range []string{"web continue", "continue", "web play Pilot", "play Pilot"} {
		t.Run(command, func(t *testing.T) {
			cli := newInvocation("pc")
			calls := cli.continueFixture(t, queue)
			web := cli.installWebRuntimeProbe(t)
			cli.lookPath = func(name string) (string, error) {
				t.Errorf("unexpected player lookup: %s", name)
				return "", os.ErrNotExist
			}
			master, slave, err := pty.Open()
			if err != nil {
				t.Fatal(err)
			}
			defer slave.Close()
			defer master.Close()
			readOnly, err := os.Open(slave.Name())
			if err != nil {
				t.Fatal(err)
			}
			defer readOnly.Close()
			cli.stdin, cli.stdout, cli.stderr = slave, slave, readOnly
			if _, err := master.WriteString("1\n"); err != nil {
				t.Fatal(err)
			}
			code := cli.run(strings.Fields(command))
			// A second line keeps this read from blocking if the command took the first.
			if _, err := master.WriteString("2\n"); err != nil {
				t.Fatal(err)
			}
			line, err := bufio.NewReader(slave).ReadString('\n')
			if err != nil || line != "1\n" || code == 0 || calls.Load() != 1 ||
				len(web.controllerOptions) != 0 || len(web.applicationNames) != 0 {
				t.Fatalf("exit %d, next line %q (%v), requests %d, browser %+v", code, line, err, calls.Load(), web)
			}
		})
	}
}

func TestContinueSelectionRequiresCompleteOutput(t *testing.T) {
	for _, tc := range []struct {
		name, firstInput, at string
		err, want            error
		calls                int32
	}{
		{"row", "", "First", nil, io.ErrShortWrite, 1},
		{"prompt", "", "Enter queue", io.ErrClosedPipe, io.ErrClosedPipe, 1},
		{"short prompt", "", "Enter queue", nil, io.ErrShortWrite, 1},
		{"retry", "3\n", "Choose one of", nil, io.ErrShortWrite, 1},
		{"refresh", "4\n", "Refreshing", io.ErrClosedPipe, io.ErrClosedPipe, 2},
		{"redraw", "4\n", "1. One", nil, io.ErrShortWrite, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cli := newInvocation("pc")
			calls := cli.continueFixture(t, continueMany, continueOne)
			cfg, err := config.Load()
			if err != nil {
				t.Fatal(err)
			}
			client := cli.newAuthenticatedClient(cfg)
			rows, err := loadContinueCandidates(playbackReader{client: client})
			if err != nil {
				t.Fatal(err)
			}
			// Deliver each line separately to avoid buffered read-ahead.
			next := strings.NewReader("2\n")
			cli.stdin = io.MultiReader(strings.NewReader(tc.firstInput), next)
			cli.stderr = selectionWriteFailure{tc.at, tc.err}
			view := continueView{commandHost: cli.commandHost, width: 80, route: "Web Player"}
			_, err = view.pick(playbackReader{client: client}, rows)
			if !errors.Is(err, tc.want) || next.Len() != 2 || calls.Load() != tc.calls {
				t.Errorf("error %v, unread %d, requests %d", err, next.Len(), calls.Load())
			}
		})
	}
}

func TestContinueTerminalProgress(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	t.Setenv("NO_COLOR", "1")
	for _, tc := range []struct {
		offset, duration int
		want             string
	}{
		{28, 4353, "Just started · 1h 12m left"},
		{59, 0, "Just started"},
		{60, 10000, "<1% played · 2h 46m left"},
		{2717, 7101, "38% played · 1h 13m left"},
		{536, 19317, "3% played · 5h 13m left"},
		{9999, 10000, "99% played · <1m left"},
		{60, 7260, "<1% played · 2h left"},
		{2700, 0, "45m played"},
		{60, 1112, "5% played · 18m left"},
		{60, 120, "50% played · 1m left"},
	} {
		t.Run(tc.want, func(t *testing.T) {
			body := fmt.Sprintf(`{"episodes":[{"uuid":"%s","title":"One","playedUpTo":%d,"duration":%d}]}`, continueA, tc.offset, tc.duration)
			cli.continueFixture(t, body)
			code, out := cli.terminalCommand(t, 80, "", "continue", "--dry-run")
			if code != 0 || !strings.Contains(out, "Continue listening · Local (dry run)\n\n 1. One\n    "+tc.want+"\n") {
				t.Fatalf("%d %q", code, out)
			}
		})
	}
}

func TestContinueTerminalWidthAndStyle(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	t.Setenv("TERM", "xterm-256color")
	t.Setenv("NO_COLOR", "1")
	queueFixture(t, strings.Replace(previewOne, "LEGO", strings.Repeat("界", 24)+`\u001b[0m`, 1), func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, acquired) })
	for _, tc := range []struct {
		width uint16
		want  string
	}{{33, "    Acqu… · 82% played · 17m left"},
		{28, "    82% played · 17m left"}} {
		code, out := cli.terminalCommand(t, tc.width, "", "web", "continue", "--dry-run")
		if code != 0 || !strings.Contains(out, "…\n"+tc.want+"\n") || strings.Contains(out, "\x1b") {
			t.Errorf("%d %q", code, out)
		}
	}
	t.Setenv("NO_COLOR", "")
	_, out := cli.terminalCommand(t, 100, "", "web", "continue", "--dry-run")
	for _, want := range []string{"\x1b[1m", "\x1b[2mAcquired", "\x1b[0m", "82% played"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q: %q", want, out)
		}
	}
}

func TestContinueTerminalRetryAndCancel(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	t.Setenv("NO_COLOR", "1")
	calls := cli.continueFixture(t, continueMany)
	code, out := cli.terminalCommand(t, 80, "3\nx\n\n", "web", "continue")
	const prompt = "Enter queue number (Enter to cancel) › "
	if code != 0 || calls.Load() != 1 || !strings.Contains(out, "Continue listening · Web Player\n\n 2. First\n    2m played\n\n 4. Second line\n    1h 11m played\n\n") || strings.Count(out, prompt) != 3 || strings.Count(out, "Choose one of 2 or 4.") != 2 || !strings.HasSuffix(out, prompt) {
		t.Fatalf("%d %q", code, out)
	}
}

func TestContinueTerminalRefresh(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	t.Setenv("NO_COLOR", "1")
	calls := cli.continueFixture(t, continueMany, continueOne)
	code, out := cli.terminalSession(t, 80, "4\n1\n", []terminalReply{{"Refreshing unfinished episodes…", ""}, {"Enter queue number (Enter to cancel) › ", "\n"}}, "continue")
	if code != 0 || calls.Load() != 2 || !strings.Contains(out, "This episode is no longer in progress.") || !strings.Contains(out, "Continue listening · Local\n\n 1. One\n    16% played · 8m left") || strings.Count(out, "Enter queue number") != 2 {
		t.Fatalf("%d %q", code, out)
	}
}

func (cli *invocation) recordContinueBrowser(t *testing.T) func() string {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "calls")
	cli.shareTransport = fakeShare{}
	t.Setenv("PATH", dir)
	t.Setenv("CALLS", log)
	previous := cli.applicationAvailable
	cli.applicationAvailable = func(string) bool { return true }
	t.Cleanup(func() { cli.applicationAvailable = previous })
	const script = `#!/bin/sh
case "$5" in
  https://pocketcasts.com/podcast/show/aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa/test/*) echo "$5" >> "$CALLS"; echo ok ;;
  *clickedLabel*)
    if [ "$6" = click ]; then echo click >> "$CALLS"; echo '{"clicked":true,"clickedLabel":"Play episode","documentID":"page"}'
    else echo verify >> "$CALLS"; echo '{"playing":true,"documentID":"page"}'; fi ;;
  *) echo unexpected >> "$CALLS"; exit 1 ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "osascript"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	return func() string {
		data, err := os.ReadFile(log)
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		return string(data)
	}
}

func TestContinueTerminalRefreshUnauthorized(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	t.Setenv("NO_COLOR", "1")
	calls := cli.continueQueueFixture(t, func(w http.ResponseWriter, call int) {
		if call == 1 {
			fmt.Fprint(w, continueMany)
			return
		}
		w.WriteHeader(http.StatusUnauthorized)
	})
	browser := cli.recordContinueBrowser(t)
	code, out := cli.terminalCommand(t, 80, "4\n", "web", "continue", "--browser", "chrome")
	if got := browser(); got != "" {
		t.Fatalf("browser called after failed refresh: %q", got)
	}
	if code != 1 || calls.Load() != 2 || !strings.Contains(out, "401") ||
		!strings.Contains(out, "Replace or unset POCKETCASTS_ACCESS_TOKEN") ||
		!strings.Contains(out, "pocketcastsctl auth verify --json") || strings.Contains(out, "Continuing ") {
		t.Fatalf("exit=%d requests=%d output=%q", code, calls.Load(), out)
	}
}

func TestContinueTerminalRefreshPlaysReplacement(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	t.Setenv("NO_COLOR", "1")
	calls := cli.continueFixture(t, continueMany, continueOne, strings.Replace(continueOne, "95", "180", 1))
	browser := cli.recordContinueBrowser(t)
	code, out := cli.terminalSession(t, 80, "4\n", []terminalReply{
		{"Refreshing unfinished episodes…", ""},
		{"Enter queue number (Enter to cancel) › ", "1\n"},
	}, "web", "continue", "--browser", "chrome")
	if got := browser(); got != "https://pocketcasts.com/podcast/show/aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa/test/"+continueA+"\nclick\nverify\n" {
		t.Fatalf("unexpected browser actions %q, output=%q", got, out)
	}
	if code != 0 || calls.Load() != 3 || strings.Count(out, "Enter queue number") != 2 ||
		!strings.Contains(out, "This episode is no longer in progress.") ||
		!strings.Contains(out, " 1. One\n    16% played · 8m left") ||
		!strings.HasSuffix(out, "Continuing One · Web Player\n30% played · 7m left\n") {
		t.Fatalf("exit=%d requests=%d output=%q", code, calls.Load(), out)
	}
}

func TestContinueTerminalEmpty(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	for _, refresh := range []bool{false, true} {
		if refresh {
			cli.continueFixture(t, continueMany, `{"episodes":[]}`)
		} else {
			cli.continueFixture(t, `{"episodes":[]}`)
		}
		code, out := cli.terminalCommand(t, 80, "2\n", "web", "continue")
		if code != 1 || !strings.HasSuffix(out, "No unfinished episodes in Up Next.\n\nRun `pocketcastsctl queue` to find something to play.\n") {
			t.Fatalf("%d %q", code, out)
		}
	}
}

func TestContinueTerminalSuccess(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	t.Setenv("NO_COLOR", "1")
	calls := cli.continueFixture(t, continueMany, strings.Replace(continueOne, "95", "180", 1))
	startOperation := cli.queueOperationContext
	starts := 0
	cli.queueOperationContext = func(parent context.Context) (context.Context, context.CancelFunc) {
		starts++
		if n := calls.Load(); n != 2 {
			t.Errorf("browser deadline started after %d queue reads, want 2", n)
		}
		return startOperation(parent)
	}
	cli.setupEpisodePlayer(t)
	code, out := cli.terminalCommand(t, 80, "2\n", "web", "continue")
	if starts != 1 {
		t.Fatalf("browser deadline started %d times, want 1", starts)
	}
	if code != 0 || calls.Load() != 2 || !strings.HasSuffix(out, "\nContinuing One · Web Player\n30% played · 7m left\n") || strings.Contains(out, "playing:") {
		t.Fatalf("%d %q", code, out)
	}
}

func TestContinueTerminalSingle(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	t.Setenv("NO_COLOR", "1")
	cli.setupEpisodePlayer(t)
	var calls atomic.Int32
	queueFixture(t, previewOne, func(w http.ResponseWriter, r *http.Request) { calls.Add(1); io.WriteString(w, acquired) })
	code, out := cli.terminalCommand(t, 80, "", "web", "continue")
	if code != 0 || out != "Continuing LEGO · Web Player\n82% played · 17m left\n" || calls.Load() != 0 {
		t.Fatalf("%d %q calls=%d", code, out, calls.Load())
	}
	cli.terminalCommand(t, 80, "", "web", "continue", "--dry-run")
	code, out = cli.terminalCommand(t, 80, "", "web", "continue")
	if code != 0 || out != "Continuing LEGO · Web Player\nAcquired · 82% played · 17m left\n" || calls.Load() != 1 {
		t.Fatalf("%d %q calls=%d", code, out, calls.Load())
	}
}

func TestContinueTerminalNarrowSuccess(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	t.Setenv("NO_COLOR", "1")
	cli.continueFixture(t, continueOne)
	cli.setupEpisodePlayer(t)
	code, out := cli.terminalCommand(t, 24, "", "web", "continue")
	if code != 0 || !strings.Contains(out, "One") || !strings.Contains(out, "Web Player") {
		t.Fatalf("%d %q", code, out)
	}
}

func TestContinueSlowNamesStillOffersSelection(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	t.Setenv("NO_COLOR", "1")
	raw := `{"episodes":[` + legoRow + "," + otherRow + `],"episodeSync":[{"uuid":"` + firstID + `","playedUpTo":2},{"uuid":"` + secondID + `","playedUpTo":5}]}`
	var calls atomic.Int32
	queueFixture(t, raw, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		io.Copy(io.Discard, r.Body)
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
			t.Error("name lookup exceeded budget")
		}
	})
	code, out := cli.terminalCommand(t, 80, "\n", "continue")
	if calls.Load() != 1 || code != 0 || strings.Count(out, "Just started") != 2 || !strings.Contains(out, "Enter queue number") {
		t.Fatalf("calls=%d exit=%d %q", calls.Load(), code, out)
	}
}

func TestContinueTerminalFailureHasNoConfirmation(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	cli.continueFixture(t, continueOne)
	for _, args := range [][]string{{"continue"}, {"web", "continue", "--browser", "safari"}} {
		code, out := cli.terminalCommand(t, 80, "", args...)
		if code != 1 || strings.Contains(out, "Continuing") || out == "" {
			t.Fatalf("%v %d %q", args, code, out)
		}
	}
}

func TestContinueFractionalProgress(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	t.Setenv("NO_COLOR", "1")
	cli.continueFixture(t, strings.Replace(continueOne, `95,"duration":600`, `60.9,"duration":120`, 1))
	code, out := cli.terminalCommand(t, 80, "", "continue", "--dry-run")
	if code != 0 || !strings.Contains(out, "51% played · <1m left\n    Saved at 1:00\n") {
		t.Fatalf("%d %q", code, out)
	}
	code, out, stderr := cli.runForTest(t, []string{"web", "continue", "--dry-run"}, "")
	if code != 0 || stderr != "" || !strings.Contains(out, `"One"  [saved 1:00]`) {
		t.Fatalf("%d %q %q", code, out, stderr)
	}
}

func TestContinueNarrowProgress(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	t.Setenv("NO_COLOR", "1")
	cli.continueFixture(t, strings.Replace(continueOne, `95,"duration":600`, `28,"duration":4353`, 1))
	code, out := cli.terminalCommand(t, 28, "", "continue", "--dry-run")
	if code != 0 || !strings.Contains(out, " 1. One\n  Just started · 1h 12m left\n") {
		t.Fatalf("%d %q", code, out)
	}
}

func TestContinueInputDuringRedraw(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	t.Setenv("NO_COLOR", "1")
	// Exceed the PTY buffer so the redraw cannot finish before the first reply.
	var rows []string
	for i := 1; i <= 1000; i++ {
		rows = append(rows, fmt.Sprintf(`{"uuid":"%08d-1111-4111-8111-111111111111","title":"Replacement %d","playedUpTo":62}`, i, i))
	}
	calls := cli.continueFixture(t, continueMany, `{"episodes":[`+strings.Join(rows, ",")+`]}`)
	code, out := cli.terminalSession(t, 80, "4\n", []terminalReply{
		{"Refreshing unfinished episodes…", "1\n"},
		{"Enter queue number (Enter to cancel) › ", "\n"},
	}, "continue")
	if code != 0 || calls.Load() != 2 || !strings.Contains(out, "Replacement 1000") || strings.Count(out, "Enter queue number") != 2 {
		t.Fatalf("exit %d, %d requests, output tail %q", code, calls.Load(), out[max(0, len(out)-240):])
	}
}

func TestContinueConflictingProgressStopsPlayback(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	t.Setenv("NO_COLOR", "1")
	raw := strings.Replace(continueMany, `"title":"Second\nline"`, `"title":"Private","playedUpTo":90`, 1)
	cli.continueFixture(t, raw)
	browser := cli.recordContinueBrowser(t)
	const want = "continue: conflicting saved positions for Up Next episode #4.\nSaved progress could not be verified.\n\nRun `pocketcastsctl queue` to inspect your queue.\n"
	for _, args := range [][]string{{"web", "continue", "--browser", "chrome"}, {"continue"}, {"web", "continue", "--dry-run"}} {
		code, stdout, stderr := cli.runForTest(t, args, "")
		if code != 1 || stdout != "" || stderr != want {
			t.Errorf("%v exit=%d stdout=%q stderr=%q", args, code, stdout, stderr)
		}
	}
	if got := browser(); got != "" {
		t.Fatalf("unexpected browser actions %q", got)
	}
}
