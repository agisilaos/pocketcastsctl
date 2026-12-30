package main

import (
	"pocketcastsctl/internal/app"
	"pocketcastsctl/internal/config"
	"strings"
	"testing"
)

func TestHumanOutputKeepsRows(t *testing.T) {
	cli := newInvocation("pc")
	var out strings.Builder
	cli.stdout = &out
	cli.stderr = &out
	const dirty = "a  b\r\nc\x1bd\u2028e"
	var now app.NowSnapshot
	now.Local.Title = dirty
	now.Queue.Status = app.QueueReady
	now.Queue.NextTitle = dirty
	now.Auth.Error = dirty
	now.Web.EpisodeTitle = new(dirty)
	cli.printNowHuman(now, config.Default())
	cli.printEffectiveConfig(config.Config{BrowserApp: dirty, APIHeaders: map[string]string{dirty: dirty}})
	cli.printSetupHuman(setupReport{Error: dirty, Steps: []setupStep{{Hint: dirty}}}, 1)
	cli.printWarnings("local", []string{dirty})
	if strings.ContainsAny(out.String(), "\r\x1b\u2028") || strings.Count(out.String(), "a  b c d e") < 9 {
		t.Fatalf("%q", out.String())
	}
}

func TestQueueHumanSingleLine(t *testing.T) {
	cli := newInvocation("pc")
	cli.continueFixture(t, `{"episodes":[{"uuid":"`+continueA+`","url":"https://example.invalid/audio","title":"Line\nTwo","published":"A\rB"},{"uuid":"`+continueB+`","url":"https://example.invalid/audio","title":"Other"}]}`)
	for _, args := range [][]string{{"queue"}, {"queue", "api", "move", "1", "2", "--dry-run"}, {"play", "1", "--dry-run"}, {"local", "play", "1", "--dry-run"}} {
		code, out, diag := cli.runForTest(t, args, "")
		if code != 0 || !strings.Contains(out, "Line Two") || strings.Contains(out, "\r") {
			t.Errorf("%v code=%d out=%q diag=%q", args, code, out, diag)
		}
	}
}
