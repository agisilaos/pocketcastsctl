package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"pocketcastsctl/internal/config"
)

func TestPickRequiresCompleteMenuAndPrompt(t *testing.T) {
	reader, writer := io.Pipe()
	reader.Close()
	defer writer.Close()
	for _, command := range []string{"web play", "play"} {
		for _, tc := range []struct {
			name     string
			stderr   io.Writer
			fzfFails bool
		}{
			{"closed stderr", writer, false},
			{"short row", &shortWriter{limit: len(" 1. O")}, false},
			{"short prompt after fzf failure", &shortWriter{limit: len(" 1. One  (aaaa1111)\nPick num")}, true},
		} {
			t.Run(command+"/"+tc.name, func(t *testing.T) {
				cli := newInvocation("pc")
				calls := cli.continueFixture(t, continueOne)
				web := cli.installWebRuntimeProbe(t)
				lookup := cli.lookPath
				cli.lookPath = func(name string) (string, error) {
					if name == "mpv" || name == "afplay" {
						t.Errorf("unexpected player lookup: %s", name)
					}
					return lookup(name)
				}
				if tc.fzfFails {
					installFakeFZF(t, "#!/bin/sh\nexit 2\n")
				}
				input := strings.NewReader("1\n")
				var out strings.Builder
				cli.stdin, cli.stdout, cli.stderr = input, &out, tc.stderr
				code := cli.withPickerTerminal().run(strings.Fields(command))
				if short, ok := tc.stderr.(*shortWriter); ok {
					if got := short.buf.String(); strings.Contains(got, "Enter to cancel") || !strings.Contains(got, io.ErrShortWrite.Error()) {
						t.Errorf("expected a short write diagnostic and no complete prompt, got %q", got)
					}
				}
				if code != 1 || input.Len() != len("1\n") || out.Len() != 0 || calls.Load() != 1 ||
					len(web.controllerOptions) != 0 || len(web.applicationNames) != 0 {
					t.Fatalf("exit %d, unread %d, stdout %q, requests %d, browser %+v", code, input.Len(), out.String(), calls.Load(), web)
				}
			})
		}
	}
}

func TestPickerSearchNoMatch(t *testing.T) {
	t.Setenv(config.EnvAccessToken, "test-token")
	installFakeFZF(t, "#!/bin/sh\nexit 2\n")
	const uuid = "a1111111-1111-1111-1111-111111111111"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"episodes":[{"uuid":"` + uuid + `","title":"Choose this episode"}]}`))
	}))
	defer server.Close()
	writeSmokeConfig(t, server.URL)
	code, stdout, stderr := newInvocation("pc").withPickerTerminal().runForTest(t, []string{"web", "play", "--search", "unmatched"}, "1\n")
	if code != 1 || stdout != "" || !strings.Contains(stderr, "no episodes matched") {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}

}

func TestQueuePickKeepsMultilineTitleOnOneRow(t *testing.T) {
	const first = "a1111111-1111-1111-1111-111111111111"
	const second = "b2222222-2222-2222-2222-222222222222"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"episodes":[
			{"uuid":"` + first + `","title":"Part One\n2 Sequel"},
			{"uuid":"` + second + `","title":"Second"}
		]}`))
	}))
	defer server.Close()
	t.Setenv("HOME", t.TempDir())
	t.Setenv(config.EnvAccessToken, "test-token")
	t.Setenv(config.EnvAPIBaseURL, server.URL)
	writeSmokeConfig(t, server.URL)
	pick := func(t *testing.T, input string) (int, string, string) {
		cli := newInvocation("pc")
		return cli.runForTestWithRunner(t, nil, input, func(cli invocation, _ []string) int {
			cfg, err := config.Load()
			if err != nil {
				t.Fatal(err)
			}
			snap, _, ok := cli.loadLocalPlaybackQueue(cfg, "play")
			if !ok {
				return 1
			}
			row, err := cli.pickQueueEpisode(snap.Snapshot(), "", pickerMenu{})
			if err != nil {
				t.Fatal(err)
			}
			return cli.renderEpisodeUUIDs("test", row.Episode.UUID)
		})
	}
	t.Run("fzf", func(t *testing.T) {
		// Select the line containing the only occurrence of Sequel, like fzf --filter.
		installFakeFZF(t, "#!/bin/sh\nexec /usr/bin/grep -F Sequel\n")
		code, stdout, stderr := pick(t, "")
		if code != 0 || stdout != first+"\n" || stderr != "" {
			t.Fatalf("Sequel belongs to episode 1, got code=%d stdout=%q stderr=%q", code, stdout, stderr)
		}
	})

	t.Run("numbered prompt", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		code, stdout, stderr := pick(t, "2\n")
		if code != 0 || stdout != second+"\n" || !strings.Contains(stderr, "1. Part One 2 Sequel  (a1111111)\n 2. Second  (b2222222)") {
			t.Fatalf("want two single-line choices and episode 2, got code=%d stdout=%q stderr=%q", code, stdout, stderr)
		}
	})
}
