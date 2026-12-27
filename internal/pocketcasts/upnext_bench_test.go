package pocketcasts

import (
	"fmt"
	"strings"
	"testing"
)

func BenchmarkUpNext(b *testing.B) {
	for _, tc := range []struct {
		name string
		n    int
	}{
		{"empty", 0}, {"inline", 1}, {"inline", 10}, {"inline", 100}, {"inline", 1000}, {"inline", 4000},
		{"sync", 10}, {"sync", 1000}, {"rich", 100}, {"escaped", 100}, {"repeated", 100}, {"alternate", 100}, {"plain", 10}, {"plain", 1000}, {"metadata", 100},
	} {
		b.Run(fmt.Sprintf("%s/%d", tc.name, tc.n), func(b *testing.B) {
			var episodes, progress []string
			for i := range tc.n {
				id := fmt.Sprintf("%08x-4f63-42db-9684-e3b1b5fbac08", i)
				if tc.name == "repeated" {
					id = "00000000-4f63-42db-9684-e3b1b5fbac08"
				}
				title := fmt.Sprintf("Episode %d", i)
				if tc.name == "escaped" {
					title += ` \"Café\" 🎧`
				}
				fields := `"playedUpTo":45`
				switch tc.name {
				case "plain":
					fields = `"podcast":"podcast-id","published":"2026-01-01"`
				case "metadata":
					fields += `,"description":"Notes","extra":null,"duration":600,"starred":false`
				case "sync":
					fields = `"podcast":"podcast-id","published":"2026-01-01"`
					progress = append(progress, `{"uuid":"`+id+`","playedUpTo":45,"duration":600}`)
				case "rich":
					fields += `,"podcast":{"uuid":"podcast-id"},"published":"2026-01-01","starred":false,"duration":600`
				}
				episodes = append(episodes, `{"uuid":"`+id+`","title":"`+title+`","url":"https://example.com/a.mp3",`+fields+`}`)
			}
			body := `{"up_next":{"episodes":[` + strings.Join(episodes, ",") + `]}`
			if tc.name == "alternate" {
				body = strings.Replace(body, "up_next", "futureEnvelope", 1)
			}
			if len(progress) > 0 {
				body += `,"episodeSync":[` + strings.Join(progress, ",") + `]`
			}
			raw := []byte(body + "}")
			b.ReportAllocs()
			var s UpNextSnapshot
			for b.Loop() {
				s = parseUpNextSnapshot(raw)
			}
			want := tc.n
			if tc.name == "plain" {
				want = 0
			}
			if tc.name == "repeated" {
				want = 1
			}
			wantEpisodes := tc.n
			if tc.name == "alternate" {
				wantEpisodes = 0
			}
			if s.ParseError != nil || len(s.Episodes) != wantEpisodes || len(s.Progress) != want {
				b.Fatalf("episodes=%d progress=%d err=%v", len(s.Episodes), len(s.Progress), s.ParseError)
			}
			seconds := 45
			if tc.name == "plain" {
				seconds = 0
			}
			for _, ep := range s.Episodes {
				if s.Progress[ep.UUID].ResumeSeconds() != seconds || ep.Title == "" {
					b.Fatal(ep)
				}
			}
		})
	}
}

func BenchmarkUpNextLargeDescription(b *testing.B) {
	raw := []byte(`[{"uuid":"94c87775-4f63-42db-9684-e3b1b5fbac08","title":"Only","playedUpTo":4,"description":"` + strings.Repeat("{", 1<<20) + `"}]`)
	b.ReportAllocs()
	for b.Loop() {
		parseUpNextSnapshot(raw)
	}
}

func BenchmarkUpNextListing(b *testing.B) {
	for _, n := range []int{100, 1000, 4000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			rows := make([]string, n)
			for i := range rows {
				rows[i] = fmt.Sprintf(`{"uuid":"%08x-4f63-42db-9684-e3b1b5fbac08","title":"Episode %d","url":"https://example.invalid/a.mp3","playedUpTo":45}`, i+1, i)
			}
			body := []byte(`{"up_next":{"episodes":[` + strings.Join(rows, ",") + `]}}`)
			b.ReportAllocs()
			for b.Loop() {
				s := parseUpNextSnapshot(body)
				if err := s.RequireCompleteQueue(); err != nil || len(s.Episodes) != n {
					b.Fatalf("episodes=%d err=%v", len(s.Episodes), err)
				}
			}
		})
	}
}
