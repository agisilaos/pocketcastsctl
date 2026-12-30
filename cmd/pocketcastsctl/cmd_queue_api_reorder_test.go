package main

import (
	"io"
	"slices"
	"strings"
	"testing"

	"pocketcastsctl/internal/pocketcasts"
)

const (
	testEpisodeA = "a1111111-1111-1111-1111-111111111111"
	testEpisodeB = "b2222222-2222-2222-2222-222222222222"
)

func TestDedupeEpisodes(t *testing.T) {
	eps := []pocketcasts.UpNextEpisode{
		{UUID: "a", Title: "first a"},
		{UUID: "b"},
		{UUID: "a", Title: "second a"},
		{UUID: "c"},
		{UUID: "b"},
	}
	if got, changed := repeatedUUIDs(eps, true); !changed || !slices.Equal(got, []string{"a", "b"}) {
		t.Fatalf("removed %v", got)
	}
	if got, changed := repeatedUUIDs(eps, false); !changed || got != nil {
		t.Fatalf("first repeat %v", got)
	}
	if got, changed := repeatedUUIDs(eps[:1], true); changed || got == nil || len(got) != 0 {
		t.Fatalf("want empty array, got %#v", got)
	}
}

func TestReorderRepeatedEpisodeByNumericSelector(t *testing.T) {
	eps := repeatedEpisodeQueue()
	target, err := selectEpisode(queueOccurrences(eps), "3")
	if err != nil {
		t.Fatal(err)
	}
	if target.QueueIndex != 2 || target.Episode.Title != "Second A" {
		t.Fatalf("selection = %+v, want second A at index 2", target)
	}

	if !moveChangesQueue(eps, target.QueueIndex, 0) {
		t.Fatal("expected order to change")
	}
}

func TestReorderRepeatedEpisodeByUUIDSelector(t *testing.T) {
	eps := repeatedEpisodeQueue()
	target, err := selectEpisode(queueOccurrences(eps), testEpisodeA)
	if err != nil {
		t.Fatal(err)
	}
	if target.QueueIndex != 0 || target.Episode.Title != "First A" {
		t.Fatalf("selection = %+v, want first A at index 0", target)
	}

	if !moveChangesQueue(eps, target.QueueIndex, 2) {
		t.Fatal("expected order to change")
	}
}

func TestPromptedSelectionPreservesOriginalQueueIndex(t *testing.T) {
	candidates := titleMatches(queueOccurrences([]pocketcasts.UpNextEpisode{
		{UUID: testEpisodeA, Title: "Skip"},
		{UUID: testEpisodeB, Title: "Keep B"},
		{UUID: testEpisodeA, Title: "Keep A"},
	}), "keep", 0)

	host := commandHost{stdin: strings.NewReader("2\n"), stderr: io.Discard}
	target, err := host.pickWithPrompt(candidates, pickerMenu{})
	if err != nil {
		t.Fatal(err)
	}
	if target.QueueIndex != 2 || target.Episode.Title != "Keep A" {
		t.Fatalf("selection = %+v, want original queue index 2", target)
	}
}

func TestParseOneBasedIndex(t *testing.T) {
	if _, err := parseOneBasedIndex("0", 3); err == nil {
		t.Fatalf("expected out-of-range error")
	}
	if _, err := parseOneBasedIndex("abc", 3); err == nil {
		t.Fatalf("expected parse error")
	}
	n, err := parseOneBasedIndex("2", 3)
	if err != nil {
		t.Fatalf("parseOneBasedIndex error = %v", err)
	}
	if n != 2 {
		t.Fatalf("n = %d, want 2", n)
	}
}

func repeatedEpisodeQueue() []pocketcasts.UpNextEpisode {
	return []pocketcasts.UpNextEpisode{
		{UUID: testEpisodeA, Title: "First A"},
		{UUID: testEpisodeB, Title: "B"},
		{UUID: testEpisodeA, Title: "Second A"},
	}
}

func TestMoveChangesQueue(t *testing.T) {
	input := repeatedEpisodeQueue()
	input = append(input, input[2], input[2], input[0])
	for from := range input {
		for to := range input {
			ref := slices.Delete(slices.Clone(input), from, from+1)
			ref = slices.Insert(ref, to, input[from])
			if moveChangesQueue(input, from, to) != !slices.Equal(input, ref) {
				t.Fatalf("move %d to %d: unexpected change status", from, to)
			}
		}
	}
}

func BenchmarkQueueMove(b *testing.B) {
	eps := make([]pocketcasts.UpNextEpisode, 1000)
	eps[1].Title = "selected"
	b.ReportAllocs()
	for b.Loop() {
		if !moveChangesQueue(eps, 1, 2) {
			b.Fatal("lost selected row")
		}
	}
}
