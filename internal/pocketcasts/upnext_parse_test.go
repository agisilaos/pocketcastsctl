package pocketcasts

import (
	"bytes"
	"errors"
	"reflect"
	"testing"
)

func TestParseUpNextSnapshot(t *testing.T) {
	raw := []byte(`{
  "up_next": {
    "episodes": [
      {"uuid":"94c87775-4f63-42db-9684-e3b1b5fbac08","title":"Ep 1","podcast":"1b96d010-ed82-013c-3086-0affccc8fded","published":"2025-12-17T09:15:00Z","url":"https://example.com/a.mp3"},
      {"uuid":"826f30b0-adce-4f3b-b200-eacb1aa711eb","title":"Ep 2"}
    ]
  }
}`)

	snapshot := parseUpNextSnapshot(raw)
	if snapshot.ParseError != nil {
		t.Fatal(snapshot.ParseError)
	}
	eps := snapshot.Episodes
	if len(eps) != 2 {
		t.Fatalf("len=%d", len(eps))
	}
	if eps[0].UUID != "94c87775-4f63-42db-9684-e3b1b5fbac08" || eps[0].Title != "Ep 1" {
		t.Fatalf("unexpected first: %+v", eps[0])
	}
}

func TestParseUpNextSnapshotPreservesQueueOccurrences(t *testing.T) {
	const a = "94c87775-4f63-42db-9684-e3b1b5fbac08"
	const b = "826f30b0-adce-4f3b-b200-eacb1aa711eb"
	raw := []byte(`{
  "episodes": [
    {"uuid":"` + a + `","title":"First A"},
    {"uuid":"` + b + `","title":"B"},
    {"uuid":"` + a + `","title":"Second A"}
  ]
}`)

	snapshot := parseUpNextSnapshot(raw)
	if snapshot.ParseError != nil {
		t.Fatal(snapshot.ParseError)
	}
	eps := snapshot.Episodes
	if len(eps) != 3 {
		t.Fatalf("len = %d, want 3", len(eps))
	}
	if eps[0].Title != "First A" || eps[2].Title != "Second A" {
		t.Fatalf("queue occurrences were not preserved: %+v", eps)
	}
}

func TestUnknownEnvelopeDiagnostics(t *testing.T) {
	const id = "94c87775-4f63-42db-9684-e3b1b5fbac08"
	for _, tc := range []struct {
		raw     string
		inspect bool
	}{
		{`{"metadata":{"episodeUuid":"` + id + `","episodeTitle":"Episode","playedTo":42}}`, false},
		{`{"future":{"items":[null,{},{"episode_uuid":"` + id + `","episode_title":"Episode","playedTo":42}]}}`, false},
		{`{"metadata":{"uuid":"` + id + `","episodeUuid":"826f30b0-adce-4f3b-b200-eacb1aa711eb","title":"Conflict"},"progress":{"uuid":"` + id + `","playedTo":42}}`, false},
		{`{"details":{"uuid":"` + id + `","playedTo":42},"metadata":{"title":"Episode"}}`, true},
	} {
		s := parseUpNextSnapshot([]byte(tc.raw))
		if s.RequireCompleteQueue() == nil || len(s.Episodes) != 0 {
			t.Errorf("unexpected queue for %s", tc.raw)
		}
		if _, ok := s.ListingDiagnostic(); ok != tc.inspect {
			t.Errorf("inspection = %t for %s", ok, tc.raw)
		}
		if s.RawResponse() != tc.raw || s.Progress[id].ResumeSeconds() != 42 {
			t.Errorf("lost response or progress for %s", tc.raw)
		}
	}
}

func TestParseUpNextSnapshotProgress(t *testing.T) {
	raw := []byte(`{
  "episodes":[{"uuid":"94c87775-4f63-42db-9684-e3b1b5fbac08","title":"Ep 1"}],
  "episodeSync":[
    {"uuid":"94c87775-4f63-42db-9684-e3b1b5fbac08","playedUpTo":1805,"duration":4831},
    {"uuid":"826f30b0-adce-4f3b-b200-eacb1aa711eb","duration":1200}
  ]
}`)
	snapshot := parseUpNextSnapshot(raw)
	if snapshot.ParseError != nil {
		t.Fatal(snapshot.ParseError)
	}
	progress := snapshot.Progress
	if got := progress["94c87775-4f63-42db-9684-e3b1b5fbac08"].ResumeSeconds(); got != 1805 {
		t.Fatalf("progress mismatch = %d, want 1805", got)
	}
	if _, ok := progress["826f30b0-adce-4f3b-b200-eacb1aa711eb"]; ok {
		t.Fatalf("expected no progress for episode without playedUpTo")
	}
}

func TestParseUpNextSnapshotEmptyAndUnknown(t *testing.T) {
	for _, tt := range []struct {
		name  string
		raw   string
		empty bool
	}{
		{name: "top level episodes", raw: `{"episodes":[]}`, empty: true},
		{name: "nested queue episodes", raw: `{"up_next":{"episodes":[]}}`, empty: true},
		{name: "top level array", raw: `[]`, empty: true},
		{name: "empty object", raw: `{}`},
		{name: "unknown object", raw: `{"unexpected":"shape"}`},
		{name: "null response", raw: `null`},
		{name: "scalar response", raw: `"episodes"`},
		{name: "null episodes", raw: `{"episodes":null}`},
		{name: "wrong type episodes", raw: `{"episodes":{}}`},
		{name: "missing nested episodes", raw: `{"up_next":{}}`},
		{name: "unrelated empty array", raw: `{"episodeSync":[]}`},
		{name: "unrelated nested empty episodes", raw: `{"metadata":{"episodes":[]}}`},
		{name: "invalid members", raw: `{"episodes":[null,{},"unexpected"]}`},
		{name: "invalid uuid", raw: `{"episodes":[{"uuid":"invalid","title":"Episode"}]}`},
		{name: "missing title", raw: `{"episodes":[{"uuid":"94c87775-4f63-42db-9684-e3b1b5fbac08"}]}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			raw := []byte(tt.raw)
			snapshot := parseUpNextSnapshot(raw)
			if tt.empty {
				if snapshot.ParseError != nil || snapshot.Episodes == nil || len(snapshot.Episodes) != 0 {
					t.Fatalf("expected recognized empty queue, got %+v", snapshot)
				}
			} else if !errors.Is(snapshot.ParseError, ErrUnknownUpNextShape) {
				t.Fatalf("parse error = %v, want unknown shape", snapshot.ParseError)
			}
			if !bytes.Equal(snapshot.raw, raw) {
				t.Fatalf("raw response changed: %q", snapshot.raw)
			}
		})
	}
}

func TestParseUpNextSnapshotKeepsRawOnInvalidJSON(t *testing.T) {
	for _, raw := range []string{"", `{"episodes":`, `{"episodes":[]} trailing`} {
		snapshot := parseUpNextSnapshot([]byte(raw))
		if snapshot.ParseError == nil || errors.Is(snapshot.ParseError, ErrUnknownUpNextShape) {
			t.Fatalf("raw %q: expected JSON parse error, got %v", raw, snapshot.ParseError)
		}
		if snapshot.RawResponse() != raw {
			t.Fatalf("raw response changed: %q", snapshot.raw)
		}
	}
}

func TestParseUpNextSnapshotEmptyQueueIgnoresOtherEpisodeMetadata(t *testing.T) {
	const id = "94c87775-4f63-42db-9684-e3b1b5fbac08"
	for _, queue := range []string{`"episodes":[]`, `"up_next":{"episodes":[]}`} {
		raw := []byte(`{` + queue + `,"episodeSync":[{"uuid":"` + id + `","title":"Previously queued","playedUpTo":42}]}`)
		snapshot := parseUpNextSnapshot(raw)
		if snapshot.ParseError != nil || len(snapshot.Episodes) != 0 {
			t.Fatalf("expected empty queue despite metadata: %+v", snapshot)
		}
		if snapshot.Progress[id].ResumeSeconds() != 42 {
			t.Fatalf("progress = %v, want 42 seconds", snapshot.Progress)
		}
	}
}

func TestParseUpNextSnapshotAliasesAndProgress(t *testing.T) {
	const a = "94c87775-4f63-42db-9684-e3b1b5fbac08"
	const b = "826f30b0-adce-4f3b-b200-eacb1aa711eb"
	raw := []byte(`{
  "episodes":[
    {"episode_uuid":"` + a + `","episode_title":"First A","podcast":{"uuid":"podcast-a"},"published_at":"2026-08-31","audio_url":"https://example.test/a.mp3"},
    {"episodeUuid":"` + b + `","episodeTitle":"B"},
    {"uuid":"` + a + `","title":"Second A"}
  ],
  "episodeSync":[
    {"episode_uuid":"` + a + `","played_up_to":95},
    {"episodeUuid":"` + b + `","position":12},
    {"uuid":"` + a + `","playedUpTo":0},
    {"uuid":"` + b + `","playedUpTo":-5}
  ]
}`)
	snapshot := parseUpNextSnapshot(raw)
	want := []UpNextEpisode{
		{UUID: a, Title: "First A", Podcast: "podcast-a", Published: "2026-08-31", URL: "https://example.test/a.mp3"},
		{UUID: b, Title: "B"},
		{UUID: a, Title: "Second A"},
	}
	if snapshot.ParseError != nil || !reflect.DeepEqual(snapshot.Episodes, want) {
		t.Fatalf("snapshot = %+v, want episodes %+v", snapshot, want)
	}
	if !reflect.DeepEqual(snapshot.Progress, map[string]EpisodeProgress{a: {State: ProgressSaved, Seconds: 95}, b: {State: ProgressSaved, Seconds: 12}}) {
		t.Fatalf("progress = %v", snapshot.Progress)
	}
	if !bytes.Equal(snapshot.raw, raw) {
		t.Fatalf("raw response changed: %q", snapshot.raw)
	}
}

func TestQueueProgressStates(t *testing.T) {
	const missing = "aaaa1111-1111-1111-1111-111111111111"
	const saved = "bbbb2222-2222-2222-2222-222222222222"
	const conflict = "cccc3333-3333-3333-3333-333333333333"
	raw := []byte(`{"episodes":[
		{"uuid":"` + missing + `","title":"A","playedUpTo":0},
		{"uuid":"` + saved + `","title":"B","playedUpTo":42},
		{"uuid":"` + conflict + `","title":"C","playedUpTo":10}],
		"episodeSync":[
		{"uuid":"` + saved + `","playedUpTo":42},
		{"uuid":"` + conflict + `","playedUpTo":30},
		{"uuid":"` + conflict + `","playedUpTo":10}]}`)
	direct, ok := readQueue(raw)
	if !ok {
		t.Fatal("expected the direct reader to handle the fixture")
	}
	for _, s := range []UpNextSnapshot{direct, decodeQueue(raw)} {
		if s.ParseError != nil || s.Progress[missing].State != ProgressMissing ||
			s.Progress[saved].State != ProgressSaved || s.Progress[saved].ResumeSeconds() != 42 ||
			s.Progress[conflict].State != ProgressConflict || s.Progress[conflict].ResumeSeconds() != 0 {
			t.Fatalf("progress=%+v error=%v", s.Progress, s.ParseError)
		}
	}
}

func TestQueueZeroAndPositiveOffsets(t *testing.T) {
	const id = "aaaa1111-1111-1111-1111-111111111111"
	saved := EpisodeProgress{State: ProgressSaved, Seconds: 75}
	for _, tc := range []struct {
		name, fields string
		want         EpisodeProgress
	}{
		{"zero first", `"playedUpTo":0,"playedTo":75`, saved},
		{"zero last", `"playedUpTo":75,"playedTo":0`, saved},
		{"agreeing offsets", `"playedUpTo":0,"played_up_to":75,"playedTo":75,"position":2`, saved},
		{"queue rank", `"playedUpTo":0,"position":2`, EpisodeProgress{}},
		{"nested conflict", `"playedUpTo":45,"details":{"uuid":"` + id + `","playedUpTo":0,"playedTo":75}`, EpisodeProgress{State: ProgressConflict}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := []byte(`{"episodes":[{"uuid":"` + id + `","title":"One",` + tc.fields + `}]}`)
			s := parseUpNextSnapshot(raw)
			if s.ParseError != nil || s.Progress[id] != tc.want {
				t.Fatalf("progress = %+v, want %+v, error = %v", s.Progress[id], tc.want, s.ParseError)
			}
		})
	}
}

func TestQueueConsistentFractionalProgress(t *testing.T) {
	const id = "aaaa1111-1111-1111-1111-111111111111"
	raw := []byte(`{"episodes":[{"uuid":"` + id + `","title":"A","playedUpTo":15.75}],
		"episodeSync":[{"uuid":"` + id + `","playedTo":15.75}]}`)
	snapshot := parseUpNextSnapshot(raw)
	if got := snapshot.Progress[id]; got.State != ProgressSaved || got.ResumeSeconds() != 15 {
		t.Fatalf("progress = %+v, want 15 seconds", got)
	}
}

func TestValidEpisodeUUID(t *testing.T) {
	const id = "aBcd1234-5678-90ab-CDEF-1234567890ab"
	if !ValidEpisodeUUID(id) {
		t.Fatal("rejected mixed-case UUID")
	}
	for _, invalid := range []string{"", "3", id[:8], id[:35], id + "0", " " + id, id[:8] + "_" + id[9:], id[:35] + "z"} {
		if ValidEpisodeUUID(invalid) {
			t.Errorf("accepted %q", invalid)
		}
	}
}
