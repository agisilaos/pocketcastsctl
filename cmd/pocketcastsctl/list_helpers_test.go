package main

import (
	"bytes"
	"encoding/json"
	"reflect"
	"slices"
	"testing"

	"pocketcastsctl/internal/browsercontrol"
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

func TestFilterQueueItems(t *testing.T) {
	items := []browsercontrol.QueueItem{
		{Title: "Hello World"},
		{Title: "Goodbye"},
	}
	got := slices.Collect(webQueuePage(items, "bye", 0, 0).indices())
	want := []int{1}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("filterQueueItems mismatch, got %+v want %+v", got, want)
	}

	encoded, err := json.Marshal([]browsercontrol.QueueItem{items[got[0]]})
	if err != nil {
		t.Fatal(err)
	}
	original, err := json.Marshal(items[1:])
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(encoded, original) {
		t.Fatalf("filtered web JSON changed: %s vs %s", encoded, original)
	}
}

func TestWebQueueSearchCaseForms(t *testing.T) {
	items := []browsercontrol.QueueItem{{Title: "Weather"}, {Title: "ΚΟΣΜΟΣ 1"}, {Title: "Κοσμος 2"}}
	got := slices.Collect(webQueuePage(items, "κοσμος", 0, 0).indices())
	if len(got) != 2 || got[0] != 1 || got[1] != 2 {
		t.Fatalf("filtered web rows: %+v", got)
	}
}

func TestWebQueueIteration(t *testing.T) {
	items := []browsercontrol.QueueItem{{Title: "skip"}, {Title: "News"}, {Title: "Other News"}}
	for _, limit := range []int{-1, 0, 1, 2} {
		rows := webQueuePage(items, "news", 0, limit).indices()
		for row := range rows {
			if row != 1 {
				t.Fatal(row)
			}
			break
		}
		if got := slices.Collect(rows); len(got) != limitedCount(2, limit) {
			t.Fatalf("limit %d: %v", limit, got)
		}
	}
}

func TestPageSkipsMatches(t *testing.T) {
	items := []browsercontrol.QueueItem{{Title: "News"}, {Title: "Other"}, {Title: "News B"}, {Title: "News C"}}
	page := webQueuePage(items, "news", 1, 1)
	for range 2 {
		if !slices.Equal(slices.Collect(page.indices()), []int{2}) {
			t.Fatal("filtered page lost original link position")
		}
	}
	if got := slices.Collect(webQueuePage(items, "", 2, 0).indices()); !slices.Equal(got, []int{2, 3}) {
		t.Fatal(got)
	}
}
