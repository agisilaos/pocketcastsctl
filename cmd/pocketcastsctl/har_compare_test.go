package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"pocketcastsctl/internal/config"
	"pocketcastsctl/internal/har"
)

func TestHARCompare(t *testing.T) {
	t.Chdir(t.TempDir())
	write := func(name, input string) {
		t.Helper()
		if err := os.WriteFile(name, []byte(input), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("broken", "{")
	t.Setenv(config.EnvConfigPath, "broken")
	const get = `{"request":{"url":"https://private.invalid/a","method":"GET"}}`
	const post = `{"request":{"url":"https://private.invalid/a","method":"POST"}}`
	wrap := func(entries ...string) string { return `{"log":{"entries":[` + strings.Join(entries, ",") + `]}}` }
	write("before", wrap(get, post))
	write("after", wrap(get, get, get, "{}"))
	run := func(query, input string, want int) string {
		t.Helper()
		code, out, diag := runForTest(t, strings.Fields("har compare "+query), input)
		if code != want || strings.Contains(out+diag, "private") || (want == 0 && diag != "") || (want != 0 && out != "") {
			t.Fatalf("%s: %d %q %q", query, code, out, diag)
		}
		return out
	}
	const args = "after --baseline before --section method "
	if got := run(args+"--change changed --header --columns metric,before,after,delta,points", "", 0); got != "metric\tbefore\tafter\tdelta\tpoints\nget\t1\t3\t2\t50\npost\t1\t0\t-1\t-50\n" {
		t.Fatal(got)
	}
	if got := run(args+"--change disappeared --min-count 1 --columns metric", "", 0); got != "post\n" {
		t.Fatal(got)
	}
	if got := run(args+"--order decrease --top 1 --columns metric", "", 0); got != "post\n" {
		t.Fatal(got)
	}
	if got := run(args+"--min-delta 2 --columns metric", "", 0); got != "get\n" {
		t.Fatal(got)
	}
	if got := run("--baseline before --stdin --section method --change decreased --columns metric,points --jsonl", wrap(), 0); got != "{\"metric\":\"get\",\"points\":null}\n{\"metric\":\"post\",\"points\":null}\n" {
		t.Fatal(got)
	}
	var report har.Comparison
	if err := json.Unmarshal([]byte(run("after --baseline before --host private.invalid --json", "", 0)), &report); err != nil {
		t.Fatal(err)
	}
	if report.BeforeTotal != 2 || report.BeforeMatched != 2 || report.AfterTotal != 4 || report.AfterMatched != 3 || len(report.Rows) != 60 {
		t.Fatal(report)
	}
	seen := map[string]bool{}
	for _, r := range report.Rows {
		if seen[r.Metric] || r.Check == "" || r.Points == nil || r.Description == "" {
			t.Error(r)
		}
		seen[r.Metric] = true
	}
	if got := run(args+"--method GET --change changed", "", 0); !strings.Contains(got, "1/2 → 3/4") || !strings.Contains(got, "Range counts") {
		t.Fatal(got)
	}
	for _, query := range []string{"after", args + "--min-delta -1", args + "--change none", args + "--order invalid", args + "--stdin", args + "--json --header"} {
		run(query, "", 2)
	}
	for _, bad := range []string{"{}", `{"log":{"entries":null}}`, wrap() + "{}", "private"} {
		run("--baseline before --stdin --header", bad, 1)
	}
	run("--baseline private.har after --header", "", 1)
}
