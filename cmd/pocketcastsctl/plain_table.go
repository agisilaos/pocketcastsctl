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
	"queue shows": {9, []plainField{
		{"podcast", "Podcast ID using the first matching spelling, or an empty string for entries without an ID."},
		{"total", "Matching entries for this podcast."},
		{"unplayed", "Entries without positive saved progress."},
		{"in_progress", "Entries with saved progress."},
		{"conflicting_progress", "Entries with conflicting progress, excluded by both progress filters."},
		{"missing_audio_url", "Entries with no audio URL. Presence does not establish playability."},
		{"missing_published", "Entries with no publication text. Nonempty values are not validated."},
		{"first_position", "Original one-based position of the first matching entry in this group."},
		{"last_position", "Original one-based position of the last matching entry in this group."},
	}},
	"queue": {4, []plainField{{"position", "Original one-based Up Next position, retained after filtering and paging."},
		{"title", "Display title with embedded tabs and line breaks collapsed."},
		{"id", "Display ID, expanded for ambiguous prefixes. Select uuid for a full episode ID."},
		{"date", "First ten characters of the trimmed publication value, or blank when missing."},
		{"uuid", "Full episode UUID with outer whitespace removed, suitable for an exact episode selector."},
		{"podcast", "Trimmed podcast ID for --show-id, blank when unavailable."},
		{"published", "Unshortened publication value, blank when unavailable."},
		{"progress", "Snapshot state for this episode ID: unplayed, in_progress or conflict."},
		{"saved_seconds", "Saved whole seconds. Blank or null without an undisputed positive position."},
		{"has_audio", "True when the entry supplies a nonblank audio URL. No URL is fetched or printed."},
		{"show_entries", "Entries sharing this podcast ID in the full queue. Blank or null for a missing ID."},
		{"publication_state", "Publication quality, either dated, invalid or missing."},
		{"published_day", "UTC publication date in YYYY-MM-DD format, blank without a parsed date."},
		{"published_month", "UTC year and month, blank without a parsed date."},
		{"published_year", "UTC calendar year, blank without a parsed date."},
		{"published_week", "ISO week-year and week in UTC, blank without a parsed date."},
		{"published_weekday", "UTC weekday name in English, blank without a parsed date."},
		{"published_quarter", "UTC year and quarter, blank without a parsed date."},
		{"published_hour", "UTC hour from 00 to 23, blank for date-only or unusable values."},
		{"has_show", "True when a nonblank podcast ID was supplied."},
		{"has_time", "True for a parsed publication timestamp with a time of day."},
		{"position_from_end", "One-based position counting back from the end of the entire queue."},
	}},
}

func (layout tableLayout) names() []string {
	names := make([]string, len(layout.fields))
	for i, f := range layout.fields {
		names[i] = f.name
	}
	return names
}

type tableOptions struct {
	header   bool
	jsonl    bool
	command  string
	names    []string
	selected bool
}

func registerTable(fs *flag.FlagSet) *tableOptions {
	layout := plainTables[fs.Name()]
	names := layout.names()
	t := &tableOptions{command: fs.Name(), names: names[:layout.defaults]}
	fs.BoolVar(&t.jsonl, "jsonl", false, "write one JSON object per table row (supports --columns)")
	fs.BoolVar(&t.header, "header", false, "include column names on the first line (implies --plain)")
	fs.Func("columns", "choose comma-separated columns in output order (plain or --jsonl): "+strings.Join(names, ", "), func(raw string) error {
		selected := strings.Split(raw, ",")
		for i, name := range selected {
			name = strings.TrimSpace(name)
			if !slices.Contains(names, name) {
				return fmt.Errorf("choose columns from %s", strings.Join(names, ", "))
			}
			if slices.Contains(selected[:i], name) {
				return fmt.Errorf("duplicate column %s", name)
			}
			selected[i] = name
		}
		t.names, t.selected = selected, true
		return nil
	})
	return t
}

func (t *tableOptions) enabled() bool { return t.jsonl || t.header || t.selected }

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

// A writer belongs to one report. Its columns are fixed and every JSON
// cell is assigned before encoding, including nulls for missing values.
type tableWriter struct {
	out          *checkedWriter
	names, kinds []string
	row          map[string]any
	encoder      *json.Encoder
	line         []byte
}

func (t *tableOptions) writer(out *checkedWriter) tableWriter {
	w := tableWriter{out: out, names: t.names}
	if t.jsonl {
		w.row = make(map[string]any, len(t.names))
		w.encoder = json.NewEncoder(out)
		w.kinds = make([]string, len(t.names))
		for i, name := range t.names {
			w.kinds[i] = columnType(t.command, name)
		}
	}
	return w
}

func (w *tableWriter) writeRow(cell func(string) string) error {
	out := w.out
	if w.encoder != nil {
		row := w.row
		for i, name := range w.names {
			value := cell(name)
			switch w.kinds[i] {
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
		if err := w.encoder.Encode(row); err != nil {
			if out.err == nil {
				out.err = err
			}
			return err
		}
		return nil
	}
	line := w.line[:0]
	for i, name := range w.names {
		if i > 0 {
			line = append(line, '\t')
		}
		line = append(line, cell(name)...)
	}
	w.line = append(line, '\n')
	_, err := out.Write(w.line)
	return err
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
	case "before", "after", "delta", "date_only", "audio_variants", "missing_show", "invalid_published", "shows", "adjacent_pairs", "longest_run", "largest_gap", "title_variants", "published_variants", "missing", "zero", "position_from_end":
		return "number"
	case "percent", "first", "last", "before_pct", "after_pct", "points", "min", "mean", "p50", "p75", "p90", "p95", "p99", "max", "saved_seconds", "show_entries":
		return "number|null"
	case "has_audio", "has_show", "has_time":
		return "boolean"
	case "positions", "hints", "variables":
		return "array"
	case "count":
		return "number"
	case "position", "hosts", "methods", "paths", "informational", "success", "redirect", "client_error", "server_error", "unknown",
		"total", "unplayed", "in_progress", "conflicting_progress", "missing_audio_url", "missing_published", "first_position", "last_position":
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
