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
		{"", queueStats{Total: 4, Shows: 1, MissingShow: 2, Unplayed: 1, InProgress: 2, ConflictingProgress: 1, MissingAudioURL: 3, MissingPublished: 3, FirstPosition: 1, LastPosition: 4}},
		{"--show-id abc --in-progress", queueStats{Total: 2, Shows: 1, InProgress: 2, MissingAudioURL: 2, MissingPublished: 2, FirstPosition: 1, LastPosition: 3}},
		{"--search Private --unplayed", queueStats{Total: 1, MissingShow: 1, Unplayed: 1, FirstPosition: 2, LastPosition: 2}},
		{"--search Absent", queueStats{}},
	} {
		code, out, diag := runForTest(t, strings.Fields("queue api stats --json "+tc.args), "")
		var got queueStats
		if code != 0 || diag != "" || json.Unmarshal([]byte(out), &got) != nil || got != tc.want || strings.Contains(out, "repeated_entries") || strings.Contains(out, "unique_episodes") {
			t.Errorf("%s: %d %q %q", tc.args, code, out, diag)
		}
	}
	code, out, diag := runForTest(t, strings.Fields("queue api stats"), "")
	if code != 0 || diag != "" || !strings.Contains(out, "4 entries from 1 show") || strings.Contains(out, "repeat") || strings.Contains(out, "First position") || !strings.Contains(out, "Missing audio URL: 3") || strings.Contains(out, "Private") || strings.Contains(out, continueA) {
		t.Errorf("%d %q %q", code, out, diag)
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
		{"--columns podcast,total,first_position,last_position", "ABC\t2\t1\t3\n\t2\t2\t4\n"},
		{"--top 1 --columns podcast,in_progress,unplayed", "ABC\t2\t0\n"},
		{"--unplayed --top 1 --columns total,conflicting_progress,missing_audio_url,missing_published", "1\t0\t0\t0\n"},
		{"--min-count 3 --json", "[]\n"},
		{"--search Private --unplayed --header --columns first_position", "first_position\n2\n"},
		{"--in-progress --columns podcast,first_position", "ABC\t1\n"},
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

func TestRemovedQueueFilters(t *testing.T) {
	cli := newInvocation("pc")
	reads := cli.continueFixture(t, continueOne)
	for _, cmd := range []string{"queue api stats --plain", "queue api stats --offset 1", "queue api stats --limit 1", "queue api shows --limit 1", "queue api shows --offset 1", "queue api shows --show-id abc", "queue api shows --columns unique_episodes", "queue --columns is_repeat", "queue --repeats", "queue --occurrence repeat", "queue --audio present", "queue --publication dated"} {
		code, out, diag := cli.runForTest(t, strings.Fields(cmd), "")
		if code != 2 || out != "" || diag == "" || reads.Load() != 0 {
			t.Errorf("%s: %d %q %q", cmd, code, out, diag)
		}
	}
}
