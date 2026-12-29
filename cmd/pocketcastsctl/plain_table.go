package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"slices"
	"strings"
)

type plainField struct{ name, note string }
type tableLayout struct {
	defaults int
	fields   []plainField
}

var (
	sampleCount   = plainField{"count", "Usable samples, including measured zeros."}
	sampleMissing = plainField{"missing", "Matched entries without a usable sample."}
	sampleZero    = plainField{"zero", "Usable samples equal to zero."}
	sampleMin     = plainField{"min", "Smallest measured value."}
	sampleMean    = plainField{"mean", "Arithmetic mean of usable samples."}
	sampleP50     = plainField{"p50", "Nearest-rank median, taking the lower middle sample for even counts."}
	sampleP75     = plainField{"p75", "Nearest-rank 75th percentile."}
	sampleP90     = plainField{"p90", "Nearest-rank 90th percentile."}
	sampleP95     = plainField{"p95", "Nearest-rank 95th percentile."}
	sampleP99     = plainField{"p99", "Nearest-rank 99th percentile."}
	sampleMax     = plainField{"max", "Largest measured value."}
)

var plainTables = map[string]tableLayout{
	"har timeline": {8, []plainField{
		{"key", "Start of the occupied UTC window in RFC3339 format, inclusive."},
		{"requests", "Number of requests starting in the window, including missing samples."},
		{"errors", "Combined client and server errors, excluding unknown status."},
		sampleCount,
		sampleMissing,
		sampleP50,
		sampleP95,
		sampleMax,
		sampleZero,
		sampleMin,
		sampleMean,
		sampleP75,
		sampleP90,
		sampleP99,
		{"hosts", "Distinct lowercased hostnames without ports."},
		{"paths", "Distinct escaped paths across hosts, excluding query strings."},
		{"methods", "Distinct nonblank HTTP verbs after trimming and uppercasing."},
		{"active_seconds", "UTC seconds with at least one request start."},
		{"peak_second", "Most request starts in a single UTC second."},
		{"informational", "Responses with status 100–199."},
		{"success", "Responses with status 200–299."},
		{"redirect", "Responses with status 300–399, including 304."},
		{"client_error", "Responses with status 400–499."},
		{"server_error", "Responses with status 500–599."},
		{"unknown", "Missing status or code outside 100–599."},
		{"partial_content", "HTTP 206 partial transfers."},
		{"not_modified", "HTTP 304 cache revalidations."},
		{"unauthorized", "HTTP 401 responses."},
		{"forbidden", "HTTP 403 responses."},
		{"not_found", "HTTP 404 responses."},
		{"range_error", "HTTP 416 range errors."},
		{"rate_limited", "HTTP 429 responses."},
		{"unavailable", "HTTP 503 responses."},
		{"gateway_timeout", "HTTP 504 responses."},
		{"get", "GET requests."},
		{"head", "HEAD requests."},
		{"post", "POST requests."},
		{"options", "OPTIONS requests, including preflights."},
		{"writes", "PUT, PATCH and DELETE requests."},
		{"other_method", "Nonblank methods outside GET, HEAD, POST, OPTIONS, PUT, PATCH and DELETE."},
		{"missing_method", "Requests with no nonblank method."},
	}},
	"queue inspect": {7, []plainField{
		{"area", "Indicator family accepted by --area."},
		{"metric", "Stable name accepted by --metric."},
		{"count", "Number of matched occurrences satisfying this indicator."},
		{"percent", "Percentage of matched occurrences, unavailable with no matches."},
		{"first", "First matching export position, unavailable at zero count."},
		{"last", "Last matching export position, unavailable at zero count."},
		{"positions", "First N matching export positions per --samples, empty by default."},
		{"description", "Definition of this indicator without original metadata."},
	}},
	"queue compare": {6, []plainField{
		{"state", "Added, removed or retained by normalized ID and occurrence number."},
		{"old_position", "One-based baseline position, null for additions."},
		{"new_position", "One-based current position, null for removals."},
		{"shift", "Current minus baseline position. Negative is earlier. Null unless retained."},
		{"rank_shift", "Position change among retained occurrences alone. Null unless retained."},
		{"changes", "Changed metadata fields on paired occurrences, in fixed order."},
		{"copy", "One-based occurrence number for this episode ID in export order."},
		{"old_copies", "Total occurrences of this ID in the baseline."},
		{"new_copies", "Total occurrences of this ID in the current export."},
		{"copy_delta", "Current minus baseline occurrence count for the episode ID."},
		{"old_rank", "Baseline rank after removing unmatched entries, null unless retained."},
		{"new_rank", "Current rank after removing additions, null unless retained."},
		{"old_show_size", "Baseline occurrences sharing this entry’s podcast ID, null for missing ID or entry."},
		{"new_show_size", "Current occurrences sharing this entry’s podcast ID, null for missing ID or entry."},
		{"old_publication", "Baseline date quality (dated, missing or invalid), empty for additions."},
		{"new_publication", "Current date quality (dated, missing or invalid), empty for removals."},
		{"old_audio", "Baseline audio URL presence, null for additions."},
		{"new_audio", "Current audio URL presence, null for removals."},
		{"old_has_time", "Usable baseline publication timestamp with time of day, null for additions."},
		{"new_has_time", "Usable current publication timestamp with time of day, null for removals."},
	}},
	"config sources": {4, []plainField{
		{"setting", "Stable name accepted by --setting."},
		{"source", "Selected layer or credential source before command flags. No availability check."},
		{"saved", "File presence for profile, absent, empty or set for saved fields, n/a for derived settings."},
		{"environment", "Variable name, even if inactive. Empty for saved-only settings."},
		{"description", "What this setting controls."},
	}},
	"har compare": {6, []plainField{
		{"section", "Indicator family shared with har stats."},
		{"metric", "Stable traffic indicator name."},
		{"before", "Count in the baseline capture."},
		{"after", "Count in the current capture."},
		{"delta", "Current count minus baseline count."},
		{"points", "Change in percentage points, unavailable when either side has no matches."},
		{"before_pct", "Baseline percentage of matched requests. Unavailable with no baseline matches."},
		{"after_pct", "Current percentage of matched requests. Unavailable with no current matches."},
		{"description", "Definition of this traffic indicator."},
		{"check", "Suggested follow-up when the count or share changes."},
	}},
	"har measures": {12, []plainField{
		{"key", "Group value or all. Host, path and method groups can expose captured text."},
		sampleCount,
		sampleMissing,
		sampleZero,
		sampleMin,
		sampleMean,
		sampleP50,
		sampleP75,
		sampleP90,
		sampleP95,
		sampleP99,
		sampleMax,
	}},
	"har stats": {3, []plainField{
		{"section", "Metric family, such as method or response."},
		{"metric", "Fixed metric name. Metrics may overlap."},
		{"count", "Matching entries satisfying this metric, counted once per entry."},
		{"description", "Definition of the metric, independent of capture contents."},
	}},
	"har statuses": {7, []plainField{
		{"status", "Three-digit HTTP code as text or unknown for a missing or invalid code."},
		{"count", "Matching entries in this status group."},
		{"hosts", "Distinct lowercase hostnames without ports."},
		{"methods", "Distinct nonempty methods after trimming and uppercasing."},
		{"paths", "Distinct escaped paths, ignoring query, host and method. The empty path counts."},
		{"host", "Hostname for --by-host groups, otherwise blank in plain output."},
		{"method", "Method for --by-method groups, blank in plain output if missing or not grouped."},
	}},
	"queue api periods": {15, []plainField{
		{"period", "UTC calendar group or missing, invalid or date_only. Date-only entries use date_only only for hourly grouping."},
		{"total", "Matching entries in this period, including repeated copies."},
		{"unique_episodes", "Distinct normalized episode IDs within this period."},
		{"repeated_entries", "Occurrences beyond the first per episode ID within this period."},
		{"shows", "Distinct nonblank podcast IDs in this period."},
		{"missing_show", "Entries without a podcast ID."},
		{"unplayed", "Entries without saved progress."},
		{"in_progress", "Entries with unambiguous saved progress."},
		{"conflicting_progress", "Entries with conflicting saved progress."},
		{"missing_audio_url", "Entries without a nonblank audio URL."},
		{"missing_published", "Entries with blank publication text."},
		{"first_position", "First original Up Next position in this period."},
		{"last_position", "Last original Up Next position in this period."},
		{"invalid_published", "Nonblank publication values that could not be parsed."},
		{"date_only", "Entries with a calendar date but no publication time."}}},
	"queue api repeats": {18, []plainField{
		{"uuid", "Full episode ID, using the spelling of the first matching copy."},
		{"total", "Matching copies on the selected page, always at least two."},
		{"repeated_entries", "Matching copies beyond the first on the page."},
		{"first_position", "First selected position in the original queue, starting at one."},
		{"last_position", "Last selected position in the original queue."},
		{"positions", "Array of original one-based positions of matching copies in queue order."},
		{"adjacent_pairs", "Consecutive pairs in the original queue. A run of three contributes two pairs."},
		{"longest_run", "Most matching copies in a row at consecutive original positions."},
		{"largest_gap", "Largest number of intervening entries between successive selected copies."},
		{"title_variants", "Distinct trimmed nonblank titles, preserving case."},
		{"shows", "Distinct nonblank podcast IDs across selected copies, ignoring case."},
		{"published_variants", "Distinct trimmed, nonblank publication strings before date parsing."},
		{"audio_variants", "Distinct trimmed nonblank audio URL strings without printing the URLs."},
		{"missing_show", "Selected copies without a podcast ID."},
		{"missing_audio_url", "Selected copies with no audio URL."},
		{"missing_published", "Selected copies with no publication text."},
		{"progress", "Full snapshot progress for the episode ID, either unplayed, in_progress or conflict."},
		{"saved_seconds", "Saved whole seconds, blank or null without unambiguous positive progress."}}},
	"queue api shows": {11, []plainField{
		{"podcast", "Podcast ID using the first matching spelling, or an empty string for entries without an ID."},
		{"total", "Entries in this group after paging, including repeats."},
		{"unique_episodes", "Distinct episode IDs within this group, ignoring case and outer whitespace."},
		{"repeated_entries", "Entries beyond the first occurrence of each episode in this group."},
		{"unplayed", "Entries without positive saved progress."},
		{"in_progress", "Entries with saved progress, including repeated occurrences."},
		{"conflicting_progress", "Entries with conflicting progress, excluded by both progress filters."},
		{"missing_audio_url", "Entries with no audio URL. Presence does not establish playability."},
		{"missing_published", "Entries with no publication text. Nonempty values are not validated."},
		{"first_position", "Original one-based position of the first matching entry in this group."},
		{"last_position", "Original one-based position of the last matching entry in this group."},
	}},
	"queue api ls": {4, []plainField{{"position", "Original one-based Up Next position, retained after filtering and paging."},
		{"title", "Display title with embedded tabs and line breaks collapsed."},
		{"id", "Display ID, expanded for ambiguous prefixes. Select uuid for a full episode ID."},
		{"date", "First ten characters of the trimmed publication value, or blank when missing."},
		{"uuid", "Full episode UUID with outer whitespace removed, suitable for an exact episode selector."},
		{"podcast", "Trimmed podcast ID for --show-id, blank when unavailable."},
		{"published", "Unshortened publication value, blank when unavailable."},
		{"progress", "Snapshot state for this episode ID: unplayed, in_progress or conflict."},
		{"saved_seconds", "Saved whole seconds. Blank or null without an undisputed positive position."},
		{"has_audio", "True when the entry supplies a nonblank audio URL. No URL is fetched or printed."},
		{"occurrences", "Total appearances of this episode ID in the full queue, before filtering or paging."},
		{"is_repeat", "True if the episode ID occurred earlier in the full queue."},
		{"first_position", "First one-based position for this episode ID across the entire queue."},
		{"last_position", "Last one-based position for this episode ID across the entire queue."},
		{"show_entries", "Entries sharing this podcast ID in the full queue. Blank or null for a missing ID."},
		{"publication_state", "Publication quality, either dated, invalid or missing."},
		{"published_day", "UTC publication date in YYYY-MM-DD format, blank without a parsed date."},
		{"published_month", "UTC year and month, blank without a parsed date."},
		{"published_year", "UTC calendar year, blank without a parsed date."},
		{"published_week", "ISO week-year and week in UTC, blank without a parsed date."},
		{"published_weekday", "UTC weekday name in English, blank without a parsed date."},
		{"published_quarter", "UTC year and quarter, blank without a parsed date."},
		{"published_hour", "UTC hour from 00 to 23, blank for date-only or unusable values."},
		{"is_first", "First appearance of this episode ID in the full queue, including singletons."},
		{"is_last", "Last appearance of this episode ID in the full queue, including singletons."},
		{"is_duplicate", "True for every copy of a repeated episode ID in the snapshot."},
		{"has_show", "True when a nonblank podcast ID was supplied."},
		{"has_time", "True for a parsed publication timestamp with a time of day."},
		{"position_from_end", "One-based position counting back from the end of the entire queue."},
		{"repeat_span", "Distance in positions between first and last occurrences, zero for singletons."},
	}},
	"queue ls": {3, []plainField{{"position", "Original one-based link position in the Web Player list."},
		{"title", "Trimmed link title or (untitled) for an empty title."},
		{"href", "Trimmed Web Player link, which can differ from an audio URL."}}},
	"har hosts": {8, []plainField{{"host", "Lowercase destination hostname, combining ports and schemes."},
		{"count", "All matching requests to the host, including unknown responses."},
		{"informational", "Count of HTTP 100 through 199 responses."},
		{"success", "Count of HTTP 200 through 299 responses."},
		{"redirect", "Count of HTTP 300 through 399 responses, including 304."},
		{"client_error", "Count of HTTP 400 through 499 responses."},
		{"server_error", "Count of HTTP 500 through 599 responses."},
		{"unknown", "Count with missing status or status outside 100 through 599."}}},
	"har summarize": {5, []plainField{{"host", "Lowercase endpoint hostname without the port."},
		{"method", "Normalized HTTP method."},
		{"path", "Escaped request path without the query."},
		{"count", "Requests to the same host, method and path after filtering."},
		{"hints", "JSON array of hint names, empty when none apply."}}},
	"har graphql": {5, []plainField{{"kind", "Either named for an operation or unnamed for a distinct path."},
		{"path", "Request path for the operation or unnamed group."},
		{"operation", "Operation name or a blank cell for unnamed requests."},
		{"count", "Requests for the named operation at this path, blank for unnamed paths."},
		{"variables", "JSON array of variable keys. Unnamed rows use an empty array."}}},
}

func (layout tableLayout) names() []string {
	names := make([]string, len(layout.fields))
	for i, f := range layout.fields {
		names[i] = f.name
	}
	return names
}

type tableOptions struct {
	header  bool
	jsonl   bool
	command string
	names   []string
	indices []int
}

func registerTable(fs *flag.FlagSet) *tableOptions {
	layout := plainTables[fs.Name()]
	names := layout.names()
	t := &tableOptions{command: fs.Name(), names: names[:layout.defaults]}
	fs.BoolVar(&t.jsonl, "jsonl", false, "write one JSON object per table row (supports --columns)")
	fs.BoolVar(&t.header, "header", false, "include column names on the first line (implies --plain)")
	fs.Func("columns", "choose comma-separated columns in output order (plain or --jsonl): "+strings.Join(names, ", "), func(raw string) error {
		selected := strings.Split(raw, ",")
		indices := make([]int, 0, len(selected))
		for i, name := range selected {
			name = strings.TrimSpace(name)
			idx := slices.Index(names, name)
			if idx < 0 {
				return fmt.Errorf("choose columns from %s", strings.Join(names, ", "))
			}
			if slices.Contains(indices, idx) {
				return fmt.Errorf("duplicate column %s", name)
			}
			selected[i] = name
			indices = append(indices, idx)
		}
		t.names, t.indices = selected, indices
		return nil
	})
	return t
}

func (t *tableOptions) enabled() bool { return t.jsonl || t.header || t.indices != nil }

func (t *tableOptions) selectRows(rows *bool, conflict bool) error {
	if t.jsonl && (*rows || t.header || conflict) {
		return fmt.Errorf("use --jsonl without --header or other output modes")
	}
	if !t.enabled() {
		return nil
	}
	if conflict {
		if t.header {
			return fmt.Errorf("use --header only with plain output")
		}
		return fmt.Errorf("use --columns with --plain or --jsonl")
	}
	*rows = true
	return nil
}

func (t *tableOptions) writeHeader(out *checkedWriter) error {
	if t.header {
		out.WriteString(strings.Join(t.names, "\t") + "\n")
	}
	return out.err
}

// Source cells follow the layout order, with opt-in fields last.
func (t *tableOptions) writeRow(out *checkedWriter, cells ...string) error {
	return t.writeSelected(out, func(i int) string { return cells[t.sourceIndex(i)] })
}

func (t *tableOptions) writeSelected(out *checkedWriter, cell func(int) string) error {
	if t.jsonl {
		row := make(map[string]any, len(t.names))
		for i, name := range t.names {
			value := cell(i)
			switch columnType(t.command, name) {
			case "boolean":
				row[name] = value == "true"
			case "boolean|null":
				if value == "" {
					row[name] = nil
				} else {
					row[name] = value == "true"
				}
			case "array":
				row[name] = json.RawMessage(value)
			case "number", "number|null":
				if value == "" {
					row[name] = nil
				} else {
					row[name] = json.Number(value)
				}
			default:
				row[name] = value
			}
		}
		if err := json.NewEncoder(out).Encode(row); err != nil {
			if out.err == nil {
				out.err = err
			}
			return err
		}
		return nil
	}
	var b strings.Builder
	for i := range t.names {
		if i > 0 {
			b.WriteByte('\t')
		}
		b.WriteString(cell(i))
	}
	b.WriteByte('\n')
	_, err := out.WriteString(b.String())
	return err
}

func (t *tableOptions) sourceIndex(i int) int {
	if t.indices != nil {
		return t.indices[i]
	}
	return i
}

func columnType(command, name string) string {
	if command == "queue compare" {
		switch name {
		case "copy", "old_copies", "new_copies", "copy_delta":
			return "number"
		case "old_position", "new_position", "shift", "rank_shift", "old_rank", "new_rank", "old_show_size", "new_show_size":
			return "number|null"
		case "old_audio", "new_audio", "old_has_time", "new_has_time":
			return "boolean|null"
		case "changes":
			return "array"
		default:
			return "string"
		}
	}
	switch name {
	case "requests", "errors", "active_seconds", "peak_second", "partial_content", "not_modified", "unauthorized", "forbidden", "not_found", "range_error", "rate_limited", "unavailable", "gateway_timeout", "get", "head", "post", "options", "writes", "other_method", "missing_method":
		return "number"
	case "before", "after", "delta", "date_only", "audio_variants", "missing_show", "invalid_published", "shows", "adjacent_pairs", "longest_run", "largest_gap", "title_variants", "published_variants", "missing", "zero", "position_from_end", "repeat_span":
		return "number"
	case "percent", "first", "last", "before_pct", "after_pct", "points", "min", "mean", "p50", "p75", "p90", "p95", "p99", "max", "saved_seconds", "show_entries":
		return "number|null"
	case "is_repeat", "has_audio", "is_first", "is_last", "is_duplicate", "has_show", "has_time":
		return "boolean"
	case "positions", "hints", "variables":
		return "array"
	case "count":
		if command == "har graphql" {
			return "number|null"
		}
		return "number"
	case "occurrences", "position", "hosts", "methods", "paths", "informational", "success", "redirect", "client_error", "server_error", "unknown",
		"total", "unique_episodes", "repeated_entries", "unplayed", "in_progress", "conflicting_progress", "missing_audio_url", "missing_published", "first_position", "last_position":
		return "number"
	default:
		return "string"
	}
}

func (cli commandHost) tableStatus(table *tableOptions, err error) int {
	if table.jsonl {
		return cli.outputStatus(table.command, err)
	}
	return cli.plainStatus(table.command, err)
}
