package pocketcasts

import (
	"strings"
	"testing"
)

func TestContinueProgress(t *testing.T) {
	const id = "abcd1111-1111-1111-1111-111111111111"
	const row = `{"uuid":"` + id + `","title":"Fixture"}`
	const saved = `{"uuid":"` + id + `","playedUpTo":62}`
	for _, tc := range []struct {
		name, raw string
		want      int
		fail      bool
	}{
		{"web", `{"episodes":[` + row + `],"episodeSync":[` + saved + `]}`, 62, false},
		{"nested", `{"up_next":{"episodes":[` + row + `],"episodeSync":[` + saved + `]}}`, 62, false},
		{"unknown duration", `[` + strings.Replace(row, "}", `,"playedUpTo":62,"duration":0}`, 1) + `]`, 62, false},
		{"fractional", `[` + strings.Replace(row, "}", `,"played_up_to":62.5,"playingStatus":2}`, 1) + `]`, 62, false},
		{"at end", `{"episodes":[` + strings.Replace(row, "}", `,"duration":62}`, 1) + `],"episodeSync":[` + saved + `]}`, 0, false},
		{"past end", `{"episodes":[` + row + `],"episodeSync":[` + strings.Replace(saved, "}", `,"duration":20}`, 1) + `]}`, 0, false},
		{"not in progress", `{"episodes":[` + strings.Replace(row, "}", `,"playingStatus":1}`, 1) + `],"episodeSync":[` + saved + `]}`, 0, false},
		{"marked played", `{"episodes":[` + strings.Replace(row, "}", `,"playingStatus":3}`, 1) + `],"episodeSync":[` + saved + `]}`, 0, false},
		{"metadata only", `{"episodes":[` + row + `],"related":[` + saved + `]}`, 0, false},
		{"queue rank", `[` + strings.Replace(row, "}", `,"position":3}`, 1) + `]`, 0, false},
		{"unrecognized", `{"related":[` + row + `],"episodeSync":[` + saved + `]}`, 0, true},
		{"conflict", `{"episodes":[` + row + `],"episodeSync":[` + saved + `,` + strings.Replace(saved, "62", "0", 1) + `]}`, 0, true},
		{"wrong type", `{"episodes":[` + row + `],"episodeSync":{}}`, 0, true},
		{"malformed", `{"episodes":[`, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseUpNextSnapshot([]byte(tc.raw)).ContinueProgress()
			if (err != nil) != tc.fail || got[id].WholeSeconds() != tc.want {
				t.Fatal(got, err)
			}
		})
	}
}

func TestContinueRejectsAmbiguousSync(t *testing.T) {
	const id = "abcd1111-1111-1111-1111-111111111111"
	const row = `{"uuid":"` + id + `","title":"Fixture"}`
	const saved = `{"uuid":"` + id + `","playedUpTo":62,"duration":600}`
	for _, raw := range []string{
		`{"episodes":[` + row + `],"episodeSync":[` + saved + `,{"uuid":"` + id + `","playingStatus":2},{"uuid":"` + id + `","playingStatus":3}]}`,
		`{"episodes":[` + row + `],"episodeSync":[{"uuid":"` + id + `","episodeUuid":"11111111-1111-1111-1111-111111111111","playedUpTo":62}]}`,
		`{"episodes":[` + row + `],"episodeSync":[` + saved + `,null]}`,
		`{"episodes":[` + row + `],"episodeSync":[` + saved + `,{"playedUpTo":84}]}`,
		`{"episodes":[` + row + `],"episodeSync":[` + saved + `,{"uuid":"` + id + `","duration":60}]}`,
		`{"episodes":[` + row + `],"episodeSync":[` + saved + `,{"uuid":"` + id + `","playingStatus":"bad"}]}`,
		`{"episodes":[],"up_next":{"episodes":[` + row + `]},"episodeSync":[` + saved + `]}`,
		`{"episodes":[` + row + `],"episodeSync":[{"uuid":"` + id + `","playedUpTo":0,"played\u0055pTo":62}]}`,
	} {
		if p, err := parseUpNextSnapshot([]byte(raw)).ContinueProgress(); err == nil {
			t.Errorf("accepted %s as %v", raw, p)
		}
	}
}

func TestContinueProgressDiagnostics(t *testing.T) {
	const rows = `{"episodes":[{"uuid":"aaaa1111-1111-1111-1111-111111111111","title":"Valid","playedUpTo":42},{"uuid":"bbbb2222-2222-2222-2222-222222222222","title":"Private","duration":600,"playedUpTo":95,"playingStatus":2}]`
	for _, tc := range []struct{ field, want string }{
		{`"duration":601`, "conflicting duration"},
		{`"duration":-1`, "invalid duration"},
		{`"playingStatus":0`, "unrecognized playback status"},
		{`"playingStatus":2.5`, "unrecognized playback status"},
		{`"playingStatus":3`, "conflicting playback statuses"},
		{`"playedTo":94`, "conflicting saved positions"},
		{`"playedUpTo":"private-value"`, "invalid saved position"},
	} {
		t.Run(tc.want, func(t *testing.T) {
			raw := rows + `,"episodeSync":[{"uuid":"bbbb2222-2222-2222-2222-222222222222",` + tc.field + `}]}`
			got, err := parseUpNextSnapshot([]byte(raw)).ContinueProgress()
			if got != nil || err == nil || err.Error() != tc.want+" for Up Next episode #2." {
				t.Fatalf("progress=%v error=%v", got, err)
			}
		})
	}
}

func TestResumePointsDistinguishAbsentAndReset(t *testing.T) {
	const id = "abcd1111-1111-1111-1111-111111111111"
	for fields, allow := range map[string]bool{`"duration":30`: true, `"playedUpTo":2.4`: true, `"playedUpTo":0`: false, `"playingStatus":1`: false, `"playingStatus":2`: false, `"playingStatus":3,"playedUpTo":3`: false, `"duration":7,"playedUpTo":7`: false} {
		p, err := parseUpNextSnapshot([]byte(`{"episodes":[{"title":"Test","uuid":"` + id + `",` + fields + `}]}`)).ResumePoints()
		if err != nil || p[id].AllowBookmark != allow {
			t.Fatal(fields, p, err)
		}
	}
}

// A fractional offset uses the general JSON decoder. Checking the queue
// before choosing a start should not require decoding every row twice.
func TestPlaybackSelectionValidatesOnce(t *testing.T) {
	const id = "abcd1111-1111-1111-1111-111111111111"
	const row = `{"uuid":"` + id + `","title":"Fixture","playedUpTo":45.5}`
	s := parseUpNextSnapshot([]byte("[" + strings.Repeat(row+",", 99) + row + "]"))
	measure := func(checkFirst bool) float64 {
		return testing.AllocsPerRun(5, func() {
			var points map[string]ResumePoint
			var err error
			if checkFirst {
				queue, validationErr := s.ValidatePlayback()
				if validationErr != nil {
					t.Fatal(validationErr)
				}
				points, err = queue.SelectionPoints()
			} else {
				points, err = s.ResumePoints()
			}
			if err != nil || points[id].Offset != 45.5 {
				t.Fatal(points, err)
			}
		})
	}
	once, selection := measure(false), measure(true)
	t.Logf("one validation: %.0f allocations, playback: %.0f", once, selection)
	if selection > once+1 {
		t.Fatal("playback rebuilt the queue to select a position")
	}
}

func TestPlaybackSelectionKeepsProgressErrorsLocal(t *testing.T) {
	const id = "abcd1111-1111-1111-1111-111111111111"
	const other = "abcd2222-2222-2222-2222-222222222222"
	const rows = `"episodes":[{"uuid":"` + id + `","title":"One","playedUpTo":45.5},{"uuid":"` + other + `","title":"Two","playedUpTo":0}]`
	raw := `{` + rows + `,"episodeSync":[{"uuid":"` + id + `","playedUpTo":45.6}]}`
	s := parseUpNextSnapshot([]byte(raw))
	queue, err := s.ValidatePlayback()
	if err != nil {
		t.Fatal(err)
	}
	points, err := queue.SelectionPoints()
	if err != nil || points[id].Issue == nil || points[other].Issue != nil || points[other].AllowBookmark || len(points) != 2 {
		t.Fatal(points, err)
	}
	if _, err := s.ResumePoints(); err == nil {
		t.Fatal("continue accepted conflicting positions")
	}
	queue.Snapshot().Episodes[0].UUID = other
	if _, err := queue.SelectionPoints(); err == nil {
		t.Fatal("selection inherited validation for a changed episode")
	}
}

func TestPlaybackSelectionSeparatesQueueAndSyncValidation(t *testing.T) {
	const row = `{"uuid":"abcd1111-1111-1111-1111-111111111111","title":"One","playedUpTo":45.5}`
	if _, err := parseUpNextSnapshot([]byte(`{"episodes":[` + row + `],"episo\u0064es":[]}`)).ValidatePlayback(); err == nil {
		t.Fatal("duplicate queue accepted")
	}
	q, err := parseUpNextSnapshot([]byte(`{"episodes":[` + row + `],"episodeSync":{}}`)).ValidatePlayback()
	if err != nil {
		t.Fatal("invalid progress blocked playback from the start:", err)
	}
	if _, err := q.SelectionPoints(); err == nil {
		t.Fatal("malformed sync data accepted")
	}
}

func TestPlaybackSelectionDirectReader(t *testing.T) {
	const id = "abcd1111-1111-1111-1111-111111111111"
	s := parseUpNextSnapshot([]byte(`[{"uuid":"` + id + `","title":"One","playedUpTo":45}]`))
	q, err := s.ValidatePlayback()
	if err != nil {
		t.Fatal(err)
	}
	points, err := q.SelectionPoints()
	if err != nil || points[id].Offset != 45 {
		t.Fatal(points, err)
	}
	s.Episodes[0].UUID = "abcd2222-2222-2222-2222-222222222222"
	if _, err := q.SelectionPoints(); err == nil {
		t.Fatal("accepted a changed episode")
	}
}
