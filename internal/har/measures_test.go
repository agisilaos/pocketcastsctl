package har

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
)

func TestMeasures(t *testing.T) {
	const raw = `{"log":{"entries":[
 {"time":0,"request":{"url":"https://B.example/private","headersSize":20,"bodySize":0},"response":{"status":200,"headersSize":40,"bodySize":50}},
 {"time":1.5,"request":{"url":"https://b.example/private"},"response":{"status":206}},
 {"time":-1,"request":{"url":"https://a.example/"}},
 {"time":"2","request":{"url":"https://c.example/"}},
 {"time":1e999,"request":{"url":"https://d.example/"}},
 {"request":{"url":"https://e.example/"}},
 {"time":4,"request":{"url":"bad"}}
 ]}}`
	read := func(name, group, rank string, opts ReportOptions) MeasureReport {
		t.Helper()
		result, err := ReadMeasures(strings.NewReader(raw), opts, MeasureOptions{name, group, rank})
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	s := read("time", "all", "count", ReportOptions{})
	r := s.Rows[0]
	if s.Matched != 6 || s.Total != 7 || r.Missing != 4 || r.Count != 2 || r.Zero != 1 || *r.Mean != 0.75 || *r.P50 != 0 || *r.P95 != 1.5 || strings.Contains(FormatMeasuresText(s), "private") {
		t.Fatal(s)
	}
	s = read("exchange", "host", "max", ReportOptions{Top: 2})
	if len(s.Rows) != 2 || s.Rows[0].Key != "b.example" || *s.Rows[0].Max != 110 || s.Rows[1].Key != "a.example" || s.Rows[1].Max != nil {
		t.Fatal(s)
	}
	s = read("time", "class", "count", ReportOptions{Host: "example", PathPrefix: "/private", MinCount: 3})
	if s.Matched != 2 || len(s.Rows) != 0 || s.Rows == nil {
		t.Fatal(s)
	}
	if _, err := ReadMeasures(strings.NewReader(raw+"{}"), ReportOptions{}, MeasureOptions{"time", "all", "count"}); err == nil {
		t.Fatal("trailing data accepted")
	}
}

func TestMeasureBoundaries(t *testing.T) {
	for _, raw := range []string{"-1", "null", "0.1", "9007199254740992", `"5"`} {
		var e measuredEntry
		e.Request.BodySize = json.RawMessage(raw)
		for _, m := range measures {
			if m.name == "request_body" {
				if _, ok := m.value(&e); ok {
					t.Errorf("accepted %s", raw)
				}
			}
		}
	}
	values := make([]float64, 100)
	for i := range values {
		values[i] = float64(100 - i)
	}
	r := distribution("all", values, 0)
	for k, v := range map[string]float64{"count": 100, "min": 1, "mean": 50.5, "p50": 50, "p75": 75, "p90": 90, "p95": 95, "p99": 99, "max": 100} {
		if r.rank(k) != v {
			t.Errorf("%s=%v", k, r.rank(k))
		}
	}
	r = distribution("all", []float64{math.MaxFloat64, math.MaxFloat64}, 0)
	if *r.Mean != math.MaxFloat64 {
		t.Fatal("mean overflow")
	}
}

func TestMalformedOptionalMeasurements(t *testing.T) {
	const raw = `{"log":{"entries":[{"request":{"url":"https://example.test/"},"time":42,"timings":"unknown","response":{"content":[]}}]}}`
	for _, name := range []string{"time", "dns", "content"} {
		report, err := ReadMeasures(strings.NewReader(raw), ReportOptions{}, MeasureOptions{name, "all", "count"})
		if err != nil || len(report.Rows) != 1 {
			t.Fatalf("%s: %v %+v", name, err, report)
		}
		row := report.Rows[0]
		if name == "time" {
			if row.Count != 1 || *row.Mean != 42 {
				t.Error(row)
			}
		} else if row.Missing != 1 {
			t.Error(row)
		}
	}
}
