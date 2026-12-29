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

var plainTables = map[string]tableLayout{
	"har measures": {12, []plainField{
		{"key", "Group value or all. Host, path and method groups can expose captured text."},
		{"count", "Usable samples, including measured zeros."},
		{"missing", "Matched entries without a usable sample."},
		{"zero", "Usable samples equal to zero."},
		{"min", "Smallest measured value."},
		{"mean", "Arithmetic mean of usable samples."},
		{"p50", "Nearest-rank median, taking the lower middle sample for even counts."},
		{"p75", "Nearest-rank 75th percentile."},
		{"p90", "Nearest-rank 90th percentile."},
		{"p95", "Nearest-rank 95th percentile."},
		{"p99", "Nearest-rank 99th percentile."},
		{"max", "Largest measured value."},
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
		{"has_title", "True when the entry supplies a nonblank title before display fallback."},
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
	switch name {
	case "missing", "zero", "position_from_end", "repeat_span":
		return "number"
	case "min", "mean", "p50", "p75", "p90", "p95", "p99", "max", "saved_seconds", "show_entries":
		return "number|null"
	case "is_repeat", "has_audio", "is_first", "is_last", "is_duplicate", "has_show", "has_title":
		return "boolean"
	case "hints", "variables":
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
