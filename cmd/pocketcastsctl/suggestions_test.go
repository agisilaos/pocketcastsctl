package main

import (
	"slices"
	"strings"
	"testing"
)

func TestSpellingHints(t *testing.T) {
	cli := newInvocation("pc")
	cli.isolateBrowserSettings(t)
	for _, tc := range []struct{ command, hint string }{
		{"queeu", "help queue"}, {"statUs", "help status"}, {"help queue api remvoe", "help queue api remove"},
		{"help paly", "help play"}, {"config shw", "help config show"}, {"auth verfy", "help auth verify"},
		{"web statuz", "help web status"}, {"local pausse", "help local pause"}, {"har grahpql", "help har graphql"},
		{"setup chek", "help setup check"}, {"queue aip", "help queue api"}, {"queue api pla", "help queue api play"},
		{"queue api add --titlte=PRIVATE", "--title"}, {"doctor explain doctor.auth.invlaid", "doctor.auth.invalid"},
		{"queue api play --dryrun", "--dry-run"}, {"completion bahs", "bash"},
	} {
		code, _, diag := cli.runForTest(t, strings.Fields(tc.command), "")
		if code != 2 || !strings.Contains(diag, "hint:") || !strings.Contains(diag, tc.hint) || strings.Contains(diag, "PRIVATE") {
			t.Errorf("%s code=%d diag=%.130q", tc.command, code, diag)
		}
	}
}

func TestNoGuessOnAmbiguity(t *testing.T) {
	for _, word := range []string{"bsh", "sh", "bash extra", strings.Repeat("x", 1000)} {
		if got := spellingHint(word, slices.Values(shells)); got != "" {
			t.Errorf("%q matched %s", word, got)
		}
	}
}

func TestFlagValueGuidance(t *testing.T) {
	cli := newInvocation("pc")
	cli.isolateBrowserSettings(t)
	for _, cmd := range []string{
		"web status --browser",
		"auth import-browser --browser",
		"web login --browser-app",
		"queue api pick --url-contains",
		"continue --web-base",
		"auth import-browser --profile",
		"auth login --email",
		"queue api add --episode-json",
		"queue api add --uuid",
		"queue api add --podcast",
		"queue api add --title",
		"queue api add --published",
		"queue api add --url",
		"web login --url",
		"queue api play 1 --search",
		"queue --limit",
		"now --interval",
		"now --max-updates",
		"har summarize file --host",
		"now --interval 0s", "now --max-updates -1", "now --interval 3",
		"queue --limit=three",
		"now --max-updates abc",
		"queue --json=maybe",
	} {
		code, out, diag := cli.runForTest(t, strings.Fields(cmd), "")
		_, hint, ok := strings.Cut(diag, "hint: ")
		if code != 2 || out != "" || !ok || strings.TrimSpace(hint) == "" {
			t.Errorf("%s exit %d: missing hint", cmd, code)
		}
		if cmd == "web login --url" && !strings.Contains(hint, defaultWebPlayerURL) {
			t.Error(hint)
		}
		if cmd == "queue --json=maybe" && !strings.Contains(hint, "--json=false") {
			t.Error(hint)
		}
	}
}
