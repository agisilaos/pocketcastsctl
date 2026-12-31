package main

import (
	"encoding/json"
	"os/exec"
	"strings"
	"testing"
)

func TestReportFixtureRow(t *testing.T) {
	const args = "cmd.queue --jsonl key.title key.saved_seconds key.has_audio"
	if got := reportProgram(t, "--fixture "+args); got != `{"has_audio":false,"saved_seconds":1,"title":"example-title"}`+"\n" {
		t.Fatal(got)
	}
	var cases []invalidFixture
	if err := json.Unmarshal([]byte(reportProgram(t, "--invalid-fixtures "+args)), &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) != 3 || cases[1].Issue.Actual != "string" || cases[1].Issue.Path[0] != "saved_seconds" {
		t.Fatal(cases)
	}
}

func TestReportFixtureDiagnostics(t *testing.T) {
	jq, err := exec.LookPath("jq")
	if err != nil {
		t.Skip(err)
	}
	for _, args := range []string{"cmd.doctor", "cmd.setup", "cmd.queue", "cmd.help --json-fields", "cmd.now", "cmd.queue.shows --jsonl key.total"} {
		filter := reportProgram(t, "--jq-errors "+args)
		input := reportProgram(t, "--fixture "+args)
		cases := reportProgram(t, "--invalid-fixtures "+args)
		cmd := exec.Command(jq, "-se", `def check: `+filter+`;
    (.[0] | check == []) and (.[1] | length > 0 and all(.[]; (.input | check) == [.issue]))`)
		cmd.Stdin = strings.NewReader(input + cases)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Errorf("%s: %v %s", args, err, out)
		}
	}
}
