package har

import (
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
)

type File struct {
	Log Log `json:"log"`
}

type Log struct {
	Entries []Entry `json:"entries"`
}

type Entry struct {
	Request  Request  `json:"request"`
	Response Response `json:"response"`
}

type Request struct {
	Method   string       `json:"method"`
	URL      string       `json:"url"`
	Headers  []Header     `json:"headers"`
	Cookies  []Cookie     `json:"cookies"`
	PostData *PostData    `json:"postData,omitempty"`
	Query    []QueryParam `json:"queryString,omitempty"`
}

type Header struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type Cookie struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type QueryParam struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type PostData struct {
	MimeType string `json:"mimeType"`
	Text     string `json:"text"`
}

type Response struct {
	Status  int      `json:"status"`
	Headers []Header `json:"headers"`
}

func ReadFile(path string) (File, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return File{}, err
	}
	return parseFile(b)
}

// Read accepts a single complete capture, with the same trailing-data
// checks as ReadFile.
func Read(r io.Reader) (File, error) {
	b, err := io.ReadAll(r)
	if err != nil {
		return File{}, err
	}
	return parseFile(b)
}

func parseFile(b []byte) (File, error) {
	var f File
	if err := json.Unmarshal(b, &f); err != nil {
		return File{}, fmt.Errorf("parse HAR: %w", err)
	}
	return f, nil
}

type Summary struct {
	HostFilter string          `json:"hostFilter"`
	Total      int             `json:"total"`
	Matched    int             `json:"matched"`
	Endpoints  []EndpointCount `json:"endpoints"`
}

type EndpointCount struct {
	Method string   `json:"method"`
	Host   string   `json:"host"`
	Path   string   `json:"path"`
	Count  int      `json:"count"`
	Hints  []string `json:"hints,omitempty"`
}

func Summarize(f File, opts ReportOptions) Summary {
	type endpoint struct{ method, host, path string }
	type counts struct {
		count int
		hints hintSet
	}
	groups := make(map[endpoint]*counts)
	filter := strings.TrimSpace(opts.Host)
	matched := scanRequests(f, opts, bodyScanner{skipVariables: true}, func(req *Request, target destination, body operation) {
		k := endpoint{strings.ToUpper(strings.TrimSpace(req.Method)), target.host, target.path}
		group := groups[k]
		if group == nil {
			group = &counts{}
			groups[k] = group
		}
		group.count++
		group.hints = group.hints.include(req, body)
	})
	out := make([]EndpointCount, 0, len(groups))
	for k, g := range groups {
		if g.count < opts.MinCount {
			continue
		}
		out = append(out, EndpointCount{Method: k.method, Host: k.host, Path: k.path, Count: g.count, Hints: g.hints.names()})
	}
	slices.SortFunc(out, func(a, b EndpointCount) int {
		if order := opts.rank(a.Count, b.Count); order != 0 {
			return order
		}
		if a.Host != b.Host {
			return cmp.Compare(a.Host, b.Host)
		}
		if a.Path != b.Path {
			return cmp.Compare(a.Path, b.Path)
		}
		return cmp.Compare(a.Method, b.Method)
	})

	return Summary{
		HostFilter: filter,
		Total:      len(f.Log.Entries),
		Matched:    matched,
		Endpoints:  out[:opts.size(len(out))],
	}
}

func writeReportHeader(b *strings.Builder, total int, hostFilter string, matched int) {
	b.WriteString("Total entries: ")
	b.WriteString(strconv.Itoa(total))
	b.WriteString("\nMatched")
	if hostFilter != "" {
		b.WriteString(" host ")
		b.WriteString(strconv.Quote(hostFilter))
	}
	b.WriteString(": ")
	b.WriteString(strconv.Itoa(matched))
	b.WriteByte('\n')
}

func FormatSummaryText(s Summary) string {
	var b strings.Builder
	b.Grow(64 + 32*len(s.Endpoints))
	writeReportHeader(&b, s.Total, s.HostFilter, s.Matched)
	if len(s.Endpoints) == 0 {
		return b.String()
	}
	b.WriteString("\nEndpoints:\n")
	for _, e := range s.Endpoints {
		b.WriteString("- ")
		b.WriteString(reportField(e.Host))
		b.WriteByte(' ')
		b.WriteString(reportField(e.Method))
		b.WriteByte(' ')
		b.WriteString(reportField(e.Path))
		if len(e.Hints) > 0 {
			b.WriteString(" [")
			writeCommaList(&b, e.Hints)
			b.WriteByte(']')
		}
		writeCount(&b, e.Count)
		b.WriteByte('\n')
	}
	return b.String()
}

// Quote ambiguous fields so names from a capture cannot split report rows.
func reportField(value string) string {
	for _, r := range value {
		if !strconv.IsPrint(r) || r == '"' || r == '\\' {
			return strconv.Quote(value)
		}
	}
	return value
}

func writeCommaList(b *strings.Builder, items []string) {
	for i, item := range items {
		if i > 0 {
			b.WriteByte(',')
		}
		if item == "" || strings.Contains(item, ",") {
			b.WriteString(strconv.Quote(item))
		} else {
			b.WriteString(reportField(item))
		}
	}
}

func writeCount(b *strings.Builder, count int) {
	b.WriteString(" (")
	b.WriteString(strconv.Itoa(count))
	b.WriteByte(')')
}
