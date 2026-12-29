package har

import (
	"strings"
	"testing"
)

func TestStats(t *testing.T) {
	f, err := Read(strings.NewReader(`{"log":{"entries":[
 {"request":{"url":"https://private.example:443/a%20b?q=private","method":" get ","postData":{"mimeType":"Application/JSON; charset=utf-8","text":"private"},"headers":[{"name":" Range "},{"name":"RANGE"}]},"response":{"status":206,"headers":[{"name":"ETag"}]}},
 {"request":{"url":"//other.example","method":"custom","queryString":[{}]}},
 {"request":{"url":"relative"}}
 ]}}`))
	if err != nil {
		t.Fatal(err)
	}
	s := Stats(f, ReportOptions{}, "")
	if s.Total != 3 || s.Matched != 2 || strings.Contains(FormatStatsText(s), "private") {
		t.Fatal(s)
	}
	want := map[string]int{"https": 1, "explicit_port": 1, "escaped_path": 1, "query": 1, "query_list": 1, "query_mismatch": 2, "other_scheme": 1, "empty_path": 1, "get": 1, "noncanonical_method": 2, "other_method": 1, "success": 1, "partial_content": 1, "unknown": 1, "post_data": 1, "get_body": 1, "json": 1, "range": 1, "etag": 1}
	seen := map[string]bool{}
	for _, row := range s.Metrics {
		if seen[row.Name] || row.Description == "" || row.Count != want[row.Name] {
			t.Errorf("unexpected metric %+v", row)
		}
		seen[row.Name] = true
		delete(want, row.Name)
	}
	if len(want) != 0 || len(seen) != 60 {
		t.Fatalf("missing %v, got %d metrics", want, len(seen))
	}
	opts := ReportOptions{Host: "private.example", PathPrefix: "/a%", Method: "Get", MinCount: 1, Top: 1}
	s = Stats(f, opts, "status")
	if s.Matched != 1 || len(s.Metrics) != 1 || s.Metrics[0].Name != "success" {
		t.Fatal(s)
	}
	opts.MinCount = 2
	if got := Stats(f, opts, "status"); got.Matched != 1 || got.Metrics == nil || len(got.Metrics) != 0 {
		t.Fatal(got)
	}
}
