package main

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"

	"pocketcastsctl/internal/browsercontrol"
	"pocketcastsctl/internal/pocketcasts"
)

func TestFilterQueueOccurrences(t *testing.T) {
	eps := []pocketcasts.UpNextEpisode{
		{Title: "Foo"},
		{Title: "Bar Baz"},
	}
	got := filterQueueOccurrences(queueOccurrences(eps), "ba")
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
	got := filterQueueItems(items, "bye", 0)
	want := []webQueueRow{{QueueItem: items[1], number: 2}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("filterQueueItems mismatch, got %+v want %+v", got, want)
	}

	encoded, err := json.Marshal(got)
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
	got := filterQueueItems(items, "κοσμος", 0)
	if len(got) != 2 || got[0].number != 2 || got[1].number != 3 {
		t.Fatalf("filtered web rows: %+v", got)
	}
}
