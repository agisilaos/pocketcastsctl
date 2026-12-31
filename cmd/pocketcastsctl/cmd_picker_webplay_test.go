package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pocketcastsctl/internal/pocketcasts"
)

func TestPickEpisodeInteractiveSelectsWithFZF(t *testing.T) {
	installFakeFZF(t, "#!/bin/sh\nprintf ' 2  Second episode  (second-u)\\n'\n")

	chosen, err, stdout, stderr := runPickerForTest(t, pickerTestOccurrences(), "")
	if err != nil {
		t.Fatalf("pickEpisodeInteractive() error = %v", err)
	}
	if chosen.QueueIndex != 1 || chosen.Episode.UUID != "second-uuid" {
		t.Fatalf("pickEpisodeInteractive() occurrence = %+v, want second queue occurrence", chosen)
	}
	if stdout != "" || stderr != "" {
		t.Fatalf("unexpected prompt fallback: stdout=%q stderr=%q", stdout, stderr)
	}
}

func TestPickEpisodeInteractiveFZFCancellationDoesNotFallBack(t *testing.T) {
	installFakeFZF(t, "#!/bin/sh\nexit 130\n")

	_, err, stdout, stderr := runPickerForTest(t, pickerTestOccurrences(), "2\n")
	if !errors.Is(err, errPickerCanceled) {
		t.Fatalf("pickEpisodeInteractive() error = %v, want errPickerCanceled", err)
	}
	if stdout != "" || stderr != "" {
		t.Fatalf("fzf cancellation opened prompt fallback: stdout=%q stderr=%q", stdout, stderr)
	}
}

func TestPickEpisodeInteractiveMissingFZFFallsBackToPrompt(t *testing.T) {
	t.Setenv("PATH", t.TempDir())

	chosen, err, stdout, stderr := runPickerForTest(t, pickerTestOccurrences(), "2\n")
	assertPromptSelection(t, chosen, err, stdout, stderr)
}

func TestPickEpisodeInteractiveFZFFailureFallsBackToPrompt(t *testing.T) {
	installFakeFZF(t, "#!/bin/sh\nexit 2\n")

	chosen, err, stdout, stderr := runPickerForTest(t, pickerTestOccurrences(), "2\n")
	assertPromptSelection(t, chosen, err, stdout, stderr)
}

func TestPickEpisodeInteractiveMalformedFZFOutputFallsBackToPrompt(t *testing.T) {
	installFakeFZF(t, "#!/bin/sh\nprintf 'not-an-episode\\n'\n")

	chosen, err, stdout, stderr := runPickerForTest(t, pickerTestOccurrences(), "2\n")
	assertPromptSelection(t, chosen, err, stdout, stderr)
}

func TestPickEpisodeInteractiveEOFDoesNotSelectPartialInput(t *testing.T) {
	t.Setenv("PATH", t.TempDir())

	_, err, _, _ := runPickerForTest(t, pickerTestOccurrences(), "oops\n2")
	if !errors.Is(err, errPickerCanceled) {
		t.Fatalf("partial input at EOF: %v", err)
	}
}

func TestPickEpisodeInteractivePromptEOFCancels(t *testing.T) {
	t.Setenv("PATH", t.TempDir())

	_, err, _, stderr := runPickerForTest(t, pickerTestOccurrences(), "")
	if !errors.Is(err, errPickerCanceled) {
		t.Fatalf("pickEpisodeInteractive() error = %v, want errPickerCanceled", err)
	}
	if !strings.Contains(stderr, "Play in the Web Player, number (Enter to cancel):") {
		t.Fatalf("stderr = %q, want prompt", stderr)
	}
}

func installFakeFZF(t *testing.T, script string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "fzf")
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake fzf: %v", err)
	}
	t.Setenv("PATH", dir)
}

func runPickerForTest(t *testing.T, candidates []queueOccurrence, stdin string) (queueOccurrence, error, string, string) {
	t.Helper()
	var chosen queueOccurrence
	var pickErr error
	_, stdout, stderr := newInvocation("pocketcastsctl").runForTestWithRunner(t, nil, stdin, func(cli invocation, _ []string) int {
		chosen, pickErr = cli.pickEpisodeInteractive(candidates, pickerMenu{})
		return 0
	})
	return chosen, pickErr, stdout, stderr
}

func assertPromptSelection(t *testing.T, chosen queueOccurrence, err error, stdout, stderr string) {
	t.Helper()
	if err != nil {
		t.Fatalf("pickEpisodeInteractive() error = %v", err)
	}
	if chosen.QueueIndex != 1 || chosen.Episode.UUID != "second-uuid" {
		t.Fatalf("pickEpisodeInteractive() occurrence = %+v, want second queue occurrence", chosen)
	}
	if stdout != "" {
		t.Fatalf("stdout = %q, picker UI must use stderr", stdout)
	}
	if !strings.Contains(stderr, " 2. Second episode") {
		t.Fatalf("stderr = %q, want numbered prompt options", stderr)
	}
	if !strings.Contains(stderr, "Play in the Web Player, number (Enter to cancel):") {
		t.Fatalf("stderr = %q, want prompt", stderr)
	}
}

func pickerTestOccurrences() []queueOccurrence {
	return queueOccurrences([]pocketcasts.UpNextEpisode{
		{UUID: "first-uuid", Title: "First episode"},
		{UUID: "second-uuid", Title: "Second episode"},
	})
}

// Keep buffer-backed stream tests independent of the host terminal.
func (cli invocation) withPickerTerminal() invocation {
	cli.isTerminal = func(int) bool { return true }
	return cli
}

func TestPlayPickerRejectsScriptAndAmbiguousInputBeforeQueue(t *testing.T) {
	cli := newInvocation("pc")
	calls := cli.continueFixture(t, continueOne)
	for _, command := range []string{"play", "web play"} {
		for _, tc := range []struct{ args, want string }{
			{"", "no terminal"}, {"--search One", "no terminal"},
			{"--dry-run", "requires an episode"}, {"--search One --dry-run", "requires an episode"},
			{"--search One 1", "either --search"}, {"One --search One", "either --search"},
			{"--search= " + continueA, "either --search"},
		} {
			args := strings.Fields(command + " " + tc.args)
			code, out, diag := cli.runForTest(t, args, "1\n")
			if code != 2 || out != "" || !strings.Contains(diag, tc.want) || calls.Load() != 0 {
				t.Fatalf("%v: exit %d, out %q, err %q, requests %d", args, code, out, diag, calls.Load())
			}
		}
	}
}

func TestFilteredPickerUsesOriginalQueueNumbers(t *testing.T) {
	rows := pickerTestOccurrences()
	rows[0].QueueIndex, rows[1].QueueIndex = 1, 3
	t.Setenv("PATH", t.TempDir())
	chosen, err, _, diag := runPickerForTest(t, rows, "1\noops\n4\n")
	if err != nil || chosen.QueueIndex != 3 || !strings.Contains(diag, " 4. ") || strings.Count(diag, "displayed queue numbers") != 2 {
		t.Fatalf("%v %v %q", chosen, err, diag)
	}
	installFakeFZF(t, "#!/bin/sh\nwhile read -r n rest; do if [ \"$n\" = 4 ]; then echo \"$n $rest\"; fi; done\n")
	chosen, err, _, diag = runPickerForTest(t, rows, "")
	if err != nil || chosen.QueueIndex != 3 || diag != "" {
		t.Fatalf("%v %v %q", chosen, err, diag)
	}
}
