package main

import (
	"strings"
	"testing"
)

func TestPickerTrimsEpisodeUUID(t *testing.T) {
	for _, key := range []string{"uuid", "episodeUuid", "episode_uuid"} {
		t.Run(key, func(t *testing.T) {
			cli := newInvocation("pocketcastsctl")
			cli.continueFixture(t, `{"episodes":[{"`+key+`":"  `+continueA+`\n","title":"First"}]}`)
			code, out, stderr := cli.runForTest(t, []string{"web", "play", "1", "--dry-run"}, "1\n")
			if code != 0 || !strings.Contains(out, "("+continueA+")") {
				t.Fatalf("want one clean episode ID, got exit %d out=%q stderr=%q", code, out, stderr)
			}
		})
	}
}

func TestQueueRemoveRejectsSplitRecords(t *testing.T) {
	cli := newInvocation("pc")
	cli.continueFixture(t, "{}")
	for _, flag := range []string{"--dry-run", "--force"} {
		for _, bad := range []string{"first\rsecond", "first\nsecond"} {
			code, out, diag := cli.runForTest(t, []string{"queue", "rm", flag, "ok", bad}, "")
			if code != 2 || out != "" || !strings.Contains(diag, "line break") {
				t.Errorf("%s code=%d out=%q diag=%q", flag, code, out, diag)
			}
		}
	}
}
