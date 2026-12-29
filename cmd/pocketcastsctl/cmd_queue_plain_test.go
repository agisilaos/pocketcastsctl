package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestQueuePlainFields(t *testing.T) {
	const raw = `{"episodes":[
		{"uuid":"` + firstID + `","title":"Design\tNotes\r\nPart 2","published":"2026-12-24T00:00:00Z"},
		{"uuid":"` + secondID + `","title":"Η   ιστορία\n\t\rτης\rμουσικής 🎙️"},
		{"uuid":"33333333-3333-4333-8333-333333333333","title":"A\nB","published":"2026\t12\n24"}
	]}`
	queueFixture(t, raw, func(http.ResponseWriter, *http.Request) {
		t.Error("unexpected podcast lookup")
	})
	const want = "1\tDesign Notes Part 2\t11111111\t2026-12-24\n" +
		"2\tΗ   ιστορία της μουσικής 🎙️\t22222222\t\n" +
		"3\tA B\t33333333\t2026 12 24\n"
	for _, args := range [][]string{{"queue", "--plain"}, {"queue", "api", "ls", "--plain"}} {
		code, out, err := runForTest(t, args, "")
		if code != 0 || out != want || err != "" {
			t.Errorf("%v: code=%d stdout=%q stderr=%q, want %q", args, code, out, err, want)
		}
	}

	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"queue", "--header"}, "position\ttitle\tid\tdate\n" + want},
		{[]string{"queue", "api", "ls", "--columns", "uuid, title,published,podcast", "--limit", "1", "--header"}, "uuid\ttitle\tpublished\tpodcast\n" + firstID + "\tDesign Notes Part 2\t2026-12-24T00:00:00Z\t\n"},
		{[]string{"queue", "--columns=title,position", "--offset", "2"}, "A B\t3\n"},
		{[]string{"queue", "--columns=uuid", "--header", "--offset", "10"}, "uuid\n"},
	} {
		code, out, err := runForTest(t, tc.args, "")
		if code != 0 || out != tc.want || err != "" {
			t.Errorf("%v: %d %q %q", tc.args, code, out, err)
		}
	}
	code, out, err := runForTest(t, []string{"queue", "--json"}, "")
	var episodes []struct{ Title string }
	if code != 0 || err != "" || json.Unmarshal([]byte(out), &episodes) != nil ||
		len(episodes) != 3 || episodes[0].Title != "Design\tNotes\r\nPart 2" {
		t.Errorf("JSON: code=%d stdout=%q stderr=%q", code, out, err)
	}
	code, out, err = runForTest(t, []string{"queue", "--raw"}, "")
	if code != 0 || err != "" || out != raw+"\n" {
		t.Errorf("raw: code=%d stdout=%q stderr=%q", code, out, err)
	}
}

func TestWebQueuePlainFields(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	cli.setupWebActionFakeOsa(t, `[{"title":"Design\tNotes\r\nPart 2","href":"https://example.org/episode/a\nb"}]`)
	code, out, err := cli.runForTest(t, []string{"queue", "ls", "--plain", "--browser", "safari"}, "")
	code2, projected, diag := cli.runForTest(t, []string{"queue", "ls", "--browser", "safari", "--columns", "href,position", "--header"}, "")
	if code2 != 0 || diag != "" || projected != "href\tposition\nhttps://example.org/episode/a b\t1\n" {
		t.Errorf("%d %q %q", code2, projected, diag)
	}
	const want = "1\tDesign Notes Part 2\thttps://example.org/episode/a b\n"
	if code != 0 || out != want || err != "" {
		t.Fatalf("code=%d stdout=%q stderr=%q, want %q", code, out, err, want)
	}
}

func TestPlainColumnValidation(t *testing.T) {
	code, out, diag := runForTest(t, []string{"queue", "--columns=uuid", "--json"}, "")
	if code != 2 || out != "" || !strings.Contains(diag, "--jsonl") {
		t.Errorf("missing column mode advice: %d %q %q", code, out, diag)
	}
	for _, args := range [][]string{
		{"queue", "--jsonl", "--raw"}, {"queue", "--jsonl", "--count"}, {"queue", "--jsonl", "--header"}, {"queue", "ls", "--jsonl", "--plain"}, {"queue", "--header", "--raw"}, {"queue", "--columns=uuid", "--count"}, {"queue", "--columns="}, {"queue", "--columns=title, title"},
		{"queue", "ls", "--columns=uuid"}, {"queue", "ls", "--json", "--header"},
		{"har", "hosts", "--columns=method", "absent.har"}, {"har", "graphql", "--columns=path,", "absent.har"}, {"har", "summarize", "--header", "--json", "absent.har"},
	} {
		code, out, diag := runForTest(t, args, "")
		if code != 2 || out != "" || diag == "" {
			t.Errorf("%v: %d %q %q", args, code, out, diag)
		}
	}
}

func TestSelectedQueueIDsTrimPadding(t *testing.T) {
	queueFixture(t, `{"episodes":[{"uuid":" `+firstID+`\t","title":"sample","podcast":"\n example-id "}]}`, func(http.ResponseWriter, *http.Request) { t.Error("unexpected podcast lookup") })
	code, out, diag := runForTest(t, []string{"queue", "--columns=uuid,podcast"}, "")
	if code != 0 || out != firstID+"\texample-id\n" || diag != "" {
		t.Fatalf("%d %q %q", code, out, diag)
	}
}

func TestSelectedQueueColumnsRejectFallback(t *testing.T) {
	queueFixture(t, "not JSON", func(http.ResponseWriter, *http.Request) { t.Error("unexpected podcast lookup") })
	for _, flag := range [][]string{{"--plain", "--header"}, {"--plain", "--columns=uuid"}, {"--jsonl"}} {
		code, out, diag := runForTest(t, append([]string{"queue"}, flag...), "")
		if code != 1 || out != "" || diag == "" {
			t.Errorf("%s: %d %q %q", flag, code, out, diag)
		}
	}
}

func TestQueueContextColumns(t *testing.T) {
	queueFixture(t, `{"episodes":[
 {"uuid":"`+continueA+`","title":"First","podcast":"ABC","playedUpTo":8},
 {"uuid":"`+continueB+`","title":"Second","podcast":" abc ","url":"private"},
 {"uuid":"`+continueA+`","title":"Third","podcast":"abc","playedUpTo":8},
 {"uuid":"`+firstID+`","title":"Last","playedUpTo":1,"playedTo":2}
 ]}`, func(http.ResponseWriter, *http.Request) { t.Error("unexpected show lookup") })
	columns := "position,progress,saved_seconds,has_audio,occurrences,is_repeat,first_position,last_position,show_entries"
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--search", "Third"}, "3\tin_progress\t8\tfalse\t2\ttrue\t1\t3\t3\n"},
		{[]string{"--unplayed"}, "2\tunplayed\t\ttrue\t1\tfalse\t2\t2\t3\n"},
		{[]string{"--offset", "3"}, "4\tconflict\t\tfalse\t1\tfalse\t4\t4\t\n"},
		{[]string{"--limit", "1"}, "1\tin_progress\t8\tfalse\t2\tfalse\t1\t3\t3\n"},
	} {
		code, out, diag := runForTest(t, append([]string{"queue", "--columns", columns}, tc.args...), "")
		if code != 0 || diag != "" || out != tc.want {
			t.Error(tc.args, code, out, diag)
		}
	}
	code, out, diag := runForTest(t, []string{"queue", "--jsonl", "--offset", "3", "--columns", "progress,saved_seconds,show_entries,is_repeat"}, "")
	if code != 0 || diag != "" || out != `{"is_repeat":false,"progress":"conflict","saved_seconds":null,"show_entries":null}`+"\n" {
		t.Error(code, out, diag)
	}
}
