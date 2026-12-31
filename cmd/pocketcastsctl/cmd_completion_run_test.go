package main

import (
	"strings"
	"testing"
)

func TestRunCompletionUnknownShell(t *testing.T) {
	code, _, stderr := runForTest(t, []string{"completion", "powershell"}, "")
	if code != 2 {
		t.Fatalf("exit code = %d, want 2", code)
	}
	if !strings.Contains(stderr, "unknown shell: powershell") {
		t.Fatalf("stderr missing unknown shell message: %q", stderr)
	}
}

func TestRunCompletionBashWritesScript(t *testing.T) {
	code, stdout, stderr := runForTest(t, []string{"completion", "bash"}, "")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0; stderr=%q", code, stderr)
	}
	if !strings.Contains(stdout, "_pocketcastsctl_completions") {
		t.Fatalf("stdout missing bash completion function: %q", stdout)
	}
}

func TestCompletionHelpPointsToSetupGuide(t *testing.T) {
	code, out, stderr := runForTest(t, []string{"help", "completion"}, "")
	if code != 0 || stderr != "" || strings.Count(out, "\n") > 8 {
		t.Fatalf("exit %d, help %q, stderr %q", code, out, stderr)
	}
	for _, want := range []string{"<bash|zsh|fish>", "before the optional pc", "https://github.com/agisilaos/pocketcastsctl/blob/main/docs/shell-completion.md"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in %q", want, out)
		}
	}
}
