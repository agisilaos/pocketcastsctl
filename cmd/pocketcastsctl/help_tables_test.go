package main

import (
	"os/exec"
	"strings"
	"testing"
)

func reportProgram(t *testing.T, query string) string {
	t.Helper()
	code, out, diag := runForTest(t, append([]string{"help"}, strings.Fields(query)...), "")
	if code != 0 || out == "" || diag != "" {
		t.Fatalf("%s: %d %q %q", query, code, out, diag)
	}
	return out
}

func TestReportJQRows(t *testing.T) {
	jq, err := exec.LookPath("jq")
	if err != nil {
		t.Skip("jq unavailable")
	}
	for _, tc := range []struct{ args, input, selectFields, want string }{
		{"cmd.queue --jsonl key.saved_seconds key.has_audio", `{"has_audio":false,"extra":"x"}`, ".", `{"saved_seconds":null,"has_audio":false}`},
		{"cmd.doctor", `{"checks":[{"id":"a"},{"id":"b","hint":"yes"}]}`, `[.["checks.count"],.["checks[].hint"]]`, `[2,[null,"yes"]]`},
		{"cmd.now", `{"queue":{"total":0},"meta":{"extra":"hidden"}}`, `[.["queue.total"],.["meta.count"],.["local.title"]]`, "[0,1,null]"},
		{"cmd.queue", `[{"title":"B"},{"title":"A"}]`, ".title", "\"B\"\n\"A\""},
		{"cmd.queue", "[]", ".", ""},
	} {
		filter := reportProgram(t, "--jq-rows "+tc.args)
		cmd := exec.Command(jq, "-c", "("+filter+") | "+tc.selectFields)
		cmd.Stdin = strings.NewReader(tc.input)
		out, err := cmd.CombinedOutput()
		if err != nil || strings.TrimSpace(string(out)) != tc.want {
			t.Errorf("%s: %v %s", tc.args, err, out)
		}
	}
}

func TestReportSQLite(t *testing.T) {
	sqlite, err := exec.LookPath("sqlite3")
	if err != nil {
		t.Skip("sqlite3 unavailable")
	}
	run := func(query string) ([]byte, error) {
		return exec.Command(sqlite, "-batch", "-init", "/dev/null", ":memory:", query).CombinedOutput()
	}
	if _, err := run("SELECT json_extract('{}', '$.x')"); err != nil {
		t.Skip("SQLite JSON functions unavailable")
	}
	for _, tc := range []struct{ args, input, selectFields, want string }{
		{"cmd.queue --jsonl key.has_audio key.position", `{"position":1,"has_audio":false}`, "*", "0|1"},
		{"cmd.doctor", `{}`, `"checks.count" IS NULL, "checks[].hint" IS NULL`, "1|1"},
		{"cmd.doctor", `{"checks":null}`, `"checks.count" IS NULL, "checks[].hint" IS NULL`, "1|1"},
		{"cmd.doctor", `{"checks":[]}`, `"checks.count", "checks[].hint"`, "0|[]"},
		{"cmd.doctor", `{"checks":[{},{"hint":"second"}]}`, `"checks.count","checks[].hint"`, `2|[null,"second"]`},
		{"cmd.queue", `[{"title":"B"},{"title":"A"}]`, "title", "B\nA"},
		{"cmd.now", `{"queue":{"total":0},"meta":{}}`, `"queue.total","meta.count"`, "0|0"},
	} {
		query := reportProgram(t, "--sqlite "+tc.args)
		if !strings.HasPrefix(query, "SELECT") || !strings.Contains(query, ":report") {
			t.Fatal(query)
		}
		// Substitute only these fixed fixtures. Clients bind :report as text.
		query = strings.ReplaceAll(query, ":report", "'"+tc.input+"'")
		out, err := run("SELECT " + tc.selectFields + " FROM (" + strings.TrimSuffix(query, ";\n") + ")")
		if err != nil || strings.TrimSpace(string(out)) != tc.want {
			t.Errorf("%s: %v %s", tc.args, err, out)
		}
	}
}
