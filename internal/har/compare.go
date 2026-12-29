package har

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"strings"
)

type CompareOptions struct {
	Section, Change, Order string
	MinDelta               int
}

func ChangeNames() []string {
	return []string{"all", "changed", "increased", "decreased", "appeared", "disappeared", "unchanged"}
}

func OrderNames() []string { return []string{"magnitude", "increase", "decrease", "share", "catalog"} }

type Comparison struct {
	BeforeTotal   int      `json:"before_total"`
	AfterTotal    int      `json:"after_total"`
	BeforeMatched int      `json:"before_matched"`
	AfterMatched  int      `json:"after_matched"`
	Rows          []Change `json:"rows"`
}

type Change struct {
	Section     string   `json:"section"`
	Metric      string   `json:"metric"`
	Before      int      `json:"before"`
	After       int      `json:"after"`
	Delta       int      `json:"delta"`
	BeforePct   *float64 `json:"before_pct"`
	AfterPct    *float64 `json:"after_pct"`
	Points      *float64 `json:"points"`
	Description string   `json:"description"`
	Check       string   `json:"check"`
}

// Read one capture at a time. Only fixed labels and aggregate counts survive
// into the next read. An absent entries array is not an empty recording.
func comparisonStats(path string, input io.Reader, opts ReportOptions, section string) (StatsReport, error) {
	var f File
	var err error
	if input != nil {
		f, err = Read(input)
	} else {
		f, err = ReadFile(path)
	}
	if err != nil || f.Log.Entries == nil {
		return StatsReport{}, errors.New("expected a readable HAR with a log.entries array")
	}
	opts.MinCount, opts.Top = 0, 0
	return Stats(f, opts, section), nil
}

// Compare reads the second capture from input when supplied.
func Compare(baseline, current string, input io.Reader, opts ReportOptions, selection CompareOptions) (Comparison, error) {
	before, err := comparisonStats(baseline, nil, opts, selection.Section)
	if err != nil {
		return Comparison{}, fmt.Errorf("baseline: %w", err)
	}
	after, err := comparisonStats(current, input, opts, selection.Section)
	if err != nil {
		return Comparison{}, fmt.Errorf("current: %w", err)
	}
	result := Comparison{before.Total, after.Total, before.Matched, after.Matched, []Change{}}
	// Both reports use the same unpruned catalog in declaration order.
	for i, b := range before.Metrics {
		a := after.Metrics[i]
		delta := a.Count - b.Count
		if max(a.Count, b.Count) < opts.MinCount || max(delta, -delta) < selection.MinDelta || !includeChange(selection.Change, b.Count, a.Count) {
			continue
		}
		row := Change{Section: b.Section, Metric: b.Name, Before: b.Count, After: a.Count, Delta: delta, Description: b.Description, Check: comparisonChecks[b.Name]}
		row.BeforePct = percentage(b.Count, before.Matched)
		row.AfterPct = percentage(a.Count, after.Matched)
		if row.BeforePct != nil && row.AfterPct != nil {
			points := math.Round((*row.AfterPct-*row.BeforePct)*1e6) / 1e6
			row.Points = &points
		}
		result.Rows = append(result.Rows, row)
	}
	slices.SortStableFunc(result.Rows, func(a, b Change) int {
		switch selection.Order {
		case "catalog":
			return 0
		case "increase":
			return cmp.Compare(b.Delta, a.Delta)
		case "decrease":
			return cmp.Compare(a.Delta, b.Delta)
		case "share":
			if a.Points == nil || b.Points == nil {
				return 0
			}
			return cmp.Compare(math.Abs(*b.Points), math.Abs(*a.Points))
		default:
			return cmp.Compare(max(b.Delta, -b.Delta), max(a.Delta, -a.Delta))
		}
	})
	result.Rows = result.Rows[:opts.size(len(result.Rows))]
	return result, nil
}

func percentage(count, total int) *float64 {
	if total == 0 {
		return nil
	}
	v := math.Round(1e8*float64(count)/float64(total)) / 1e6
	return &v
}

func includeChange(mode string, before, after int) bool {
	switch mode {
	case "changed":
		return before != after
	case "unchanged":
		return before == after
	case "increased":
		return after > before
	case "decreased":
		return after < before
	case "appeared":
		return before == 0 && after > 0
	case "disappeared":
		return before > 0 && after == 0
	default:
		return true
	}
}

func FormatComparisonText(report Comparison) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Matched requests (before → after): %d/%d → %d/%d\n", report.BeforeMatched, report.BeforeTotal, report.AfterMatched, report.AfterTotal)
	if report.BeforeMatched == 0 || report.AfterMatched == 0 {
		b.WriteString("No matched requests on at least one side. Percentage-point changes are unavailable.\n")
	}
	if len(report.Rows) == 0 {
		b.WriteString("No metrics matched the comparison filters.\n")
	}
	for _, row := range report.Rows {
		fmt.Fprintf(&b, "- %s.%s: %d → %d (%+d", row.Section, row.Metric, row.Before, row.After, row.Delta)
		if row.Points != nil {
			fmt.Fprintf(&b, ", %+.6g pp", *row.Points)
		}
		fmt.Fprintf(&b, ") %s\n", row.Description)
		if row.Delta != 0 || (row.Points != nil && *row.Points != 0) {
			fmt.Fprintf(&b, "  %s\n", row.Check)
		}
	}
	return b.String()
}

var comparisonChecks = map[string]string{
	"https":                  "Compare HTTP alongside HTTPS to distinguish a scheme shift from a change in request volume.",
	"http":                   "Check whether redirects account for the change in plain HTTP traffic.",
	"other_scheme":           "Check for scheme-relative URLs before interpreting this as new protocols.",
	"explicit_port":          "Check whether one exporter includes default ports in every URL.",
	"empty_path":             "Compare root_path to spot exporters that add a trailing slash.",
	"root_path":              "Check whether redirects changed how often requests target the origin root.",
	"escaped_path":           "Compare path encoding conventions before counting new endpoints.",
	"query":                  "Check whether query lists changed along with URL query text.",
	"query_list":             "Check whether both exporters preserve structured query parameters.",
	"query_mismatch":         "Review export and redaction settings before comparing query coverage.",
	"get":                    "Compare Range counts to see whether media reads explain the GET shift.",
	"head":                   "Compare the frequency of metadata probes before downloads.",
	"post":                   "Compare post_data to see whether submissions include captured payload metadata.",
	"put":                    "Check whether the mix of full and partial updates changed.",
	"patch":                  "Compare PATCH counts with PUT traffic for the same set of edits.",
	"delete":                 "Check whether both recordings included the same removal actions.",
	"options":                "Compare preflight counts to separate browser checks from other OPTIONS traffic.",
	"missing_method":         "Check capture completeness before comparing the mix of HTTP verbs.",
	"other_method":           "Use har statuses --by-method locally to identify less common verbs.",
	"noncanonical_method":    "Look for exporter differences in method casing and surrounding spaces.",
	"informational":          "Check whether both tools retain interim responses.",
	"success":                "Compare 204 and 206 counts before drawing conclusions about complete downloads.",
	"redirect":               "Subtract 304 responses before comparing navigation hops.",
	"client_error":           "Split by exact status to separate access, missing resources and rate limits.",
	"server_error":           "Compare 503 and 504 counts before attributing failures to one service.",
	"unknown":                "Check for aborted requests and incomplete recordings before interpreting error rates.",
	"no_content":             "Check whether the share of writes returning empty responses changed.",
	"partial_content":        "Compare Range requests to see how often partial responses follow seeks.",
	"not_modified":           "Compare conditional request counts to assess cache revalidation.",
	"unauthorized":           "Check whether both recordings started with an active session.",
	"forbidden":              "Compare access to the same resource set before blaming a login problem.",
	"not_found":              "Check for different episode selections or outdated media references.",
	"range_error":            "Compare requested ranges with the current media size locally.",
	"rate_limited":           "Compare request frequency and Retry-After coverage across runs.",
	"unavailable":            "Check whether temporary outages overlap with retry bursts.",
	"gateway_timeout":        "Compare wait times for the affected host in har measures.",
	"post_data":              "Check whether both exporters include the same payload metadata.",
	"empty_text":             "Check whether one recording omitted body text for privacy.",
	"missing_mime":           "Check media type coverage before comparing body format counts.",
	"json":                   "Compare POST volume to distinguish format shifts from changes in submission volume.",
	"form":                   "Check whether both sessions included form submissions such as sign-in.",
	"multipart":              "Check whether one workflow included file uploads.",
	"text":                   "Check whether JSON traffic was recorded with a text media type.",
	"get_body":               "Inspect the recording process for unexpected body text on GET requests.",
	"range":                  "Compare seek counts and playback duration when investigating changes in media reads.",
	"if_range":               "Compare Range counts to distinguish conditional resumes from fresh requests.",
	"if_none_match":          "Compare ETag response coverage alongside conditional reads.",
	"if_modified_since":      "Compare Last-Modified coverage when date-based checks change.",
	"accept_encoding":        "Check whether the clients advertised compression on comparable requests.",
	"request_cache_control":  "Check for a forced reload or disabled browser cache during capture.",
	"origin":                 "Check whether the two workflows started from different web origins.",
	"preflight":              "Compare OPTIONS counts and the number of cross-origin actions.",
	"content_range":          "Compare 206 and 416 responses before interpreting range metadata.",
	"accept_ranges":          "Review values locally because an explicit none also counts.",
	"etag":                   "Compare If-None-Match traffic on subsequent reads of the same resources.",
	"last_modified":          "Compare If-Modified-Since traffic before attributing changes to cache policy.",
	"content_encoding":       "Compare response_body with content sizes to assess compression effects.",
	"response_cache_control": "Check whether a different mix of media and API responses explains cache directives.",
	"retry_after":            "Compare 429 and 503 counts to see whether retry guidance follows failures.",
	"location":               "Compare redirect counts and resource creation responses that can carry Location.",
}
