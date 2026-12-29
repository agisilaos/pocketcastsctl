package main

import (
	"encoding/json"
	"strings"
	"testing"

	"pocketcastsctl/internal/har"
)

func TestHARTimeline(t *testing.T) {
	const raw = `{"log":{"entries":[
 {"startedDateTime":"2026-01-02T10:01:00Z","request":{"method":"POST","url":"https://private.invalid/a"},"response":{"status":429}},
 {"startedDateTime":"2026-01-02T12:00:00+02:00","time":0,"request":{"method":"get","url":"https://private.invalid/a?private"},"response":{"status":206}},
 {"startedDateTime":"2026-01-02T10:00:00.999999999Z","time":40,"request":{"method":"HEAD","url":"https://other.invalid/a"},"response":{"status":503}},
 {"startedDateTime":"2026-01-02T10:02:00Z","time":20,"request":{"url":"https://private.invalid/a"}},
 {"startedDateTime":"2026-01-02T09:59:59Z","request":{"url":"https://private.invalid/a"}},
 {"startedDateTime":"private","request":{"url":"https://private.invalid/a"}},
 {"startedDateTime":42,"request":{"url":"https://private.invalid/a"}},
 {"request":{"url":"https://private.invalid/a"}},{}
 ]}}`
	run := func(query string, want int) string {
		t.Helper()
		code, out, diag := runForTest(t, strings.Fields("har timeline --stdin "+query), raw)
		if code != want || strings.Contains(out+diag, "private") || (want == 0 && diag != "") || (want != 0 && out != "") {
			t.Fatalf("%s: %d %q %q", query, code, out, diag)
		}
		return out
	}
	const bounds = "--from 2026-01-02T10:00:00Z --until 2026-01-02T10:02:00Z "
	var result har.TimelineReport
	if err := json.Unmarshal([]byte(run(bounds+"--json", 0)), &result); err != nil {
		t.Fatal(err)
	}
	if result.Total != 9 || result.Matched != 8 || result.MissingStart != 1 || result.InvalidStart != 2 || result.Included != 3 || result.BeforeRange != 1 || result.AfterRange != 1 || result.Windows != 2 || len(result.Rows) != 2 {
		t.Fatal(result)
	}
	a, b := result.Rows[0], result.Rows[1]
	if a.Key != "2026-01-02T10:00:00Z" || a.Count != 2 || a.Zero != 1 || *a.P50 != 0 || *a.P95 != 40 || a.Requests != 2 || a.PeakSecond != 2 || a.ActiveSeconds != 1 || a.Hosts != 2 || a.Paths != 1 || a.Methods != 2 || a.Errors != 1 || a.Partial != 1 || a.Unavailable != 1 {
		t.Fatal(a)
	}
	if b.Mean != nil || b.Count != 0 || b.Missing != 1 || b.RateLimited != 1 {
		t.Fatal(b)
	}
	if got := run(bounds+"--columns requests,p95 --min-count 1 --header", 0); got != "requests\tp95\n2\t40\n" {
		t.Fatal(got)
	}
	if got := run(bounds+"--columns missing,p95 --rank missing --top 1 --jsonl", 0); got != "{\"missing\":1,\"p95\":null}\n" {
		t.Fatal(got)
	}
	if got := run("--rank p95 --columns key --top 1", 0); got != "2026-01-02T10:00:00Z\n" {
		t.Fatal(got)
	}
	if got := run("--top 1 --columns key", 0); got != "2026-01-02T09:59:00Z\n" {
		t.Fatal(got)
	}
	for _, bad := range []string{"--from 2026-01-02", "--window 0s", "--until 2026-01-02T11:00:00+24:00", "--from 2026-01-02T9:00:00Z", bounds + "--from 2026-01-02T10:02:00Z", "--measure bad", "--rank bad"} {
		run(bad, 2)
	}
	run("", 0)
}
