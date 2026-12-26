package pocketcasts

import (
	"bytes"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestUpNextListingReusesReaderValidation(t *testing.T) {
	const row = `{"uuid":"94c87775-4f63-42db-9684-e3b1b5fbac08","title":"One","playedUpTo":45,"duration":600}`
	raw := []byte(`{"up_next":{"episodes":[` + strings.Repeat(row+",", 99) + row + `]}}`)
	s := parseUpNextSnapshot(raw)
	if len(s.Episodes) != 100 {
		t.Fatal("lost queue occurrences")
	}
	allocs := testing.AllocsPerRun(5, func() {
		if err := s.RequireCompleteQueue(); err != nil {
			t.Fatal(err)
		}
	})
	t.Logf("validation after parsing: %.0f allocations", allocs)
	if allocs > 1 {
		t.Fatalf("listing rebuilt the parsed queue: %.0f allocations", allocs)
	}
}

func TestUpNextListingRejectsDuplicateRowKeys(t *testing.T) {
	const fields = `"uuid":"94c87775-4f63-42db-9684-e3b1b5fbac08","title":"One"`
	for _, raw := range []string{
		`[{` + fields + `,"title":"Two"}]`,
		`[{` + fields + `,"ti\u0074le":"Two"}]`,
		`[{` + fields + `,"extra":null,"extra":false}]`,
		`[{` + fields + `,"a":1,"b":2,"c":3,"d":4,"e":5,"f":6,"g":7,"a":8}]`,
		`[{` + fields + `,"podcast":{"uuid":"show","uuid":"show"}}]`,
		`{"episodeSync":[{` + fields + `,"playedUpTo":0,"playedUpTo":5}],"episodes":[]}`,
	} {
		s := parseUpNextSnapshot([]byte(raw))
		if s.ParseError != nil || s.RequireCompleteQueue() == nil {
			t.Errorf("expected a readable but ambiguous queue: %s", raw)
		}
	}
}

func TestUpNextStringOwnership(t *testing.T) {
	const id = "ABCdef00-4f63-42db-9684-e3b1b5fbac08"
	raw := []byte(`{"up_next":{"episodes":[{"uuid":"` + id + `","title":"Café \"live\" 🎧","podcast":{"uuid":"show"},"published":"   ","url":"https:\/\/example.org","extra":true,"duration":600,"other":null}]},"episodeSync":[{"uuid":"` + id + `","playedUpTo":45}]}`)
	got := parseUpNextSnapshot(raw)
	clear(got.raw)
	want := []UpNextEpisode{{UUID: id, Title: "Café \"live\" 🎧", Podcast: "show", URL: "https://example.org"}}
	if got.ParseError != nil || !reflect.DeepEqual(got.Episodes, want) || got.Progress[strings.ToLower(id)].ResumeSeconds() != 45 {
		t.Fatalf("episodes=%#v progress=%v err=%v", got.Episodes, got.Progress, got.ParseError)
	}
}

func TestUpNextRestartsWithoutPartialResults(t *testing.T) {
	const id = "94c87775-4f63-42db-9684-e3b1b5fbac08"
	const row = `{"uuid":"` + id + `","title":"First","playedUpTo":23}`
	for _, tc := range []struct {
		name, raw string
		badJSON   bool
	}{
		{"trailing comma", `[` + row + `,]`, true},
		{"invalid space", "[ " + row + "\v]", true},
		{"invalid escape", `[` + row + `,{"title":"\x41"}]`, true},
		{"invalid number", `[` + row + `,{"uuid":"` + id + `","title":"X","duration":01}]`, true},
		{"ignored overflow", `[` + row + `,{"uuid":"` + id + `","title":"X","n":1e999}]`, true},
		{"incomplete", `[` + row + `,{"uuid":"` + id + `","title":"X"`, true},
		{"partial queue", `[` + row + `,{}]`, false},
		{"invalid uuid", `[` + row + `,{"uuid":"94c87775-4f63-42db-9684-e3b1b5fbac0G","title":"X"}]`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := parseUpNextSnapshot([]byte(tc.raw))
			if got.ParseError == nil || errors.Is(got.ParseError, ErrUnknownUpNextShape) == tc.badJSON || got.Episodes != nil || got.RawResponse() != tc.raw {
				t.Fatalf("unexpected snapshot: %+v", got)
			}
			if tc.badJSON && got.Progress != nil || !tc.badJSON && got.Progress[id].ResumeSeconds() != 23 {
				t.Fatalf("unexpected progress: %v", got.Progress)
			}
		})
	}
}

func TestUpNextAliasesAndDuplicateKeys(t *testing.T) {
	const id = "94c87775-4f63-42db-9684-e3b1b5fbac08"
	for _, fields := range []string{
		`"title":"old","title":"New","playedUpTo":3,"playedUpTo":9`,
		`"title":"old","ti\u0074le":"New","playedUpTo":9.75`,
		`"title":"  ","episode_title":"New","played_up_to":9,"position":1`,
		`"title":"New","playedUpTo":null,"position":9e0`,
	} {
		raw := []byte(`[{"uuid":"` + id + `",` + fields + `}]`)
		got := parseUpNextSnapshot(raw)
		if got.ParseError != nil || len(got.Episodes) != 1 || got.Episodes[0].Title != "New" || got.Progress[id].ResumeSeconds() != 9 {
			t.Fatalf("%s: %+v", raw, got)
		}
	}
}

// Mutate one array at a time. Progress in competing sibling maps has no
// defined iteration order, while array order is significant.
func FuzzUpNextRows(f *testing.F) {
	const id = "94c87775-4f63-42db-9684-e3b1b5fbac08"
	const row = `{"uuid":"` + id + `","title":"A","playedUpTo":3}`
	for _, seed := range []string{row, row + "," + row, "", row + ",", strings.Replace(row, "A", `a\n\"中文`, 1), strings.Replace(row, "A", "\xff", 1), `{"uuid":"` + id + `","podcast":{"uuid":"show"},"title":"B","other":null}`} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, rows string) {
		raw := []byte("[" + rows + "]")
		checkQueueReader(t, raw)
	})
}

func TestUpNextDescriptionDoesNotReserveQueueSlots(t *testing.T) {
	const id = "94c87775-4f63-42db-9684-e3b1b5fbac08"
	raw := []byte(`[{"uuid":"` + id + `","title":"Only","playedUpTo":4,"description":"` + strings.Repeat("{", 1<<20) + `"}]`)
	got := parseUpNextSnapshot(raw)
	if got.ParseError != nil || len(got.Episodes) != 1 || got.Episodes[0].Title != "Only" || got.Progress[id].ResumeSeconds() != 4 {
		t.Fatalf("bad snapshot: %v, %d episodes", got.ParseError, len(got.Episodes))
	}
	if cap(got.Episodes) > 8 {
		t.Fatalf("reserved %d slots for one episode", cap(got.Episodes))
	}
}

func TestUpNextBracketedTitles(t *testing.T) {
	const row = `{"uuid":"94c87775-4f63-42db-9684-e3b1b5fbac08","title":"[Bonus] A"}`
	bracketed := []byte("[" + strings.Repeat(row+",", 999) + row + "]")
	plain := bytes.ReplaceAll(bracketed, []byte("[Bonus]"), []byte("Bonus  "))
	allocations := func(raw []byte) float64 {
		return testing.AllocsPerRun(5, func() {
			s := parseUpNextSnapshot(raw)
			if s.ParseError != nil || len(s.Episodes) != 1000 {
				t.Fatal("lost queue occurrences")
			}
		})
	}
	if a, b := allocations(plain), allocations(bracketed); b > a+2 {
		t.Fatalf("plain titles: %.0f allocations, bracketed titles: %.0f", a, b)
	}
}

func TestUpNextAliasParity(t *testing.T) {
	const id = "94c87775-4f63-42db-9684-e3b1b5fbac08"
	for _, tc := range []struct{ key, value string }{
		{"episodeUuid", `"` + id + `"`}, {"episode_uuid", `"` + id + `"`},
		{"episodeTitle", `"Title"`}, {"episode_title", `"Title"`},
		{"podcastUuid", `"Show"`}, {"podcast_uuid", `"Show"`},
		{"publishedAt", `"Date"`}, {"published_at", `"Date"`},
		{"audioUrl", `"URL"`}, {"audio_url", `"URL"`},
		{"played_up_to", "27"}, {"position", "28"}, {"playedTo", "29"},
	} {
		t.Run(tc.key, func(t *testing.T) {
			fields := `"uuid":"` + id + `","title":"A",`
			if tc.key == "episodeUuid" || tc.key == "episode_uuid" {
				fields = `"title":"A",`
			}
			if tc.key == "episodeTitle" || tc.key == "episode_title" {
				fields = `"uuid":"` + id + `",`
			}
			raw := []byte(`{"episodes":[{` + fields + `"` + tc.key + `":` + tc.value + `}]}`)
			got, want := parseUpNextSnapshot(raw), decodeQueue(raw)
			if want.ParseError != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("got %#v, want %#v", got, want)
			}
		})
	}
}

func FuzzUpNextEnvelope(f *testing.F) {
	const id = "94c87775-4f63-42db-9684-e3b1b5fbac08"
	const row = `{"uuid":"` + id + `","title":"A","playedUpTo":8}`
	const queue = `"episodes":[` + row + `]`
	const syncRows = `"episodeSync":[{"uuid":"` + id + `","playedUpTo":12}]`
	for _, s := range []string{
		`{"up_next":{` + queue + `}}`, `{` + syncRows + `,` + queue + `}`, `{` + queue + `,` + syncRows + `}`,
		`{"episodes":[],` + syncRows + `}`, `{` + queue + `,"episodes":[]}`, `{"up_next":null,` + queue + `}`,
		`{"up_next":{"episodes":[]},` + syncRows + `}`, `{"episodes":[],"episodeSync":[]}`,
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(checkQueueReader)
}

func checkQueueReader(t *testing.T, raw []byte) {
	t.Helper()
	before := bytes.Clone(raw)
	got, ok := readQueue(raw)
	if !bytes.Equal(raw, before) {
		t.Fatal("reader changed the input")
	}
	if ok {
		want := decodeQueue(before)
		if got.validated != nil {
			if err := want.RequireCompleteQueue(); err != nil {
				t.Fatalf("direct reader validated an ambiguous queue: %v", err)
			}
			want.validated = validatedMembership(want.Episodes)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("direct=%#v decoded=%#v", got, want)
		}
	}
}
