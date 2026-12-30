package main

import (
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
	old, err := readQueueExport("before", nil)
	if err != nil {
		t.Fatal(err)
	}
	current, err := readQueueExport("after", nil)
	if err != nil {
		t.Fatal(err)
	}
	got := compareExports(old, current, comparisonFilter{kind: "all", sortBy: "current"})
	if got.BeforeTotal != 3 || got.AfterTotal != 4 || got.Retained != 2 || got.RankChanged != 2 || got.Added != 2 || got.Removed != 1 || got.AddedRepeats != 1 || got.RemovedRepeats != 1 || got.NewEpisodes != 1 || got.LostEpisodes != 0 || got.NewShows != 1 || got.LostShows != 1 || got.MetadataChanged != 1 || got.Matched != 5 || len(got.Rows) != 5 {
		t.Fatal(got)
	}
	if r := got.Rows[2]; *r.Shift != 2 || *r.RankShift != 1 || strings.Join(r.Changes, ",") != "title,audio-url,show,published" {
		t.Fatal(r)
	}
}
