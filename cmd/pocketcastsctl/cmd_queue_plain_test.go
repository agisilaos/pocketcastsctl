package main

import (
	"encoding/json"
	"net/http"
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
	const want = "1\tDesign Notes Part 2\thttps://example.org/episode/a b\n"
	if code != 0 || out != want || err != "" {
		t.Fatalf("code=%d stdout=%q stderr=%q, want %q", code, out, err, want)
	}
}
