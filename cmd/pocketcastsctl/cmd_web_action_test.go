package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pocketcastsctl/internal/config"
)

func (cli *invocation) setupWebActionFakeOsa(t *testing.T, output string) string {
	t.Helper()
	calls := setupWebStatusFakeOsa(t, output)
	t.Setenv(config.EnvConfigPath, filepath.Join(t.TempDir(), "config.json"))
	t.Setenv(config.EnvBrowser, "chrome")
	t.Setenv(config.EnvBrowserApp, "")
	t.Setenv(config.EnvURLContains, "pocketcasts.com")
	previous := cli.applicationAvailable
	cli.applicationAvailable = func(string) bool { return true }
	t.Cleanup(func() { cli.applicationAvailable = previous })
	return calls
}

func TestWebActionsPreserveControlLabelOutput(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	for _, tt := range []struct {
		action string
		label  string
	}{
		{"play", "Resume"},
		{"pause", "Pause episode"},
		{"toggle", "Play episode"},
		{"next", "Skip forward"},
		{"prev", "Skip back"},
	} {
		t.Run(tt.action, func(t *testing.T) {
			cli.setupWebActionFakeOsa(t, `{"clicked":true,"clickedLabel":"`+tt.label+`"}`)
			code, stdout, stderr := cli.runForTest(t, []string{"web", tt.action}, "")
			if code != 0 || stdout != tt.label+"\n" || stderr != "" {
				t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
			}
		})
	}
}

func TestWebActionFailuresDoNotPrintSuccess(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	for _, tt := range []struct {
		name, output, want string
	}{
		{"missing control", `{"clicked":false,"clickedLabel":""}`, "no matching control found"},
		{"malformed result", `{"clicked":true}`, "unexpected JS result"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cli.setupWebActionFakeOsa(t, tt.output)
			code, stdout, stderr := cli.runForTest(t, []string{"web", "play"}, "")
			if code != 1 || stdout != "" || !strings.Contains(stderr, tt.want) {
				t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
			}
		})
	}
}

func TestWebActionOutputFailure(t *testing.T) {
	for _, tc := range []struct{ command, label string }{
		{"web pause", "Pause episode"},
		{"pause", "Pause episode"},
		{"web toggle", "Pause episode"},
		{"web next", "Skip forward"},
	} {
		t.Run(tc.command, func(t *testing.T) {
			cli := newInvocation("pc")
			calls := cli.setupWebActionFakeOsa(t, `{"clicked":true,"clickedLabel":"`+tc.label+`"}`)
			args := strings.Fields(tc.command)
			closed := checkWriteFailure(t, cli, args, 1)
			short := checkShortWrite(t, cli, args, tc.label[:4])
			for _, diag := range []string{closed, short} {
				if !strings.Contains(diag, "clicked") || !strings.Contains(diag, "before retrying") {
					t.Errorf("missing recovery guidance after click: %q", diag)
				}
			}
			if got, err := os.ReadFile(calls); err != nil || string(got) != "xx" {
				t.Errorf("want one click per invocation, got %q, err=%v", got, err)
			}
		})
	}
}
