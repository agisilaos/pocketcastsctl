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
