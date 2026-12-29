package har

import (
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"time"
)

type TimelineOptions struct {
	Measure, Window, Rank string
	From, Until           *time.Time
}

type TimelineReport struct {
	Total        int           `json:"total"`
	Matched      int           `json:"matched"`
	MissingStart int           `json:"missing_start"`
	InvalidStart int           `json:"invalid_start"`
	BeforeRange  int           `json:"before_range"`
	AfterRange   int           `json:"after_range"`
	Included     int           `json:"included"`
	Windows      int           `json:"windows"`
	Measure      string        `json:"measure"`
	Unit         string        `json:"unit"`
	Window       string        `json:"window"`
	Rows         []TimelineRow `json:"rows"`
}

type TimelineRow struct {
	Distribution
	Requests       int `json:"requests"`
	Hosts          int `json:"hosts"`
	Paths          int `json:"paths"`
	Methods        int `json:"methods"`
	ActiveSeconds  int `json:"active_seconds"`
	PeakSecond     int `json:"peak_second"`
	Informational  int `json:"informational"`
	Success        int `json:"success"`
	Redirect       int `json:"redirect"`
	ClientError    int `json:"client_error"`
	ServerError    int `json:"server_error"`
	Unknown        int `json:"unknown"`
	Partial        int `json:"partial_content"`
	NotModified    int `json:"not_modified"`
	Unauthorized   int `json:"unauthorized"`
	Forbidden      int `json:"forbidden"`
	NotFound       int `json:"not_found"`
	RangeError     int `json:"range_error"`
	RateLimited    int `json:"rate_limited"`
	Unavailable    int `json:"unavailable"`
	GatewayTimeout int `json:"gateway_timeout"`
	Get            int `json:"get"`
	Head           int `json:"head"`
	Post           int `json:"post"`
	Options        int `json:"options"`
	Writes         int `json:"writes"`
	OtherMethod    int `json:"other_method"`
	MissingMethod  int `json:"missing_method"`
	Errors         int `json:"errors"`
}

type timedEntry struct {
	measuredEntry
	StartedDateTime json.RawMessage
}

func TimelineWindows() []string {
	return []string{"1s", "5s", "10s", "30s", "1m", "5m", "15m", "30m", "1h", "6h", "1d"}
}

func windowDuration(name string) time.Duration {
	if name == "1d" {
		return 24 * time.Hour
	}
	duration, _ := time.ParseDuration(name)
	return duration
}

// Require a zone and reject extensions accepted by time.Parse such as
// one-digit hours and offset minutes of 60. Keep nanosecond precision.
var timelinePattern = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(\.[0-9]{1,9})?(Z|[+-]([01][0-9]|2[0-3]):[0-5][0-9])$`)

func ParseTimelineTime(raw string) (time.Time, error) {
	t, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil || !timelinePattern.MatchString(raw) || t.UTC().Year() < 0 || t.UTC().Year() > 9999 {
		return time.Time{}, fmt.Errorf("use an RFC3339 timestamp with a zone, such as 2026-01-02T15:04:05Z")
	}
	return t.UTC(), nil
}

func (opts TimelineOptions) Validate() error {
	if !slices.Contains(TimelineWindows(), opts.Window) || !slices.Contains(MeasureNames(), opts.Measure) || (opts.Rank != "" && !slices.Contains(MeasureRanks(), opts.Rank)) {
		return fmt.Errorf("invalid timeline selection")
	}
	if opts.From != nil && opts.Until != nil && !opts.From.Before(*opts.Until) {
		return fmt.Errorf("--from must be earlier than --until")
	}
	return nil
}

func (report *TimelineReport) start(raw json.RawMessage, opts TimelineOptions) (time.Time, bool) {
	var value *string
	if len(raw) > 0 && json.Unmarshal(raw, &value) != nil {
		report.InvalidStart++
		return time.Time{}, false
	}
	if value == nil || strings.TrimSpace(*value) == "" {
		report.MissingStart++
		return time.Time{}, false
	}
	start, err := ParseTimelineTime(*value)
	switch {
	case err != nil:
		report.InvalidStart++
	case opts.From != nil && start.Before(*opts.From):
		report.BeforeRange++
	case opts.Until != nil && !start.Before(*opts.Until):
		report.AfterRange++
	default:
		report.Included++
		return start, true
	}
	return time.Time{}, false
}

type timelineBucket struct {
	row                   TimelineRow
	hosts, paths, methods map[string]struct{}
	seconds               map[int64]int
	samples               []float64
}

func newTimelineBucket() *timelineBucket {
	return &timelineBucket{hosts: map[string]struct{}{}, paths: map[string]struct{}{}, methods: map[string]struct{}{}, seconds: map[int64]int{}}
}

func (b *timelineBucket) add(start time.Time, e *timedEntry, d destination, m measure) {
	b.row.Requests++
	b.hosts[d.host] = struct{}{}
	b.paths[d.path] = struct{}{}
	second := start.Unix()
	b.seconds[second]++
	b.row.PeakSecond = max(b.row.PeakSecond, b.seconds[second])
	verb := strings.ToUpper(strings.TrimSpace(e.Request.Method))
	if verb != "" {
		b.methods[verb] = struct{}{}
	}
	switch verb {
	case "GET":
		b.row.Get++
	case "HEAD":
		b.row.Head++
	case "POST":
		b.row.Post++
	case "OPTIONS":
		b.row.Options++
	case "PUT", "PATCH", "DELETE":
		b.row.Writes++
	case "":
		b.row.MissingMethod++
	default:
		b.row.OtherMethod++
	}
	b.row.recordStatus(e.Response.Status)
	if value, ok := m.value(&e.measuredEntry); ok {
		b.samples = append(b.samples, value)
	}
}

func (r *TimelineRow) recordStatus(code int) {
	switch code / 100 {
	case 1:
		r.Informational++
	case 2:
		r.Success++
	case 3:
		r.Redirect++
	case 4:
		r.ClientError++
	case 5:
		r.ServerError++
	default:
		r.Unknown++
	}
	switch code {
	case 206:
		r.Partial++
	case 304:
		r.NotModified++
	case 401:
		r.Unauthorized++
	case 403:
		r.Forbidden++
	case 404:
		r.NotFound++
	case 416:
		r.RangeError++
	case 429:
		r.RateLimited++
	case 503:
		r.Unavailable++
	case 504:
		r.GatewayTimeout++
	}
}

func (b *timelineBucket) finish(start time.Time) TimelineRow {
	r := b.row
	r.Hosts, r.Paths, r.Methods = len(b.hosts), len(b.paths), len(b.methods)
	r.ActiveSeconds = len(b.seconds)
	r.Errors = r.ClientError + r.ServerError
	r.Distribution = distribution(start.Format(time.RFC3339), b.samples, r.Requests-len(b.samples))
	return r
}

func ReadTimeline(input io.Reader, filters ReportOptions, opts TimelineOptions) (TimelineReport, error) {
	if err := opts.Validate(); err != nil {
		return TimelineReport{}, err
	}
	var capture struct {
		Log struct{ Entries []timedEntry }
	}
	dec := json.NewDecoder(input)
	if dec.Decode(&capture) != nil || capture.Log.Entries == nil || dec.Decode(new(json.RawMessage)) != io.EOF {
		return TimelineReport{}, fmt.Errorf("parse HAR: expected a readable capture with a log.entries array")
	}
	m := measures[slices.Index(MeasureNames(), opts.Measure)]
	duration := windowDuration(opts.Window)
	entries := capture.Log.Entries
	report := TimelineReport{Total: len(entries), Measure: m.name, Unit: m.unit, Window: opts.Window, Rows: []TimelineRow{}}
	buckets := map[time.Time]*timelineBucket{}
	report.Matched = scanFiltered(entries, filters, func(e *timedEntry) (int, string, string) {
		return e.Response.Status, e.Request.Method, e.Request.URL
	}, func(e *timedEntry, d destination) {
		start, ok := report.start(e.StartedDateTime, opts)
		if !ok {
			return
		}
		key := start.Truncate(duration)
		bucket := buckets[key]
		if bucket == nil {
			bucket = newTimelineBucket()
			buckets[key] = bucket
		}
		bucket.add(start, e, d, m)
	})
	report.Windows = len(buckets)
	for key, b := range buckets {
		if len(b.samples) >= filters.MinCount {
			report.Rows = append(report.Rows, b.finish(key))
		}
	}
	slices.SortFunc(report.Rows, func(a, b TimelineRow) int {
		if opts.Rank != "" {
			if order := cmp.Compare(b.rank(opts.Rank), a.rank(opts.Rank)); order != 0 {
				return order
			}
		}
		return cmp.Compare(a.Key, b.Key)
	})
	report.Rows = report.Rows[:filters.size(len(report.Rows))]
	return report, nil
}

func FormatTimelineText(report TimelineReport) string {
	var b strings.Builder
	writeReportHeader(&b, report.Total, "", report.Matched)
	fmt.Fprintf(&b, "%s (%s) per %s UTC, %d starts in %d occupied windows\n", report.Measure, report.Unit, report.Window, report.Included, report.Windows)
	fmt.Fprintf(&b, "Skipped starts: missing=%d invalid=%d before=%d at-or-after-until=%d\n", report.MissingStart, report.InvalidStart, report.BeforeRange, report.AfterRange)
	for _, r := range report.Rows {
		fmt.Fprintf(&b, "- %s requests=%d errors=%d samples=%d missing=%d", r.Key, r.Requests, r.Errors, r.Count, r.Missing)
		if r.Count > 0 {
			fmt.Fprintf(&b, " p50=%g p95=%g max=%g", *r.P50, *r.P95, *r.Max)
		}
		b.WriteByte('\n')
	}
	return b.String()
}
