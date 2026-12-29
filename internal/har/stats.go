package har

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
)

type StatsReport struct {
	Total   int      `json:"total"`
	Matched int      `json:"matched"`
	Metrics []Metric `json:"metrics"`
}

type Metric struct {
	Section     string `json:"section"`
	Name        string `json:"metric"`
	Count       int    `json:"count"`
	Description string `json:"description"`
}

type observation struct {
	destination
	req               *Request
	method, mime      string
	status            int
	request, response map[string]bool
}

func headerNames(names map[string]bool, headers []Header) {
	clear(names)
	for _, h := range headers {
		names[strings.ToLower(strings.TrimSpace(h.Name))] = true
	}
}

var commonMethods = []string{"GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"}

// Keep labels and explanations static. Each predicate contributes at most
// once per matching entry, even when a header occurs multiple times.
type metricRule struct {
	section, name, note string
	matches             func(*observation) bool
}

var metricRules = []metricRule{
	{"url", "https", "HTTPS URLs.", func(o *observation) bool { return o.scheme == "https" }},
	{"url", "http", "HTTP URLs.", func(o *observation) bool { return o.scheme == "http" }},
	{"url", "other_scheme", "URLs without an HTTP or HTTPS scheme, including scheme-relative URLs.", func(o *observation) bool { return o.scheme != "https" && o.scheme != "http" }},
	{"url", "explicit_port", "URLs with an explicit port, including default ports.", func(o *observation) bool { return o.port }},
	{"url", "empty_path", "URLs without a path, distinct from a slash.", func(o *observation) bool { return o.path == "" }},
	{"url", "root_path", "URLs whose escaped path is a single slash.", func(o *observation) bool { return o.path == "/" }},
	{"url", "escaped_path", "Normalized paths containing percent escapes, including encoded non-ASCII text.", func(o *observation) bool { return strings.Contains(o.path, "%") }},
	{"url", "query", "URLs with nonempty query text.", func(o *observation) bool { return o.query }},
	{"url", "query_list", "Requests with at least one HAR queryString item.", func(o *observation) bool { return len(o.req.Query) > 0 }},
	{"url", "query_mismatch", "Only one of URL query text and the HAR query list is nonempty.", func(o *observation) bool { return o.query != (len(o.req.Query) > 0) }},
	{"method", "get", "GET requests.", func(o *observation) bool { return o.method == "GET" }},
	{"method", "head", "HEAD requests.", func(o *observation) bool { return o.method == "HEAD" }},
	{"method", "post", "POST requests.", func(o *observation) bool { return o.method == "POST" }},
	{"method", "put", "PUT requests.", func(o *observation) bool { return o.method == "PUT" }},
	{"method", "patch", "PATCH requests.", func(o *observation) bool { return o.method == "PATCH" }},
	{"method", "delete", "DELETE requests.", func(o *observation) bool { return o.method == "DELETE" }},
	{"method", "options", "OPTIONS requests, including preflights.", func(o *observation) bool { return o.method == "OPTIONS" }},
	{"method", "missing_method", "Empty or whitespace-only request methods.", func(o *observation) bool { return o.method == "" }},
	{"method", "other_method", "Nonempty methods outside GET, HEAD, POST, PUT, PATCH, DELETE and OPTIONS.", func(o *observation) bool { return o.method != "" && !slices.Contains(commonMethods, o.method) }},
	{"method", "noncanonical_method", "Methods changed by trimming or uppercasing.", func(o *observation) bool { return o.method != o.req.Method }},
	{"status", "informational", "Informational responses (100–199).", func(o *observation) bool { return o.status/100 == 1 }},
	{"status", "success", "Successful HTTP responses (200–299).", func(o *observation) bool { return o.status/100 == 2 }},
	{"status", "redirect", "Redirection responses (300–399), including 304.", func(o *observation) bool { return o.status/100 == 3 }},
	{"status", "client_error", "Client errors (400–499).", func(o *observation) bool { return o.status/100 == 4 }},
	{"status", "server_error", "Server errors (500–599).", func(o *observation) bool { return o.status/100 == 5 }},
	{"status", "unknown", "Missing status or code outside 100–599.", func(o *observation) bool { return o.status < 100 || o.status > 599 }},
	{"status", "no_content", "204 No Content responses.", func(o *observation) bool { return o.status == 204 }},
	{"status", "partial_content", "206 Partial Content responses.", func(o *observation) bool { return o.status == 206 }},
	{"status", "not_modified", "304 Not Modified responses.", func(o *observation) bool { return o.status == 304 }},
	{"status", "unauthorized", "401 Unauthorized responses.", func(o *observation) bool { return o.status == 401 }},
	{"status", "forbidden", "403 Forbidden responses.", func(o *observation) bool { return o.status == 403 }},
	{"status", "not_found", "404 Not Found responses.", func(o *observation) bool { return o.status == 404 }},
	{"status", "range_error", "416 Range Not Satisfiable responses.", func(o *observation) bool { return o.status == 416 }},
	{"status", "rate_limited", "429 Too Many Requests responses.", func(o *observation) bool { return o.status == 429 }},
	{"status", "unavailable", "503 Service Unavailable responses.", func(o *observation) bool { return o.status == 503 }},
	{"status", "gateway_timeout", "504 Gateway Timeout responses.", func(o *observation) bool { return o.status == 504 }},
	{"body", "post_data", "Entries with a HAR postData object, even if empty.", func(o *observation) bool { return o.req.PostData != nil }},
	{"body", "empty_text", "Post data with empty or whitespace-only text.", func(o *observation) bool {
		return o.req.PostData != nil && strings.TrimSpace(o.req.PostData.Text) == ""
	}},
	{"body", "missing_mime", "Post data without a nonblank MIME type.", func(o *observation) bool { return o.req.PostData != nil && o.mime == "" }},
	{"body", "json", "Post data with a media type containing json, regardless of validity.", func(o *observation) bool { return strings.Contains(o.mime, "json") }},
	{"body", "form", "URL-encoded form post data.", func(o *observation) bool { return o.mime == "application/x-www-form-urlencoded" }},
	{"body", "multipart", "Multipart form post data.", func(o *observation) bool { return o.mime == "multipart/form-data" }},
	{"body", "text", "Post data with a text media type.", func(o *observation) bool { return strings.HasPrefix(o.mime, "text/") }},
	{"body", "get_body", "GET requests with nonblank post data text.", func(o *observation) bool {
		return o.method == "GET" && o.req.PostData != nil && strings.TrimSpace(o.req.PostData.Text) != ""
	}},
	{"request", "range", "Range requests, including byte range reads.", func(o *observation) bool { return o.request["range"] }},
	{"request", "if_range", "Requests with an If-Range validator.", func(o *observation) bool { return o.request["if-range"] }},
	{"request", "if_none_match", "Requests with If-None-Match.", func(o *observation) bool { return o.request["if-none-match"] }},
	{"request", "if_modified_since", "Requests with If-Modified-Since.", func(o *observation) bool { return o.request["if-modified-since"] }},
	{"request", "accept_encoding", "Requests declaring Accept-Encoding.", func(o *observation) bool { return o.request["accept-encoding"] }},
	{"request", "request_cache_control", "Requests with Cache-Control.", func(o *observation) bool { return o.request["cache-control"] }},
	{"request", "origin", "Requests with an Origin header.", func(o *observation) bool { return o.request["origin"] }},
	{"request", "preflight", "OPTIONS requests with Access-Control-Request-Method.", func(o *observation) bool { return o.method == "OPTIONS" && o.request["access-control-request-method"] }},
	{"response", "content_range", "Responses with Content-Range.", func(o *observation) bool { return o.response["content-range"] }},
	{"response", "accept_ranges", "Responses with Accept-Ranges, including none.", func(o *observation) bool { return o.response["accept-ranges"] }},
	{"response", "etag", "Responses with an ETag header.", func(o *observation) bool { return o.response["etag"] }},
	{"response", "last_modified", "Responses with Last-Modified.", func(o *observation) bool { return o.response["last-modified"] }},
	{"response", "content_encoding", "Responses with Content-Encoding.", func(o *observation) bool { return o.response["content-encoding"] }},
	{"response", "response_cache_control", "Responses with Cache-Control.", func(o *observation) bool { return o.response["cache-control"] }},
	{"response", "retry_after", "Responses with Retry-After.", func(o *observation) bool { return o.response["retry-after"] }},
	{"response", "location", "Responses with a Location header.", func(o *observation) bool { return o.response["location"] }},
}

func StatsSections() []string {
	var sections []string
	for _, r := range metricRules {
		if !slices.Contains(sections, r.section) {
			sections = append(sections, r.section)
		}
	}
	return sections
}

func Stats(f File, opts ReportOptions, section string) StatsReport {
	var rules []metricRule
	for _, r := range metricRules {
		if section == "" || section == r.section {
			rules = append(rules, r)
		}
	}
	rows := make([]Metric, len(rules))
	for i, r := range rules {
		rows[i] = Metric{Section: r.section, Name: r.name, Description: r.note}
	}
	o := observation{request: make(map[string]bool), response: make(map[string]bool)}
	matched := scanEntries(f, opts, func(entry *Entry, target destination) {
		o.destination = target
		o.req = &entry.Request
		o.status = entry.Response.Status
		o.method = strings.ToUpper(strings.TrimSpace(o.req.Method))
		o.mime = ""
		if post := o.req.PostData; post != nil && (section == "" || section == "body") {
			media, _, _ := strings.Cut(post.MimeType, ";")
			o.mime = strings.ToLower(strings.TrimSpace(media))
		}
		if section == "" || section == "request" {
			headerNames(o.request, o.req.Headers)
		}
		if section == "" || section == "response" {
			headerNames(o.response, entry.Response.Headers)
		}
		for i, r := range rules {
			if r.matches(&o) {
				rows[i].Count++
			}
		}
	})
	rows = slices.DeleteFunc(rows, func(row Metric) bool { return row.Count < opts.MinCount })
	if opts.Top > 0 {
		slices.SortStableFunc(rows, func(a, b Metric) int { return cmp.Compare(b.Count, a.Count) })
	}
	return StatsReport{Total: len(f.Log.Entries), Matched: matched, Metrics: rows[:opts.size(len(rows))]}
}

func FormatStatsText(s StatsReport) string {
	var b strings.Builder
	writeReportHeader(&b, s.Total, "", s.Matched)
	for _, row := range s.Metrics {
		fmt.Fprintf(&b, "- %s.%s (%d) %s\n", row.Section, row.Name, row.Count, row.Description)
	}
	return b.String()
}
