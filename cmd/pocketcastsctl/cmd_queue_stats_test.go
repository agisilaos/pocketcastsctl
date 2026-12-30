package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestQueueStats(t *testing.T) {
	queueFixture(t, `{"episodes":[
 {"uuid":"`+continueA+`","title":"Private","podcast":"ABC","playedUpTo":8},
 {"uuid":"`+continueB+`","title":"Private","published":"date","url":"https://example.invalid"},
 {"uuid":"`+continueA+`","title":"Private","podcast":"abc","playedUpTo":8},
 {"uuid":"`+firstID+`","title":"Other","playedUpTo":1,"playedTo":2}
 ]}`, func(http.ResponseWriter, *http.Request) { t.Error("unexpected show lookup") })
	for _, tc := range []struct {
		args string
		want queueStats
	}{
		{"", queueStats{Total: 4, UniqueEpisodes: 3, RepeatedEntries: 1, Shows: 1, MissingShow: 2, Unplayed: 1, InProgress: 2, ConflictingProgress: 1, MissingAudioURL: 3, MissingPublished: 3, FirstPosition: 1, LastPosition: 4}},
		{"--show-id abc --offset 1 --in-progress", queueStats{Total: 1, UniqueEpisodes: 1, Shows: 1, InProgress: 1, MissingAudioURL: 1, MissingPublished: 1, FirstPosition: 3, LastPosition: 3}},
		{"--search Private --unplayed", queueStats{Total: 1, UniqueEpisodes: 1, MissingShow: 1, Unplayed: 1, FirstPosition: 2, LastPosition: 2}},
		{"--offset 99", queueStats{}},
	} {
		code, out, diag := runForTest(t, strings.Fields("queue api stats --json "+tc.args), "")
		var got queueStats
		if code != 0 || diag != "" || json.Unmarshal([]byte(out), &got) != nil || got != tc.want {
			t.Errorf("%s: %d %q %q", tc.args, code, out, diag)
		}
	}
	for _, args := range []string{"", "--plain"} {
		code, out, diag := runForTest(t, strings.Fields("queue api stats "+args), "")
		if code != 0 || diag != "" || (args == "--plain" && strings.Count(out, "\n") != 12) || (args == "" && (!strings.Contains(out, "3 distinct episodes · 1 repeat") || strings.Contains(out, "First position") || !strings.Contains(out, "Missing audio URL: 3"))) || strings.Contains(out, "Private") || strings.Contains(out, continueA) {
			t.Errorf("%s: %d %q %q", args, code, out, diag)
		}
	}
}

func TestQueueShows(t *testing.T) {
	queueFixture(t, `{"episodes":[
 {"uuid":"`+continueA+`","title":"Private","podcast":" ABC ","playedUpTo":8},
 {"uuid":"`+continueB+`","title":"Private","published":"date","url":"https://example.invalid"},
 {"uuid":"`+continueA+`","title":"Private","podcast":"abc","playedUpTo":8},
 {"uuid":"`+firstID+`","title":"Other","playedUpTo":1,"playedTo":2}
 ]}`, func(http.ResponseWriter, *http.Request) { t.Error("unexpected show lookup") })
	for _, tc := range []struct{ args, want string }{
		{"--columns podcast,total,unique_episodes,repeated_entries,first_position,last_position", "ABC\t2\t1\t1\t1\t3\n\t2\t2\t0\t2\t4\n"},
		{"--top 1 --columns podcast,in_progress,unplayed", "ABC\t2\t0\n"},
		{"--offset 1 --top 1 --columns total,conflicting_progress,missing_audio_url,missing_published", "2\t1\t1\t1\n"},
		{"--limit 2 --min-count 2 --json", "[]\n"},
		{"--search Private --unplayed --header --columns first_position", "first_position\n2\n"},
		{"--show-id abc --in-progress --offset 1 --columns podcast,first_position", "abc\t3\n"},
	} {
		code, out, diag := runForTest(t, strings.Fields("queue api shows "+tc.args), "")
		if code != 0 || out != tc.want || diag != "" {
			t.Errorf("%s: %d %q %q", tc.args, code, out, diag)
		}
	}
	for _, args := range []string{"--top=-1", "--min-count=-2", "--columns title", "--header --json", "--unplayed --in-progress", "unexpected"} {
		code, out, diag := runForTest(t, strings.Fields("queue api shows "+args), "")
		if code != 2 || out != "" || diag == "" {
			t.Error(args, code, out, diag)
		}
	}
}
