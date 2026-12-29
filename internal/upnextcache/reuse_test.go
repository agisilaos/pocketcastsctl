package upnextcache

import (
	"net/http"
	"testing"
	"time"
)

func TestReuseDirectives(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	date := start.Format(http.TimeFormat)
	for _, tc := range []struct {
		name    string
		headers http.Header
		want    bool
	}{
		{"legacy pragma", http.Header{"Pragma": {"no-cache"}}, false},
		{"absolute expiry", http.Header{"Expires": {date}}, false},
		{"upstream cache age", http.Header{"Age": {"0"}}, false},
		{"cookie update", http.Header{"Set-Cookie": {"test=fixture"}}, false},
		{"named variants", http.Header{"Vary": {"Accept, Accept-Encoding", "Authorization"}}, true},
		{"wildcard on second line", http.Header{"Vary": {"Accept", "Accept-Encoding, * "}}, false},
		{"mixed case and quoted boundary", http.Header{"Cache-Control": {`Private, MAX-AGE = "5"`, "must-revalidate, no-transform"}}, true},
		{"unknown directive", http.Header{"Cache-Control": {"max-age=60, extension"}}, false},
		{"ambiguous freshness", http.Header{"Cache-Control": {"max-age=60", "max-age=60"}}, false},
		{"malformed date", http.Header{"Cache-Control": {"max-age=60"}, "Date": {"unknown"}}, false},
		{"duplicate dates", http.Header{"Cache-Control": {"max-age=60"}, "Date": {date, date}}, false},
		{"complete remaining lifetime", http.Header{"Cache-Control": {"max-age=10"}, "Date": {start.Add(-5 * time.Second).Format(http.TimeFormat)}}, true},
		{"short remaining lifetime", http.Header{"Cache-Control": {"max-age=10"}, "Date": {start.Add(-6 * time.Second).Format(http.TimeFormat)}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := allowsReuse(tc.headers, start, queueLifetime); got != tc.want {
				t.Fatalf("reuse=%t, want %t", got, tc.want)
			}
		})
	}
}

func BenchmarkReuseDirectives(b *testing.B) {
	h := http.Header{"Vary": {"Accept, Accept-Encoding, Authorization"}, "Cache-Control": {"private, max-age=86400, must-revalidate"}}
	start := time.Now()
	b.ReportAllocs()
	for b.Loop() {
		if !allowsReuse(h, start, nameLifetime) {
			b.Fatal("expected reusable response")
		}
	}
}
