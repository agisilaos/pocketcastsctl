package har

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

type StatusGrouping struct {
	ByHost   bool `json:"byHost"`
	ByMethod bool `json:"byMethod"`
}

type StatusReport struct {
	HostFilter string `json:"hostFilter"`
	Total      int    `json:"total"`
	Matched    int    `json:"matched"`
	StatusGrouping
	Statuses []StatusCount `json:"statuses"`
}

type StatusCount struct {
	Status  string `json:"status"`
	Count   int    `json:"count"`
	Hosts   int    `json:"hosts"`
	Methods int    `json:"methods"`
	Paths   int    `json:"paths"`
	Host    string `json:"host,omitempty"`
	Method  string `json:"method,omitempty"`
}

func Statuses(f File, opts ReportOptions, group StatusGrouping) StatusReport {
	type key struct {
		code         int
		host, method string
	}
	type counts struct {
		total                 int
		hosts, methods, paths map[string]struct{}
	}
	groups := make(map[key]*counts)
	matched := scanEntries(f, opts, func(entry *Entry, target destination) {
		k := key{code: entry.Response.Status}
		if k.code < 100 || k.code > 599 {
			k.code = 0
		}
		method := strings.ToUpper(strings.TrimSpace(entry.Request.Method))
		if group.ByHost {
			k.host = target.host
		}
		if group.ByMethod {
			k.method = method
		}
		g := groups[k]
		if g == nil {
			g = &counts{hosts: make(map[string]struct{}), methods: make(map[string]struct{}), paths: make(map[string]struct{})}
			groups[k] = g
		}
		g.total++
		g.hosts[target.host] = struct{}{}
		if method != "" {
			g.methods[method] = struct{}{}
		}
		g.paths[target.path] = struct{}{}
	})
	rows := make([]StatusCount, 0, len(groups))
	for k, g := range groups {
		if g.total < opts.MinCount {
			continue
		}
		status := "unknown"
		if k.code != 0 {
			status = strconv.Itoa(k.code)
		}
		rows = append(rows, StatusCount{Status: status, Count: g.total, Hosts: len(g.hosts), Methods: len(g.methods), Paths: len(g.paths), Host: strings.Clone(k.host), Method: k.method})
	}
	slices.SortFunc(rows, func(a, b StatusCount) int {
		return cmp.Or(opts.rank(a.Count, b.Count), cmp.Compare(a.Status, b.Status), cmp.Compare(a.Host, b.Host), cmp.Compare(a.Method, b.Method))
	})
	return StatusReport{HostFilter: strings.TrimSpace(opts.Host), Total: len(f.Log.Entries), Matched: matched, StatusGrouping: group, Statuses: rows[:opts.size(len(rows))]}
}

func FormatStatusesText(s StatusReport) string {
	var b strings.Builder
	writeReportHeader(&b, s.Total, s.HostFilter, s.Matched)
	if len(s.Statuses) > 0 {
		b.WriteString("\nHTTP statuses:\n")
	}
	for _, row := range s.Statuses {
		fmt.Fprintf(&b, "- %s (%d)", row.Status, row.Count)
		if s.ByHost {
			fmt.Fprintf(&b, " host=%s", reportField(row.Host))
		}
		if s.ByMethod {
			fmt.Fprintf(&b, " method=%s", reportField(row.Method))
		}
		fmt.Fprintf(&b, " hosts=%d methods=%d paths=%d\n", row.Hosts, row.Methods, row.Paths)
	}
	return b.String()
}
