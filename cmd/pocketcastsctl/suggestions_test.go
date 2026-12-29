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
