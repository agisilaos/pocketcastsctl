package har

import (
	"slices"
	"testing"
)

func TestStatuses(t *testing.T) {
	var f File
	add := func(code int, method, url string) {
		f.Log.Entries = append(f.Log.Entries, Entry{Response: Response{Status: code}, Request: Request{URL: url, Method: method}})
	}
	add(429, "get", "https://B.test/x?a")
	add(429, " GET ", "https://b.test:123/x?b")
	add(429, "POST", "https://a.test/x")
	add(404, "", "https://b.test")
	add(404, "", "https://b.test/")
	add(600, "GET", "https://b.test/x")
	add(-1, "GET", "https://b.test/x")
	add(200, "GET", "/local")
	result := Statuses(f, ReportOptions{}, StatusGrouping{})
	want := []StatusCount{
		{Status: "404", Count: 2, Hosts: 1, Paths: 2},
		{Status: "429", Count: 3, Hosts: 2, Methods: 2, Paths: 1},
		{Status: "unknown", Count: 2, Hosts: 1, Methods: 1, Paths: 1},
	}
	if result.Matched != 7 || result.Total != 8 || !slices.Equal(result.Statuses, want) {
		t.Fatal(result)
	}
	result = Statuses(f, ReportOptions{Top: 2, MinCount: 2}, StatusGrouping{})
	if result.Matched != 7 || !slices.Equal(result.Statuses, []StatusCount{want[1], want[0]}) {
		t.Fatal(result)
	}
	result = Statuses(f, ReportOptions{MinCount: 2, PathPrefix: "/x"}, StatusGrouping{ByHost: true, ByMethod: true})
	if result.Matched != 5 || len(result.Statuses) != 2 || result.Statuses[0] != (StatusCount{Status: "429", Count: 2, Host: "b.test", Method: "GET", Hosts: 1, Methods: 1, Paths: 1}) {
		t.Fatal(result)
	}
}
