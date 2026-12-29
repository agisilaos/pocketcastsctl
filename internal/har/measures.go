package har

import (
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
)

// Keep optional measurement fields out of the regular HAR decoder. A malformed
// timing sample must not invalidate an otherwise usable capture.
type measuredEntry struct {
	Time    json.RawMessage
	Timings optionalMeasurements
	Request struct {
		Method, URL           string
		HeadersSize, BodySize json.RawMessage
	}
	Response struct {
		Status                int
		HeadersSize, BodySize json.RawMessage
		Content               optionalMeasurements
	}
}

// Some exporters substitute a scalar or null for a missing object.
// Ignore that placeholder without losing measurements from other fields.
type optionalMeasurements struct {
	Blocked, DNS, Connect, SSL, Send, Wait, Receive, Size json.RawMessage
}

func (o *optionalMeasurements) UnmarshalJSON(data []byte) error {
	*o = optionalMeasurements{}
	if len(data) == 0 || data[0] != '{' {
		return nil
	}
	type fields optionalMeasurements
	return json.Unmarshal(data, (*fields)(o))
}

type measure struct {
	name, unit, note string
	samples          func(*measuredEntry) []json.RawMessage
}

var measures = []measure{
	{"time", "ms", "Recorded elapsed time for one entry, in milliseconds.", func(e *measuredEntry) []json.RawMessage { return []json.RawMessage{e.Time} }},
	{"blocked", "ms", "Time waiting for a connection slot.", func(e *measuredEntry) []json.RawMessage { return []json.RawMessage{e.Timings.Blocked} }},
	{"dns", "ms", "Time resolving the hostname.", func(e *measuredEntry) []json.RawMessage { return []json.RawMessage{e.Timings.DNS} }},
	{"connect", "ms", "Connection setup time, which can include TLS.", func(e *measuredEntry) []json.RawMessage { return []json.RawMessage{e.Timings.Connect} }},
	{"ssl", "ms", "TLS negotiation time, which can overlap connect.", func(e *measuredEntry) []json.RawMessage { return []json.RawMessage{e.Timings.SSL} }},
	{"send", "ms", "Time sending the request.", func(e *measuredEntry) []json.RawMessage { return []json.RawMessage{e.Timings.Send} }},
	{"wait", "ms", "Time waiting for the response after sending.", func(e *measuredEntry) []json.RawMessage { return []json.RawMessage{e.Timings.Wait} }},
	{"receive", "ms", "Time reading the response.", func(e *measuredEntry) []json.RawMessage { return []json.RawMessage{e.Timings.Receive} }},
	{"request_headers", "bytes", "Recorded request header bytes.", func(e *measuredEntry) []json.RawMessage { return []json.RawMessage{e.Request.HeadersSize} }},
	{"request_body", "bytes", "Recorded request body bytes.", func(e *measuredEntry) []json.RawMessage { return []json.RawMessage{e.Request.BodySize} }},
	{"response_headers", "bytes", "Recorded response header bytes.", func(e *measuredEntry) []json.RawMessage { return []json.RawMessage{e.Response.HeadersSize} }},
	{"response_body", "bytes", "Recorded response body bytes before decoding.", func(e *measuredEntry) []json.RawMessage { return []json.RawMessage{e.Response.BodySize} }},
	{"content", "bytes", "Reported response content size in bytes.", func(e *measuredEntry) []json.RawMessage { return []json.RawMessage{e.Response.Content.Size} }},
	{"request", "bytes", "Request header and body bytes combined.", func(e *measuredEntry) []json.RawMessage {
		return []json.RawMessage{e.Request.HeadersSize, e.Request.BodySize}
	}},
	{"response", "bytes", "Response header and body bytes combined.", func(e *measuredEntry) []json.RawMessage {
		return []json.RawMessage{e.Response.HeadersSize, e.Response.BodySize}
	}},
	{"bodies", "bytes", "Combined request and response body bytes.", func(e *measuredEntry) []json.RawMessage {
		return []json.RawMessage{e.Request.BodySize, e.Response.BodySize}
	}},
	{"exchange", "bytes", "Both sets of headers and both bodies in bytes.", func(e *measuredEntry) []json.RawMessage {
		return []json.RawMessage{e.Request.HeadersSize, e.Request.BodySize, e.Response.HeadersSize, e.Response.BodySize}
	}},
}

func MeasureNames() []string {
	names := make([]string, len(measures))
	for i, m := range measures {
		names[i] = m.name
	}
	return names
}

func MeasureNote(name string) string {
	for _, m := range measures {
		if m.name == name {
			return m.note
		}
	}
	return ""
}

func (m measure) value(e *measuredEntry) (float64, bool) {
	samples := m.samples(e)
	if m.unit == "ms" {
		v, err := strconv.ParseFloat(string(samples[0]), 64)
		return v, err == nil && v >= 0
	}
	// Do not round a large byte count into a different integer.
	var total uint64
	for _, raw := range samples {
		n, err := strconv.ParseUint(string(raw), 10, 53)
		if err != nil {
			return 0, false
		}
		total += n
	}
	return float64(total), total < 1<<53
}

type MeasureOptions struct{ Measure, Group, Rank string }

func MeasureGroups() []string { return []string{"all", "host", "method", "status", "class", "path"} }
func MeasureRanks() []string {
	return []string{"count", "missing", "zero", "min", "mean", "p50", "p75", "p90", "p95", "p99", "max"}
}

type MeasureReport struct {
	Total   int            `json:"total"`
	Matched int            `json:"matched"`
	Measure string         `json:"measure"`
	Unit    string         `json:"unit"`
	Group   string         `json:"group"`
	Rows    []Distribution `json:"rows"`
}

type Distribution struct {
	Key     string   `json:"key"`
	Count   int      `json:"count"`
	Missing int      `json:"missing"`
	Zero    int      `json:"zero"`
	Min     *float64 `json:"min"`
	Mean    *float64 `json:"mean"`
	P50     *float64 `json:"p50"`
	P75     *float64 `json:"p75"`
	P90     *float64 `json:"p90"`
	P95     *float64 `json:"p95"`
	P99     *float64 `json:"p99"`
	Max     *float64 `json:"max"`
}

func groupKey(group string, e *measuredEntry, d destination) string {
	switch group {
	case "host":
		return d.host
	case "path":
		return d.path
	case "method":
		return strings.ToUpper(strings.TrimSpace(e.Request.Method))
	case "status", "class":
		code := e.Response.Status
		if code < 100 || code > 599 {
			return "unknown"
		}
		if group == "class" {
			return strconv.Itoa(code/100) + "xx"
		}
		return strconv.Itoa(code)
	default:
		return "all"
	}
}

func distribution(key string, values []float64, missing int) Distribution {
	row := Distribution{Key: strings.Clone(key), Count: len(values), Missing: missing}
	if len(values) == 0 {
		return row
	}
	slices.Sort(values)
	// Incremental mean avoids overflow when adding large finite durations.
	var mean float64
	for i, v := range values {
		if v == 0 {
			row.Zero++
		}
		mean += (v - mean) / float64(i+1)
	}
	// Copy each nearest-rank value so a row doesn't retain all samples.
	percentile := func(p int) *float64 {
		v := values[(len(values)*p-1)/100]
		return &v
	}
	row.Min = new(values[0])
	row.Mean = &mean
	row.P50 = percentile(50)
	row.P75 = percentile(75)
	row.P90 = percentile(90)
	row.P95 = percentile(95)
	row.P99 = percentile(99)
	row.Max = percentile(100)
	return row
}

func (r Distribution) rank(name string) float64 {
	var value *float64
	switch name {
	case "missing":
		return float64(r.Missing)
	case "zero":
		return float64(r.Zero)
	case "min":
		value = r.Min
	case "mean":
		value = r.Mean
	case "p50":
		value = r.P50
	case "p75":
		value = r.P75
	case "p90":
		value = r.P90
	case "p95":
		value = r.P95
	case "p99":
		value = r.P99
	case "max":
		value = r.Max
	default:
		return float64(r.Count)
	}
	if value == nil {
		return -1
	}
	return *value
}

func ReadMeasures(r io.Reader, opts ReportOptions, selection MeasureOptions) (MeasureReport, error) {
	var capture struct {
		Log struct{ Entries []measuredEntry }
	}
	data, err := io.ReadAll(r)
	if err != nil {
		return MeasureReport{}, err
	}
	if err := json.Unmarshal(data, &capture); err != nil {
		return MeasureReport{}, fmt.Errorf("parse HAR: %w", err)
	}
	entries := capture.Log.Entries
	idx := slices.Index(MeasureNames(), selection.Measure)
	if idx < 0 || !slices.Contains(MeasureGroups(), selection.Group) || !slices.Contains(MeasureRanks(), selection.Rank) {
		return MeasureReport{}, fmt.Errorf("invalid measurement options")
	}
	m := measures[idx]
	type bucket struct {
		values  []float64
		missing int
	}
	groups := map[string]*bucket{}
	matched := scanFiltered(entries, opts, func(e *measuredEntry) (int, string, string) {
		return e.Response.Status, e.Request.Method, e.Request.URL
	}, func(e *measuredEntry, d destination) {
		key := groupKey(selection.Group, e, d)
		g := groups[key]
		if g == nil {
			g = &bucket{}
			groups[key] = g
		}
		if v, ok := m.value(e); ok {
			g.values = append(g.values, v)
		} else {
			g.missing++
		}
	})
	rows := make([]Distribution, 0, len(groups))
	for key, g := range groups {
		if len(g.values) >= opts.MinCount {
			rows = append(rows, distribution(key, g.values, g.missing))
		}
	}
	slices.SortFunc(rows, func(a, b Distribution) int {
		return cmp.Or(cmp.Compare(b.rank(selection.Rank), a.rank(selection.Rank)), cmp.Compare(a.Key, b.Key))
	})
	return MeasureReport{Total: len(entries), Matched: matched, Measure: m.name, Unit: m.unit, Group: selection.Group, Rows: rows[:opts.size(len(rows))]}, nil
}

func FormatMeasuresText(s MeasureReport) string {
	var b strings.Builder
	writeReportHeader(&b, s.Total, "", s.Matched)
	fmt.Fprintf(&b, "%s (%s) by %s\n", s.Measure, s.Unit, s.Group)
	for _, r := range s.Rows {
		fmt.Fprintf(&b, "- %s count=%d missing=%d zero=%d", reportField(r.Key), r.Count, r.Missing, r.Zero)
		if r.Count > 0 {
			fmt.Fprintf(&b, " min=%g mean=%g p50=%g p75=%g p90=%g p95=%g p99=%g max=%g", *r.Min, *r.Mean, *r.P50, *r.P75, *r.P90, *r.P95, *r.P99, *r.Max)
		}
		b.WriteByte('\n')
	}
	return b.String()
}
