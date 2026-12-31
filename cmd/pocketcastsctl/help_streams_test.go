package main

import (
	"os/exec"
	"strings"
	"testing"
)

func TestReportStreams(t *testing.T) {
	jq, err := exec.LookPath("jq")
	if err != nil {
		t.Skip("jq unavailable")
	}
	for _, tc := range []struct {
		query, input, want string
	}{
		{"--jq-diff cmd.doctor", `{"checks":[{"id":"private","hint":"private"}]} {"checks":[{"id":"private","status":false},{}]}`, `[{"change":"removed","path":["checks",0,"hint"]},{"change":"added","path":["checks",0,"status"]},{"change":"added","path":["checks",1]}]`},
		{"--jq-diff cmd.queue", `[{"uuid":"private","extra":3},{}] [{"uuid":"other"}]`, `[{"change":"changed","path":[0,"uuid"]},{"change":"removed","path":[1]}]`},
		{"--jq-diff cmd.queue --jsonl key.saved_seconds", `{"saved_seconds":null} {"saved_seconds":0}`, `[{"change":"changed","path":["saved_seconds"]}]`},
		{"--jq-diff cmd.now", `{"meta":{"private":1}} {"meta":{"private":2}}`, `[{"change":"changed","path":["meta"]}]`},
		{"--jq-diff cmd.now", `{"extra":"private"} {}`, "[]"},
		{"--jq-diff cmd.queue", "null false", `[{"change":"changed","path":[]}]`},
		{"--jq-profile cmd.queue --jsonl key.saved_seconds", `{} {"saved_seconds":null} {"saved_seconds":42} {"saved_seconds":false}`, `{".":{"object":4},".saved_seconds":{"boolean":1,"missing":1,"null":1,"number":1}}`},
		{"--jq-profile cmd.queue", `[] [{"title":"private"},null]`, `{".":{"array":2},".[]":{"null":1,"object":1},".[].podcast":{"missing":1},".[].published":{"missing":1},".[].title":{"string":1},".[].url":{"missing":1},".[].uuid":{"missing":1}}`},
		{"--jq-profile cmd.now", "", "{}"},
		{"--jq-diff cmd.now", "", ""},
		{"--jq-diff cmd.now", "{}", ""},
		{"--jq-diff cmd.now", "{} {} {}", ""},
		{"--jq-profile cmd.now", "{} {", ""},
	} {
		code, filter, diag := runForTest(t, append([]string{"help"}, strings.Fields(tc.query)...), "")
		if code != 0 || diag != "" {
			t.Fatal(tc.query, code, diag)
		}
		cmd := exec.Command(jq, "-ncS", filter)
		cmd.Stdin = strings.NewReader(tc.input)
		out, err := cmd.Output()
		if (err != nil) != (tc.want == "") || strings.TrimSpace(string(out)) != tc.want {
			t.Errorf("%s input %q: %v, got %s, want %s", tc.query, tc.input, err, out, tc.want)
		}
	}
}
