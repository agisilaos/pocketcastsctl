package main

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"unicode"

	"pocketcastsctl/internal/pocketcasts"
)

func TestRecentQueueOrder(t *testing.T) {
	rows := queueOccurrences([]pocketcasts.UpNextEpisode{
		{Published: "invalid"},
		{Published: "2026-03-01T10:00:00+02:00"},
		{Published: " 2026-03-01T08:00:00Z "},
		{},
		{Published: "2026-03-01T08:00:00.001Z"},
		{Published: "0001-01-01T00:00:00Z"},
	})
	before := slices.Clone(rows)
	got := sortQueueOccurrencesByPublishedRecent(rows)
	for i, index := range []int{4, 1, 2, 5, 0, 3} {
		if got[i] != before[index] {
			t.Errorf("row %d: got %+v, want original index %d", i, got[i], index)
		}
	}
	if !slices.Equal(rows, before) {
		t.Error("sorting reordered the source queue")
	}
}

func TestPickerFiltersKeepOriginalPositions(t *testing.T) {
	rows := queueOccurrences([]pocketcasts.UpNextEpisode{
		{UUID: "a", Title: "Other", Published: "2026-03-04T00:00:00Z"},
		{UUID: "b", Title: "News", Published: "2026-03-03T00:00:00Z"},
		{UUID: "c", Title: "News", Published: "2026-03-01T00:00:00Z"},
		{UUID: " D ", Title: "News", Published: "2026-03-02T00:00:00Z"},
		{UUID: "d", Title: "News", Published: "2026-03-02T00:00:00Z"},
	})
	progress := map[string]pocketcasts.EpisodeProgress{
		"a": {State: pocketcasts.ProgressSaved}, "b": {State: pocketcasts.ProgressConflict},
		"c": {State: pocketcasts.ProgressSaved}, "d": {State: pocketcasts.ProgressSaved},
	}
	got := applyQueueOccurrenceFilters(rows, progress, pickerFilters{search: " news ", recent: true, inProgress: true, limit: 2})
	if !slices.Equal(got, rows[3:]) {
		t.Fatalf("filtered duplicate positions: %+v", got)
	}
}

func TestQueueColumnCells(t *testing.T) {
	for _, tc := range []struct {
		title string
		width int
		want  string
	}{
		{"no space", 0, ""}, {"ab", 1, "…"}, {"界界", 4, "界界"}, {"界界", 3, "界…"},
		{"界界", 2, "… "}, {"e\u0301cho", 2, "e\u0301…"}, {"👩‍💻abc", 3, "👩‍💻…"}, {"🇬🇷", 3, "🇬🇷 "},
	} {
		if got := queueColumn(tc.title, tc.width); got != tc.want {
			t.Errorf("%q at %d cells: got %q want %q", tc.title, tc.width, got, tc.want)
		}
	}
}

func BenchmarkRecentQueue(b *testing.B) {
	rows := make([]queueOccurrence, 500)
	for i := range rows {
		rows[i].Episode.Published = fmt.Sprintf("2026-03-%02dT12:00:00Z", 1+(i*17)%28)
		if i%10 == 0 {
			rows[i].Episode.Published = ""
		}
	}
	b.ReportAllocs()
	for b.Loop() {
		sortQueueOccurrencesByPublishedRecent(rows)
	}
}

func BenchmarkQueueColumn(b *testing.B) {
	for _, s := range []string{"Short title", strings.Repeat("Long show 👩‍💻 ", 50)} {
		b.Run(s[:5], func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				queueColumn(s, 24)
			}
		})
	}
}

func FuzzDisplayFields(f *testing.F) {
	for _, s := range []string{"", "  plain title ", "a\n\nb  c\t", "ειδήσεις\u00a0β", "a\x00\x02b", " \xff \n"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		for _, sep := range []func(rune) bool{unicode.IsSpace, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }, func(r rune) bool { return r == '\n' || r == '\r' || r == '\t' }} {
			if got, want := collapseFields(s, sep), strings.Join(strings.FieldsFunc(s, sep), " "); got != want {
				t.Fatalf("%q: got %q want %q", s, got, want)
			}
		}
	})
}
