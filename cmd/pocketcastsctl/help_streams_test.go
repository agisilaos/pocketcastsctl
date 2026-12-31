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

func TestReportProjection(t *testing.T) {
	jq, err := exec.LookPath("jq")
	if err != nil {
		t.Skip(err)
	}
	version, err := exec.Command(jq, "--version").Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ args, input, pick, mask string }{
		{"cmd.queue --jsonl key.title key.saved_seconds key.has_audio", `{"title":"private","saved_seconds":null,"has_audio":true,"other":"private"}`, `{"has_audio":true,"saved_seconds":null,"title":"private"}`, `{"has_audio":false,"saved_seconds":null,"title":""}`},
		{"cmd.help --json-examples", `[{"task":"private","args":["private",{"private":1}],"other":true}]`, `[{"args":["private",{"private":1}],"task":"private"}]`, `[{"args":["",""],"task":""}]`},
		{"cmd.now --offline", `{"status":"stopped","other":"private"}`, `{"status":"stopped"}`, `{"status":""}`},
		{"cmd.queue", "[]", "[]", "[]"},
		{"cmd.queue --jsonl key.position", `{"position":"private"}`, "", ""},
		{"cmd.queue", `[{}]`, "", ""},
		{"cmd.queue --jsonl key.title", `{"title":3}
{"title":"later"}`, "", ""},
	} {
		// jq 1.6 can resume at the next input after halt_error.
		if strings.Contains(tc.input, "\n") && strings.HasPrefix(string(version), "jq-1.6") {
			continue
		}
		for mode, want := range map[string]string{"--jq-pick": tc.pick, "--jq-mask": tc.mask} {
			filter := reportProgram(t, mode+" "+tc.args)
			cmd := exec.Command(jq, "-cS", filter)
			cmd.Stdin = strings.NewReader(tc.input)
			out, err := cmd.Output()
			if want == "" && (cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != 5) {
				t.Errorf("%s %s: expected exit 5, got %v", mode, tc.args, err)
			}
			if (err != nil) != (want == "") || strings.TrimSpace(string(out)) != want {
				t.Errorf("%s %s: %v got %s want %s", mode, tc.args, err, out, want)
			}
		}
	}
}
