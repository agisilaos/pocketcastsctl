package main

import (
	"io"
	"strings"

	"reflect"

	"testing"

	"pocketcastsctl/internal/pocketcasts"
)

func TestFilterQueueOccurrences(t *testing.T) {
	eps := []pocketcasts.UpNextEpisode{
		{Title: "Foo"},
		{Title: "Bar Baz"},
	}
	got := titleMatches(queueOccurrences(eps), "ba", 0)
	want := []queueOccurrence{{Episode: pocketcasts.UpNextEpisode{Title: "Bar Baz"}, QueueIndex: 1}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("filterQueueOccurrences mismatch, got %+v want %+v", got, want)
	}
}

func TestPromptedSelectionPreservesOriginalQueueIndex(t *testing.T) {
	candidates := titleMatches(queueOccurrences([]pocketcasts.UpNextEpisode{
		{UUID: testEpisodeA, Title: "Skip"},
		{UUID: testEpisodeB, Title: "Keep B"},
		{UUID: testEpisodeA, Title: "Keep A"},
	}), "keep", 0)

	host := commandHost{stdin: strings.NewReader("3\n"), stderr: io.Discard}
	target, err := host.pickWithPrompt(candidates, pickerMenu{})
	if err != nil {
		t.Fatal(err)
	}
	if target.QueueIndex != 2 || target.Episode.Title != "Keep A" {
		t.Fatalf("selection = %+v, want original queue index 2", target)
	}
}

const (
	testEpisodeA = "a1111111-1111-1111-1111-111111111111"
	testEpisodeB = "b2222222-2222-2222-2222-222222222222"
)

func repeatedEpisodeQueue() []pocketcasts.UpNextEpisode {
	return []pocketcasts.UpNextEpisode{
		{UUID: testEpisodeA, Title: "First A"},
		{UUID: testEpisodeB, Title: "B"},
		{UUID: testEpisodeA, Title: "Second A"},
	}
}
