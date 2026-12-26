package main

import (
	"testing"
)

func TestPickerTrimsEpisodeUUID(t *testing.T) {
	for _, key := range []string{"uuid", "episodeUuid", "episode_uuid"} {
		t.Run(key, func(t *testing.T) {
			cli := newInvocation("pocketcastsctl")
			cli.continueFixture(t, `{"episodes":[{"`+key+`":"  `+continueA+`\n","title":"First"}]}`)
			code, out, stderr := cli.runForTest(t, []string{"queue", "api", "pick", "--no-play"}, "1\n")
			if code != 0 || out != continueA+"\n" {
				t.Fatalf("want one clean episode ID, got exit %d out=%q stderr=%q", code, out, stderr)
			}
		})
	}
}
