package har

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// A zero filter includes every entry, even those without a response.
type StatusFilter struct {
	code, class int
	unknown     bool
}

func ParseStatus(s string) (StatusFilter, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "unknown" {
		return StatusFilter{unknown: true}, nil
	}
	if len(s) == 3 && s[0] >= '1' && s[0] <= '5' {
		if s[1:] == "xx" {
			return StatusFilter{class: int(s[0] - '0')}, nil
		}
		if n, err := strconv.Atoi(s); err == nil {
			return StatusFilter{code: n}, nil
		}
	}
	return StatusFilter{}, fmt.Errorf("use --status with an HTTP code (100-599), a class (1xx-5xx) or unknown")
}

func (filter StatusFilter) matches(status int) bool {
	switch {
	case filter.unknown:
		return status < 100 || status > 599
	case filter.code != 0:
		return filter.code == status
	case filter.class != 0:
		return status/100 == filter.class
	default:
		return true
	}
}

type HostReport struct {
	HostFilter string      `json:"hostFilter"`
	Total      int         `json:"total"`
	Matched    int         `json:"matched"`
	Hosts      []HostCount `json:"hosts"`
}

type HostCount struct {
	Host          string `json:"host"`
	Count         int    `json:"count"`
	Informational int    `json:"informational"`
	Success       int    `json:"success"`
	Redirect      int    `json:"redirect"`
	ClientError   int    `json:"clientError"`
	ServerError   int    `json:"serverError"`
	Unknown       int    `json:"unknown"`
}

func Hosts(f File, opts ReportOptions) HostReport {
	counts := make(map[string]*HostCount)
	matched := scanEntries(f, opts, func(entry *Entry, target destination) {
		row := counts[target.host]
		if row == nil {
			row = &HostCount{Host: strings.Clone(target.host)}
			counts[row.Host] = row
		}
		row.Count++
		switch entry.Response.Status / 100 {
		case 1:
			row.Informational++
		case 2:
			row.Success++
		case 3:
			row.Redirect++
		case 4:
			row.ClientError++
		case 5:
			row.ServerError++
		default:
			row.Unknown++
		}
	})
	rows := make([]HostCount, 0, len(counts))
	for _, row := range counts {
		if row.Count >= opts.MinCount {
			rows = append(rows, *row)
		}
	}
	slices.SortFunc(rows, func(a, b HostCount) int { return cmp.Or(opts.rank(a.Count, b.Count), cmp.Compare(a.Host, b.Host)) })
	return HostReport{HostFilter: strings.TrimSpace(opts.Host), Total: len(f.Log.Entries), Matched: matched, Hosts: rows[:opts.size(len(rows))]}
}

func FormatHostsText(s HostReport) string {
	var b strings.Builder
	writeReportHeader(&b, s.Total, s.HostFilter, s.Matched)
	if len(s.Hosts) > 0 {
		b.WriteString("\nHosts:\n")
	}
	for _, h := range s.Hosts {
		fmt.Fprintf(&b, "- %s (%d) 1xx=%d 2xx=%d 3xx=%d 4xx=%d 5xx=%d unknown=%d\n", reportField(h.Host), h.Count, h.Informational, h.Success, h.Redirect, h.ClientError, h.ServerError, h.Unknown)
	}
	return b.String()
}
