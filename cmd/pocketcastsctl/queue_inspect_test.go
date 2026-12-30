package main

import (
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
	q, err := readQueueExport("", strings.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	report := inspectQueue(q, inspectionOptions{samples: 1})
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
}
