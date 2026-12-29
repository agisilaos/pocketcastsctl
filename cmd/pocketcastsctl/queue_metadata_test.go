package main

import (
	"net/http"
	"strings"
	"testing"
)

func TestQueueMetadataFilters(t *testing.T) {
	queueFixture(t, `{"episodes":[
 {"uuid":"`+continueA+`","title":"Alpha","published":"2025-12-31T23:00:00-02:00","url":"https://example.invalid/ep"},
 {"uuid":"`+continueB+`","title":"Beta","published":"2026-02-01"},
 {"uuid":"`+continueA+`","title":"Later","published":"bad"},
 {"uuid":"`+firstID+`","title":"Other"}
 ]}`, func(http.ResponseWriter, *http.Request) { t.Error("unexpected lookup") })
	for flags, want := range map[string]string{
		"--since 2026-01-01 --before 2026-02-01": "1\n", "--publication dated": "1\n2\n", "--publication missing": "4\n", "--publication invalid": "3\n", "--occurrence first": "1\n2\n4\n", "--occurrence last": "2\n3\n4\n", "--occurrence unique": "2\n4\n", "--occurrence duplicate": "1\n3\n", "--occurrence repeat": "3\n", "--search Later --occurrence first": "", "--audio present": "1\n", "--audio missing --offset 1 --limit 1": "3\n",
	} {
		code, out, diag := runForTest(t, strings.Fields("queue --columns position "+flags), "")
		if code != 0 || out != want || diag != "" {
			t.Errorf("%s: %d %q %q", flags, code, out, diag)
		}
	}
	code, out, diag := runForTest(t, strings.Fields("queue --columns published_day,published_hour,is_first,is_last,repeat_span,position_from_end --limit 2 --plain"), "")
	if code != 0 || out != "2026-01-01\t01\ttrue\tfalse\t2\t4\n2026-02-01\t\ttrue\ttrue\t0\t3\n" || diag != "" {
		t.Error(code, out, diag)
	}
	for _, args := range []string{"--since 2026-02-29", "--before 2026-01-01 --since 2026-01-01", "--publication missing --since 2026-01-01", "--audio missing --raw", "--occurrence other"} {
		code, out, diag := runForTest(t, strings.Fields("queue "+args), "")
		if code != 2 || out != "" || diag == "" {
			t.Error(args, code, out, diag)
		}
	}
}
