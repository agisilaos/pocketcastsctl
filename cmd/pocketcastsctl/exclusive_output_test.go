package main

import (
	"os"
	"strings"
	"testing"

	"pocketcastsctl/internal/config"
)

func TestRejectMixedOutputBeforeChecksOrRepairs(t *testing.T) {
	for _, cmd := range []string{"now --json --plain", "doctor --quick --plain --json --fix --apply"} {
		t.Run(cmd, func(t *testing.T) {
			cli := newInvocation("pocketcastsctl")
			calls := cli.continueFixture(t, `{"episodes":[]}`)
			t.Setenv(config.EnvBrowser, "chromium")
			t.Setenv(config.EnvBrowserApp, "")
			code, out, stderr := cli.runForTest(t, strings.Fields(cmd), "")
			if code != 2 || out != "" || !strings.Contains(stderr, "--json") || !strings.Contains(stderr, "--plain") || calls.Load() != 0 {
				t.Errorf("exit %d, requests %d, stdout length %d, stderr %q", code, calls.Load(), len(out), stderr)
			}
			if _, err := os.Stat(config.Path()); !os.IsNotExist(err) {
				t.Errorf("expected no config write, stat returned %v", err)
			}
		})
	}
}
