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

func TestWebEpisodeConfirmationOutput(t *testing.T) {
	for _, command := range []string{"queue api play 1", "play 1", "queue api pick", "continue"} {
		for _, mode := range []string{"success", "closed", "short"} {
			t.Run(command+"/"+mode, func(t *testing.T) {
				cli := newInvocation("pc")
				requests := cli.continueFixture(t, continueOne)
				if command == "queue api pick" {
					installFakeFZF(t, "#!/bin/sh\nprintf ' 1 One\\n'\n")
				}
				browser := cli.setupWebActionFakeOsa(t, `{"clicked":true,"clickedLabel":"Play"}`)
				args := strings.Fields(command)
				var diag string
				switch mode {
				case "success":
					code, out, stderr := cli.runForTest(t, args, "")
					if code != 0 || out != "playing: One\n" || stderr != "" {
						t.Errorf("exit %d, stdout %q, stderr %q", code, out, stderr)
					}
				case "closed":
					diag = checkWriteFailure(t, cli, args, 1)
				case "short":
					diag = checkShortWrite(t, cli, args, "playing: One")
				}
				if mode != "success" && (!strings.Contains(diag, "clicked") || !strings.Contains(diag, "Check the Web Player before retrying")) {
					t.Errorf("missing recovery guidance after click: %q", diag)
				}
				if got, err := os.ReadFile(browser); err != nil || string(got) != "xx" || requests.Load() != 1 {
					t.Errorf("want one listing, navigation and click, got requests %d, browser calls %q, err %v", requests.Load(), got, err)
				}
			})
		}
	}
}

func TestMalformedBrowserReplyIsNotRetried(t *testing.T) {
	cli := newInvocation("pc")
	calls := cli.setupWebActionFakeOsa(t, "PRIVATE_TITLE timeout")
	code, out, diag := cli.runForTest(t, []string{"web", "status"}, "")
	data, err := os.ReadFile(calls)
	if code != 1 || out != "" || err != nil || string(data) != "x" || strings.Contains(diag, "PRIVATE_TITLE") {
		t.Fatalf("code=%d diag=%q attempts=%q err=%v", code, diag, data, err)
	}
}

func TestWebTabsPlainRows(t *testing.T) {
	cli := newInvocation("pc")
	cli.setupWebActionFakeOsa(t, `["one\n\rtwo","three\tfour"]`)
	code, out, diag := cli.runForTest(t, []string{"web", "tabs", "--plain"}, "")
	if code != 0 || out != "one two\nthree four\n" {
		t.Fatalf("code=%d out=%q diag=%q", code, out, diag)
	}
}

func TestWebLoginPartialSuccess(t *testing.T) {
	cli := newInvocation("pc")
	cli.isolateBrowserSettings(t)
	cli.applicationAvailable = func(string) bool { return true }
	cli.openWebLoginBrowser = func(string, string, ...string) error {
		return os.Mkdir(os.Getenv(config.EnvConfigPath), 0700)
	}
	code, _, diag := cli.runForTest(t, []string{"web", "login", "--browser", "chrome"}, "")
	if code != 1 || !strings.Contains(diag, "browser opened") || !strings.Contains(diag, "config show --saved") {
		t.Fatalf("code=%d diag=%q", code, diag)
	}
}
