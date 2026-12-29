package main

import (
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
)

func (cli invocation) runQueueCompare(args []string) int {
	fs := cli.commandFlags("queue compare")
	baseline := fs.String("baseline", "", "earlier queue --json export file (required)")
	stdin := fs.Bool("stdin", false, "read the current export from standard input")
	filter := comparisonFilter{kind: "all", sortBy: "current"}
	registerChoice(fs, "kind", &filter.kind, comparisonKinds, "filter occurrence changes")
	registerChoice(fs, "sort-by", &filter.sortBy, comparisonSorts, "order rows before paging")
	fs.IntVar(&filter.minShift, "min-shift", 0, "minimum absolute position change among retained entries, zero disables")
	fs.IntVar(&filter.offset, "offset", 0, "skip matching rows")
	fs.IntVar(&filter.limit, "limit", 0, "maximum rows to display, zero for all")
	fs.Func("show-id", "match a podcast ID on either side", func(value string) error {
		filter.show = strings.ToLower(strings.TrimSpace(value))
		if filter.show == "" {
			return fmt.Errorf("provide a nonempty podcast UUID")
		}
		return nil
	})
	jsonOut := fs.Bool("json", false, "include whole-export totals and matching rows")
	plain := fs.Bool("plain", false, "write tab-separated changes")
	table := registerTable(fs)
	if ok, code := cli.parseFlagsOrExit(fs, args); !ok {
		return code
	}
	if *baseline == "" || (*stdin && fs.NArg() != 0) || (!*stdin && fs.NArg() != 1) {
		cli.errln("queue compare: supply --baseline before.json and either a current file or --stdin")
		return 2
	}
	if filter.minShift < 0 || filter.offset < 0 || filter.limit < 0 {
		cli.errln("queue compare: --min-shift, --offset and --limit must be nonnegative")
		return 2
	}
	if *jsonOut && *plain {
		cli.errln("queue compare: choose either --json or --plain")
		return 2
	}
	if err := table.selectRows(plain, *jsonOut); err != nil {
		cli.errf("%s: %v\n", fs.Name(), err)
		return 2
	}
	old, err := readQueueExport(*baseline, nil)
	if err != nil {
		cli.errf("queue compare: baseline: %v\n", err)
		return 1
	}
	var input io.Reader
	if *stdin {
		input = cli.stdin
	}
	current, err := readQueueExport(fs.Arg(0), input)
	if err != nil {
		cli.errf("queue compare: current: %v\n", err)
		return 1
	}
	report := compareExports(old, current, filter)
	if *jsonOut {
		return cli.renderJSON(fs.Name(), report)
	}
	if *plain {
		return cli.writeComparisonTable(table, report.Rows)
	}
	return cli.printComparison(report)
}

func optionalCell[T int | bool](p *T) string {
	if p == nil {
		return ""
	}
	return fmt.Sprint(*p)
}

func (cli commandHost) writeComparisonTable(t *tableOptions, rows []occurrenceChange) int {
	out := cli.checkedStdout()
	if err := t.writeHeader(out); err != nil {
		return cli.tableStatus(t, err)
	}
	for _, r := range rows {
		changes, _ := json.Marshal(r.Changes)
		if err := t.writeRow(out,
			r.State,
			optionalCell(r.OldPosition),
			optionalCell(r.NewPosition),
			optionalCell(r.Shift),
			optionalCell(r.RankShift),
			string(changes),
			strconv.Itoa(r.Copy),
			strconv.Itoa(r.OldCopies),
			strconv.Itoa(r.NewCopies),
			strconv.Itoa(r.CopyDelta),
			optionalCell(r.OldRank),
			optionalCell(r.NewRank),
			optionalCell(r.OldShowSize),
			optionalCell(r.NewShowSize),
			r.OldPublication,
			r.NewPublication,
			optionalCell(r.OldAudio),
			optionalCell(r.NewAudio),
			optionalCell(r.OldHasTime),
			optionalCell(r.NewHasTime),
		); err != nil {
			return cli.tableStatus(t, err)
		}
	}
	return cli.tableStatus(t, out.err)
}

func (cli commandHost) printComparison(r queueComparison) int {
	out := cli.checkedStdout()
	fmt.Fprintf(out, "Occurrences: %d → %d (%+d), %d added, %d removed, %d retained\n", r.BeforeTotal, r.AfterTotal, r.Net, r.Added, r.Removed, r.Retained)
	fmt.Fprintf(out, "Retained: %d earlier, %d later, %d at the same position, %d changed rank, %d with metadata changes\n", r.Earlier, r.Later, r.Stationary, r.RankChanged, r.MetadataChanged)
	fmt.Fprintf(out, "Showing %d of %d matching rows (positions in these exports only)\n", len(r.Rows), r.Matched)
	for _, row := range r.Rows {
		left, right := optionalCell(row.OldPosition), optionalCell(row.NewPosition)
		if left == "" {
			left = "-"
		}
		if right == "" {
			right = "-"
		}
		fmt.Fprintf(out, "%s → %s  %s  copy %d", left, right, row.State, row.Copy)
		if row.Shift != nil {
			fmt.Fprintf(out, "  shift %+d  rank shift %+d", *row.Shift, *row.RankShift)
		}
		if len(row.Changes) > 0 {
			fmt.Fprintf(out, "  changed %s", strings.Join(row.Changes, ", "))
		}
		fmt.Fprintln(out)
		if out.err != nil {
			break
		}
	}
	return cli.outputStatus("queue compare", out.err)
}
