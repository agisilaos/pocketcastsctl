package main

import (
	"encoding/json"
	"slices"
	"strconv"

	"pocketcastsctl/internal/har"
)

type harOutput struct {
	cli         commandHost
	table       *tableOptions
	out         *checkedWriter
	json, plain bool
}

func renderHAR[T any](dest harOutput, report T, rows func(*checkedWriter, T) error, text func(T) string) int {
	if dest.json {
		return dest.cli.renderJSON(dest.table.command, report)
	}
	if dest.plain {
		return dest.cli.tableStatus(dest.table, rows(dest.out, report))
	}
	dest.out.WriteString(text(report))
	return dest.cli.outputStatus(dest.table.command, dest.out.err)
}

func (t *tableOptions) writeMetricRows(out *checkedWriter, sum har.StatsReport) error {
	for _, r := range sum.Metrics {
		if err := t.writeRow(out, r.Section, r.Name, strconv.Itoa(r.Count), r.Description); err != nil {
			return err
		}
	}
	return nil
}

func (t *tableOptions) writeStatusRows(out *checkedWriter, sum har.StatusReport) error {
	for _, r := range sum.Statuses {
		if err := t.writeRow(out, r.Status, strconv.Itoa(r.Count), strconv.Itoa(r.Hosts), strconv.Itoa(r.Methods), strconv.Itoa(r.Paths), displayField(r.Host), displayField(r.Method)); err != nil {
			return err
		}
	}
	return nil
}

func (t *tableOptions) writeHostRows(out *checkedWriter, sum har.HostReport) error {
	for _, h := range sum.Hosts {
		if err := t.writeRow(out, displayField(h.Host), strconv.Itoa(h.Count), strconv.Itoa(h.Informational), strconv.Itoa(h.Success), strconv.Itoa(h.Redirect), strconv.Itoa(h.ClientError), strconv.Itoa(h.ServerError), strconv.Itoa(h.Unknown)); err != nil {
			return err
		}
	}
	return nil
}

// Array cells keep commas and control characters unambiguous in any position.
func (t *tableOptions) writeEndpointRows(out *checkedWriter, sum har.Summary) error {
	include := slices.Contains(t.names, "hints")
	for _, ep := range sum.Endpoints {
		if err := t.writeRow(out, displayField(ep.Host), displayField(ep.Method), displayField(ep.Path), strconv.Itoa(ep.Count), namesCell(include, ep.Hints)); err != nil {
			return err
		}
	}
	return nil
}

func (t *tableOptions) writeGraphQLRows(out *checkedWriter, sum har.GraphQLOpsSummary) error {
	include := slices.Contains(t.names, "variables")
	for _, op := range sum.Ops {
		if err := t.writeRow(out, "named", displayField(op.Path), displayField(op.OperationName), strconv.Itoa(op.Count), namesCell(include, op.VariableKeys)); err != nil {
			return err
		}
	}
	for _, hit := range sum.Unknown {
		if err := t.writeRow(out, "unnamed", displayField(hit.Path), "", "", "[]"); err != nil {
			return err
		}
	}
	return nil
}

func namesCell(include bool, names []string) string {
	if !include || len(names) == 0 {
		return "[]"
	}
	data, _ := json.Marshal(names) // A slice of strings always encodes.
	return string(data)
}
