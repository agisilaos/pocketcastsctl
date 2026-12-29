package main

import (
	"encoding/json"
	"os"
	"pocketcastsctl/internal/config"
	"strings"
	"testing"
)

func TestQueueCompare(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv(config.EnvConfigPath, "broken")
	write := func(path, s string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(s), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("broken", "{")
	const a = `{"uuid":"PRIVATE-a","title":"PRIVATE","url":"PRIVATE","podcast":"PRIVATE-show","published":"bad"}`
	const b = `{"uuid":"b","title":"","url":"","podcast":"","published":""}`
	const edited = `{"uuid":" private-A ","title":"","url":"","podcast":"new","published":"2020-01-02"}`
	const x = `{"uuid":"x","title":"","url":"","podcast":"","published":""}`
	array := func(items ...string) string { return "[" + strings.Join(items, ",") + "]" }
	before := array(a, b, a)
	after := array(x, b, edited, b)
	write("before", before)
	write("after", after)
	run := func(query, input string, want int) string {
		t.Helper()
		code, out, diag := runForTest(t, strings.Fields("queue compare "+query), input)
		if code != want || strings.Contains(strings.ToLower(out+diag), "private") || (want == 0 && diag != "") || (want != 0 && out != "") {
			t.Fatalf("%s: %d %q %q", query, code, out, diag)
		}
		return out
	}
	const args = "after --baseline before "
	var got queueComparison
	if err := json.Unmarshal([]byte(run(args+"--json", "", 0)), &got); err != nil {
		t.Fatal(err)
	}
	if got.BeforeTotal != 3 || got.AfterTotal != 4 || got.Retained != 2 || got.RankChanged != 2 || got.Added != 2 || got.Removed != 1 || got.AddedRepeats != 1 || got.RemovedRepeats != 1 || got.NewEpisodes != 1 || got.LostEpisodes != 0 || got.NewShows != 1 || got.LostShows != 1 || got.MetadataChanged != 1 || got.Matched != 5 || len(got.Rows) != 5 {
		t.Fatal(got)
	}
	if r := got.Rows[2]; *r.Shift != 2 || *r.RankShift != 1 || strings.Join(r.Changes, ",") != "title,audio-url,show,published" {
		t.Fatal(r)
	}
	if out := run(args+"--kind added --limit 1 --columns old_audio,new_has_time,shift,changes --jsonl", "", 0); out != "{\"changes\":[],\"new_has_time\":false,\"old_audio\":null,\"shift\":null}\n" {
		t.Fatal(out)
	}
	if out := run(args+"--kind date-fixed --show-id private-SHOW --columns old_position,new_position --header", "", 0); out != "old_position\tnew_position\n1\t3\n" {
		t.Fatal(out)
	}
	if out := run(args+"--sort-by baseline --offset 2 --limit 2 --columns state,copy", "", 0); out != "removed\t2\nadded\t1\n" {
		t.Fatal(out)
	}
	if out := run("--baseline before --stdin --kind displaced --columns shift,rank_shift", array(x, a, b, a), 0); out != strings.Repeat("1\t0\n", 3) {
		t.Fatal(out)
	}
	if out := run("--baseline before --stdin --kind removed --columns old_position", "[]", 0); out != "1\n2\n3\n" {
		t.Fatal(out)
	}
	run(args, "", 0)
	if out := run("--baseline before --stdin --kind date-fixed --columns old_has_time,new_has_time", array(strings.Replace(edited, "2020-01-02", "2020-01-02T00:00:00Z", 1)), 0); out != "false\ttrue\n" {
		t.Fatal(out)
	}
	for _, input := range []string{strings.Replace(array(a), `"uuid":`, `"uuid":"other","UUID":`, 1), strings.Replace(array(a), `"url":`, `"url":"other","url":`, 1), "null", "[{}]", "[null]", "[] []", "{}", "[1]", strings.Replace(array(a), "PRIVATE-a", " ", 1), strings.Replace(array(a), `"title":"PRIVATE"`, `"title":null`, 1)} {
		run("--baseline before --stdin --header", input, 1)
	}
	run("--baseline PRIVATE after", "", 1)
	for _, bad := range []string{"after", args + "--kind bad", args + "--limit -1", args + "--min-shift -1", args + "--stdin", args + "--header --json", args + "--plain --jsonl"} {
		run(bad, "", 2)
	}
	for file, want := range map[string]string{"before": before, "after": after} {
		if data, err := os.ReadFile(file); err != nil || string(data) != want {
			t.Fatal(file, err)
		}
	}
}
