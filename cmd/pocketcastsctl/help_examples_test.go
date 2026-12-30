package main

import (
	"net/http"
	"strings"
	"testing"
)

func TestExampleSelectors(t *testing.T) {
	for _, tc := range []struct{ query, want, exclude string }{
		{"--examples CMD.Queue column.id", "position,id,uuid", "queue shows"},
		{"--examples cmd.queue column.total", "No examples matched", "queue shows"},
		{"--examples cmd.queue.shows column.total column.unplayed", "conflicting_progress", "queue stats"},
		{"--examples cmd.queue column.uuid --header", "position,id,uuid", "--jsonl"},
		{"--examples cmd.doctor.explain timeout", "doctor.auth.network.timeout", "doctor.auth.invalid"},
		{"--json-examples column.i", "[]", "task"},
		{"--json-examples cmd.help column.position", "[]", "task"},
		{"--json-examples cmd.queue column.id", `"position,id,uuid"`, `"position,uuid"`},
	} {
		code, out, diag := runForTest(t, strings.Fields("help "+tc.query), "")
		if code != 0 || diag != "" || !strings.Contains(out, tc.want) || strings.Contains(out, tc.exclude) {
			t.Errorf("%s: %d %q %q", tc.query, code, out, diag)
		}
	}
}

func TestReadOnlyExamples(t *testing.T) {
	queueFixture(t, `{"episodes":[{"uuid":"`+continueA+`","title":"Science interview","published":"2026-02-01","playedUpTo":8}]}`, func(http.ResponseWriter, *http.Request) { t.Error("unexpected lookup") })
	seen := map[string]bool{}
	for _, ex := range helpExamples {
		if seen[ex.args] {
			t.Error("duplicate example", ex.args)
		}
		seen[ex.args] = true
		args := strings.Fields(ex.args)
		switch args[0] {
		case "queue":
			if len(args) < 2 || (!strings.HasPrefix(args[1], "--") && args[1] != "stats" && args[1] != "shows") {
				continue
			}
		case "doctor":
			if len(args) < 2 || args[1] != "explain" {
				continue
			}
		case "help", "alias", "completion":
		default:
			continue
		}
		code, out, diag := runForTest(t, args, "")
		if code != 0 || diag != "" || strings.HasPrefix(out, "No ") || out == "[]\n" && args[0] == "help" {
			t.Errorf("%s: %d %q %q", ex.args, code, out, diag)
		}
	}
}
