package main

import (
	"strings"
	"testing"
)

func TestExplicitBrowserReplacesInheritedApplication(t *testing.T) {
	for _, command := range []string{"web status", "web play", "web tabs", "queue ls", "queue api play 1", "queue api pick", "continue"} {
		t.Run(command, func(t *testing.T) {
			cli := newInvocation("pocketcastsctl")
			cli.continueFixture(t, `{"episodes":[{"uuid":"`+continueA+`","title":"One","playedUpTo":12}]}`)
			writeSavedConfigForTest(t, map[string]any{"browser": "chrome", "browser_app": "Google Chrome"})
			for _, tc := range []struct {
				flags []string
				want  string
			}{
				{[]string{"--browser", "safari"}, "Safari"},
				{[]string{"--browser-app", "Safari Preview", "--browser", "safari"}, "Safari Preview"},
				{nil, "Google Chrome"},
			} {
				first := ""
				cli.applicationAvailable = func(app string) bool {
					if first == "" {
						first = app
					}
					return false
				}
				args := append(strings.Fields(command), tc.flags...)
				code, _, stderr := cli.runForTest(t, args, "1\n")
				if first != tc.want || code != 1 {
					t.Errorf("%v checked %q, want %q (exit %d, %s)", args, first, tc.want, code, stderr)
				}
			}
			if got := readSavedConfigForTest(t)["browser_app"]; got != "Google Chrome" {
				t.Errorf("saved application changed to %v", got)
			}
		})
	}
}
