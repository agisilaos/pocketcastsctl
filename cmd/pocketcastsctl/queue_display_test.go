package main

import (
	"slices"
	"strings"
	"testing"
	"unicode"

	"pocketcastsctl/internal/pocketcasts"
)

func TestPickerFiltersKeepOriginalPositions(t *testing.T) {
	eps := []pocketcasts.UpNextEpisode{
		{UUID: "a", Title: "Other", Published: "2026-03-04T00:00:00Z"},
		{UUID: "b", Title: "News", Published: "2026-03-03T00:00:00Z"},
		{UUID: "c", Title: "News", Published: "2026-03-01T00:00:00Z"},
		{UUID: " D ", Title: "News", Published: "2026-03-02T00:00:00Z"},
		{UUID: "d", Title: "News", Published: "2026-03-02T00:00:00Z"},
	}
	got := pickerCandidates(pocketcasts.UpNextSnapshot{Episodes: eps}, " news ")
	if !slices.Equal(got, playbackOccurrences(eps)[1:]) {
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

func TestHiddenQueuePrefixCollision(t *testing.T) {
	rows := queueOccurrences([]pocketcasts.UpNextEpisode{
		{UUID: " ABCDEFGH-a "}, {UUID: "abcdefgh-A"}, {UUID: "unrelated"},
	})
	eps := []pocketcasts.UpNextEpisode{rows[0].Episode, rows[1].Episode, rows[2].Episode}
	if ids := displayedPrefixes(eps, []int{1}, true); len(ids) != 1 || ids["abcdefgh"].ambiguous {
		t.Fatalf("unexpected terminal collision: %v", ids)
	}
	if ids := displayedPrefixes(eps, []int{1}, false); len(ids) != 1 || !ids["abcdefgh"].ambiguous {
		t.Fatalf("missing wire collision: %v", ids)
	}
	eps[0].UUID = "abcdefgh-B"
	if ids := displayedPrefixes(eps, []int{1}, true); !ids["abcdefgh"].ambiguous {
		t.Fatalf("missed hidden collision: %v", ids)
	}
}

func TestNoninteractiveTitleOverflow(t *testing.T) {
	rows := make([]queueOccurrence, 100)
	for i := range rows {
		rows[i].QueueIndex = 2 * i
		rows[i].Episode.Title = "weekly show"
	}
	for _, query := range []string{"weekly", "weekly show"} {
		_, prompted, err := (commandHost{}).selectPlayback(rows, rows, "title:"+query, true)
		if prompted || err == nil || !strings.Contains(err.Error(), "1, 3, 5, 7, 9, 11, 13, 15, ...") {
			t.Fatalf("query %q: %v", query, err)
		}
	}
}

func BenchmarkFilteredPick(b *testing.B) {
	snapshot := pocketcasts.UpNextSnapshot{Episodes: make([]pocketcasts.UpNextEpisode, 5000)}
	for i := range snapshot.Episodes {
		snapshot.Episodes[i].Title = "Other"
	}
	snapshot.Episodes[4].Title = "News"
	filters := "News"
	b.ReportAllocs()
	for b.Loop() {
		got := pickerCandidates(snapshot, filters)
		if len(got) != 1 || got[0].QueueIndex != 4 {
			b.Fatal(got)
		}
	}
}

func TestTitleMatchRuns(t *testing.T) {
	rows := queueOccurrences([]pocketcasts.UpNextEpisode{{Title: "no"}, {Title: "yes"}, {Title: "yes"}, {Title: "no"}, {Title: "yes"}, {Title: "yes"}})
	original := slices.Clone(rows)
	for _, limit := range []int{-1, 0, 1, 2, 3, 4, 10} {
		got := titleMatches(rows, "yes", limit)
		want := []queueOccurrence{original[1], original[2], original[4], original[5]}
		if !slices.Equal(got, want[:limitedCount(len(want), limit)]) || !slices.Equal(rows, original) {
			t.Fatalf("limit %d: %v", limit, got)
		}
	}
}
