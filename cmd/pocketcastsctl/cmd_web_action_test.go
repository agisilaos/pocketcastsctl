package main

import (
	"net/http"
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
		{"resume", "Resume"},
		{"pause", "Pause episode"},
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
			code, stdout, stderr := cli.runForTest(t, []string{"web", "resume"}, "")
			if code != 1 || stdout != "" || !strings.Contains(stderr, tt.want) {
				t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
			}
		})
	}
}

func TestWebActionOutputFailure(t *testing.T) {
	for _, tc := range []struct{ command, label string }{
		{"web pause", "Pause episode"},
		{"web resume", "Resume"},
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

type fakeShare struct{ calls *int }

func (s fakeShare) RoundTrip(req *http.Request) (*http.Response, error) {
	if s.calls != nil {
		*s.calls++
	}
	page := "https://pocketcasts.com/podcast/show/" + showA + "/test/" + strings.TrimPrefix(req.URL.Path, "/episode/")
	return &http.Response{StatusCode: 302, Header: http.Header{"Location": {page}}, Body: http.NoBody}, nil
}

func (cli *invocation) setupEpisodePlayer(t *testing.T) string {
	t.Helper()
	cli.shareTransport = fakeShare{}
	log := cli.setupWebActionFakeOsa(t, `{"clicked":true,"clickedLabel":"Play episode","documentID":"page"}`)
	t.Setenv("VERIFICATION", `{"playing":true,"documentID":"page"}`)
	return log
}

func TestWebEpisodeConfirmationOutput(t *testing.T) {
	for _, command := range []string{"web play 1", "web play", "web continue"} {
		for _, mode := range []string{"success", "closed", "short"} {
			t.Run(command+"/"+mode, func(t *testing.T) {
				cli := newInvocation("pc")
				requests := cli.continueFixture(t, continueOne)
				if command == "web play" {
					cli = cli.withPickerTerminal()
					installFakeFZF(t, "#!/bin/sh\nprintf ' 1 One\\n'\n")
				}
				browser := cli.setupEpisodePlayer(t)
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
				if got, err := os.ReadFile(browser); err != nil || string(got) != "xxx" || requests.Load() != 1 {
					t.Errorf("want one listing, navigation, click and verification, got requests %d, browser calls %q, err %v", requests.Load(), got, err)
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

func TestWebEpisodeCannotConfirm(t *testing.T) {
	cli := newInvocation("pc")
	cli.continueFixture(t, continueOne)
	log := cli.setupEpisodePlayer(t)
	t.Setenv("VERIFICATION", `{"playing":true,"documentID":"changed"}`)
	code, out, diag := cli.runForTest(t, []string{"web", "play", continueA}, "")
	const want = "Could not confirm playback of “One”.\nCheck the Web Player before retrying.\n"
	if code != 1 || out != "" || diag != want {
		t.Fatalf("code=%d out=%q diag=%q", code, out, diag)
	}
	if got, err := os.ReadFile(log); err != nil || string(got) != "xxx" {
		t.Fatalf("want navigation, click and one check, got %q %v", got, err)
	}
}

func TestWebEpisodeLookupBoundary(t *testing.T) {
	for _, tc := range []struct {
		name, fields string
		preview      bool
		lookups      int
		want         string
	}{
		{"private", `"isPrivate":true,`, false, 0, "private episodes"},
		{"private podcast", `"podcast":{"private":true},`, false, 0, "private episodes"},
		{"preview", "", true, 0, ""},
		{"wrong podcast", `"podcast":"` + continueB + `",`, false, 1, "could not verify"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cli := newInvocation("pc")
			cli.continueFixture(t, strings.Replace(continueOne, `"title":`, tc.fields+`"title":`, 1))
			log := cli.setupEpisodePlayer(t)
			args := []string{"web", "play", "1"}
			if tc.preview {
				args = append(args, "--dry-run")
			}
			var calls int
			cli.shareTransport = fakeShare{calls: &calls}
			code, out, diag := cli.runForTest(t, args, "")
			if calls != tc.lookups {
				t.Fatalf("got %d lookups, want %d", calls, tc.lookups)
			}
			t.Logf("exit %d stdout %q stderr %q", code, out, diag)
			if tc.preview {
				if code != 0 || !strings.Contains(out, "One") || diag != "" {
					t.Fatal("preview failed")
				}
			} else if code != 1 || out != "" || !strings.Contains(diag, tc.want) {
				t.Fatal("unexpected failure")
			}
			if data, err := os.ReadFile(log); len(data) != 0 || (err != nil && !os.IsNotExist(err)) {
				t.Fatalf("browser calls %q err=%v", data, err)
			}
		})
	}
}

type missingShare []string

func (s *missingShare) RoundTrip(req *http.Request) (*http.Response, error) {
	*s = append(*s, req.Method)
	return &http.Response{StatusCode: http.StatusNotFound, Body: http.NoBody}, nil
}

func TestWebEpisodeRepeatedPrivacy(t *testing.T) {
	const one = `{"uuid":"` + continueA + `","title":"One","playedUpTo":95}`
	const marked = `{"uuid":"` + continueA + `","title":"One","private":true}`
	nested := `{"uuid":" ` + strings.ToUpper(continueA) + ` ","title":"One","podcast":{"isPrivate":true}}`
	for _, tc := range []struct{ command, rows string }{
		{"web play 1", one + "," + marked},
		{"web continue", one + "," + marked},
		{"web play 2", marked + "," + one},
		{"web continue", one + "," + nested},
		{"web play 2", nested + "," + one},
		{"web play 2", marked + `,{"uuid":"` + continueA + `","title":"One","isPrivate":false}`},
		{"web play 1 --dry-run", one + "," + marked},
		{"web continue --dry-run", one + "," + marked},
	} {
		t.Run(tc.command, func(t *testing.T) {
			cli := newInvocation("pc")
			reads := cli.continueFixture(t, `{"episodes":[`+tc.rows+`]}`)
			log := cli.setupEpisodePlayer(t)
			var requests missingShare
			cli.shareTransport = &requests
			code, out, diag := cli.runForTest(t, strings.Fields(tc.command), "")
			browser, err := os.ReadFile(log)
			t.Logf("reads=%d share=%v browser=%q exit=%d stdout=%q stderr=%q", reads.Load(), requests, browser, code, out, diag)
			if err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
			if reads.Load() != 1 || len(requests) != 0 || len(browser) != 0 {
				t.Fatal("expected only one queue read and no share or browser calls")
			}
			if strings.HasSuffix(tc.command, "--dry-run") {
				if code != 0 || !strings.Contains(out, "One") || diag != "" {
					t.Fatal("expected a successful preview")
				}
			} else if code != 1 || out != "" || !strings.Contains(diag, "private episodes have no public Web Player link") {
				t.Fatal("expected private episode failure")
			}
		})
	}
}

func TestWebEpisodeUnrelatedPrivacy(t *testing.T) {
	cli := newInvocation("pc")
	reads := cli.continueFixture(t, `{"episodes":[{"uuid":"`+continueB+`","title":"Two","private":true},{"uuid":"`+continueA+`","title":"One"}]}`)
	log := cli.setupEpisodePlayer(t)
	var calls int
	cli.shareTransport = fakeShare{calls: &calls}
	code, out, diag := cli.runForTest(t, []string{"web", "play", "2"}, "")
	browser, err := os.ReadFile(log)
	if reads.Load() != 1 || calls != 1 || err != nil || string(browser) != "xxx" || code != 0 || out != "playing: One\n" || diag != "" {
		t.Fatalf("reads=%d share=%d browser=%q err=%v exit=%d stdout=%q stderr=%q", reads.Load(), calls, browser, err, code, out, diag)
	}
}
