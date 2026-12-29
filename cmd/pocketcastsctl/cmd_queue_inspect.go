package main

import (
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
)

var inspectionAreas, inspectionMetrics = inspectionChoices()

func inspectionChoices() ([]string, []string) {
	var areas, metrics []string
	seen := map[string]bool{}
	for _, r := range inspectionRules {
		if !seen[r.area] {
			areas = append(areas, r.area)
			seen[r.area] = true
		}
		metrics = append(metrics, r.name)
	}
	return areas, metrics
}

func (cli invocation) runQueueInspect(args []string) int {
	fs := cli.commandFlags("queue inspect")
	var opts inspectionOptions
	stdin := fs.Bool("stdin", false, "read a queue --json export from standard input")
	registerChoice(fs, "area", &opts.area, inspectionAreas, "inspect one family of indicators")
	registerChoice(fs, "metric", &opts.metric, inspectionMetrics, "select one indicator")
	fs.IntVar(&opts.samples, "samples", 0, "show up to N example positions per metric")
	fs.IntVar(&opts.minCount, "min-count", 0, "minimum number of matching occurrences")
	fs.IntVar(&opts.top, "top", 0, "rank by count and keep the first N indicators")
	fs.Func("show-id", "count only occurrences for this podcast ID", func(value string) error {
		opts.show = strings.ToLower(strings.TrimSpace(value))
		if opts.show == "" {
			return fmt.Errorf("provide a nonempty podcast UUID")
		}
		return nil
	})
	jsonOut := fs.Bool("json", false, "write an inspection report with totals")
	plain := fs.Bool("plain", false, "write tab-separated indicators")
	table := registerTable(fs)
	if ok, code := cli.parseFlagsOrExit(fs, args); !ok {
		return code
	}
	if (*stdin && fs.NArg() != 0) || (!*stdin && fs.NArg() != 1) {
		cli.errln("queue inspect: supply one export file or --stdin")
		return 2
	}
	if opts.samples < 0 || opts.minCount < 0 || opts.top < 0 {
		cli.errln("queue inspect: --samples, --min-count and --top must be nonnegative")
		return 2
	}
	if opts.area != "" && opts.metric != "" {
		for _, r := range inspectionRules {
			if r.name == opts.metric && r.area != opts.area {
				cli.errf("queue inspect: %s belongs to --area %s\n", r.name, r.area)
				return 2
			}
		}
	}
	if *jsonOut && *plain {
		cli.errln("queue inspect: choose either --json or --plain")
		return 2
	}
	if err := table.selectRows(plain, *jsonOut); err != nil {
		cli.errf("%s: %v\n", fs.Name(), err)
		return 2
	}
	var input io.Reader
	if *stdin {
		input = cli.stdin
	}
	q, err := readQueueExport(fs.Arg(0), input)
	if err != nil {
		cli.errf("queue inspect: %v\n", err)
		return 1
	}
	report := inspectQueue(q, opts)
	if *jsonOut {
		return cli.renderJSON(fs.Name(), report)
	}
	if *plain {
		return cli.writeInspectionTable(table, report.Rows)
	}
	return cli.printInspection(report)
}

func (cli commandHost) writeInspectionTable(table *tableOptions, rows []inspectionRow) int {
	out := cli.checkedStdout()
	if err := table.writeHeader(out); err != nil {
		return cli.tableStatus(table, err)
	}
	for _, row := range rows {
		percent := ""
		if row.Percent != nil {
			percent = strconv.FormatFloat(*row.Percent, 'f', -1, 64)
		}
		positions, _ := json.Marshal(row.Positions)
		if err := table.writeRow(out, row.Area, row.Metric, strconv.Itoa(row.Count), percent, optionalCell(row.First), optionalCell(row.Last), string(positions), row.Description); err != nil {
			return cli.tableStatus(table, err)
		}
	}
	return cli.tableStatus(table, out.err)
}

func (cli commandHost) printInspection(r inspectionReport) int {
	out := cli.checkedStdout()
	fmt.Fprintf(out, "Occurrences inspected: %d of %d (export positions only)\n", r.Matched, r.Total)
	if len(r.Rows) == 0 {
		fmt.Fprintln(out, "No indicators met the count threshold.")
	}
	for _, row := range r.Rows {
		fmt.Fprintf(out, "%s.%s  %d", row.Area, row.Metric, row.Count)
		if row.Percent != nil {
			fmt.Fprintf(out, " (%.2f%%)", *row.Percent)
		}
		if len(row.Positions) > 0 {
			fmt.Fprintf(out, "  positions %v", row.Positions)
		}
		fmt.Fprintf(out, "\n  %s\n", row.Description)
		if out.err != nil {
			break
		}
	}
	return cli.outputStatus("queue inspect", out.err)
}
