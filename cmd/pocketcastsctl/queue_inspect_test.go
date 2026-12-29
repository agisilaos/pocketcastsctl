package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"pocketcastsctl/internal/config"
)

func TestQueueInspect(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv(config.EnvConfigPath, "broken")
	const data = `[
 {"uuid":"PRIVATE","title":"Private News","url":"https://private.invalid/a.MP3?q=PRIVATE","podcast":"A","published":"2024-01-02T00:30:00+01:00"},
 {"uuid":"12345678-0000-0000-0000-000000000001","title":"private\tnews","url":"https://private.invalid/a.MP3?q=PRIVATE","podcast":"a","published":"2024-01-01T23:30:00Z"},
 {"uuid":"PRIVATE","title":"Another","url":"","podcast":"B","published":"invalid"},
 {"uuid":" private ","title":"Another","url":"","podcast":"a","published":"2024-01-03"},
 {"uuid":"c","title":"Last","url":"%zz","podcast":"","published":"2024-01-02"}
 ]`
	for name, text := range map[string]string{"broken": "{", "saved": data} {
		if err := os.WriteFile(name, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	run := func(query, input string, want int) string {
		t.Helper()
		code, out, diag := runForTest(t, strings.Fields("queue inspect "+query), input)
		if code != want || strings.Contains(strings.ToLower(out+diag), "private") || (want == 0 && diag != "") || (want != 0 && out != "") {
			t.Fatalf("%s: %d %q %q", query, code, out, diag)
		}
		return out
	}
	var report inspectionReport
	if err := json.Unmarshal([]byte(run("saved --json --samples 1", "", 0)), &report); err != nil {
		t.Fatal(err)
	}
	if report.Total != 5 || report.Matched != 5 || len(report.Rows) != 71 {
		t.Fatal(report)
	}
	rows := map[string]inspectionRow{}
	for _, row := range report.Rows {
		if _, ok := rows[row.Metric]; ok || row.Description == "" || row.Percent == nil || *row.Percent != float64(row.Count*20) || len(row.Positions) != min(1, row.Count) {
			t.Error(row)
		}
		rows[row.Metric] = row
	}
	for metric, count := range map[string]int{"numeric_prefix": 1, "cross_show_title": 2, "single_copy": 2, "middle_copy": 1, "adjacent_copy": 1, "separated_copy": 1, "show_run_start": 1, "show_run_end": 1, "returning_show": 1, "missing_show": 1, "title_variants": 3, "show_variants": 3, "date_variants": 3, "audio_variants": 3, "shared_show_title": 2, "shared_audio": 2, "title_tab": 1, "same_instant": 1, "utc_day_shift": 1, "date_only": 2, "older_day": 1, "newer_day": 0, "audio_missing": 2, "unparseable_url": 1, "mp3": 2} {
		if r, ok := rows[metric]; !ok || r.Count != count {
			t.Error(metric, r)
		}
	}
	if r := rows["repeated_id"]; *r.First != 1 || *r.Last != 4 || r.Positions[0] != 1 {
		t.Error(r)
	}
	if got := run("--stdin --show-id A --metric returning_show --samples 2 --columns count,percent,positions --header", data, 0); got != "count\tpercent\tpositions\n1\t33.333333\t[4]\n" {
		t.Fatal(got)
	}
	if got := run("--stdin --metric date_missing --columns first,last,percent,positions --jsonl", "[]", 0); got != "{\"first\":null,\"last\":null,\"percent\":null,\"positions\":[]}\n" {
		t.Fatal(got)
	}
	if got := run("saved --area consistency --min-count 3 --top 2 --columns metric", "", 0); got != "title_variants\naudio_variants\n" {
		t.Fatal(got)
	}
	run("saved", "", 0)
	run("--stdin --header", "null", 1)
	run("PRIVATE", "", 1)
	for _, bad := range []string{"", "saved --stdin", "saved --json --header", "saved --json --plain", "saved --area title --metric mp3", "saved --min-count -1", "saved --samples -1", "saved --top -1", "saved --metric unknown"} {
		run(bad, "", 2)
	}
}
