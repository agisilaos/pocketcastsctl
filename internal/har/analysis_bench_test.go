package har

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
)

func BenchmarkCapture(b *testing.B) {
	for _, n := range []int{100, 1000, 4000} {
		for _, width := range []int{4, n} {
			f := File{}
			for i := 0; i < n; i++ {
				body := fmt.Sprintf(`{"operationName":"Episodes","variables":{"key%d":%d}}`, i%width, i)
				f.Log.Entries = append(f.Log.Entries, Entry{Request: Request{URL: "https://example.org/graphql", Method: "POST", PostData: &PostData{MimeType: "application/json", Text: body}}})
			}
			path := b.TempDir() + "/test.har"
			data, err := json.Marshal(f)
			if err != nil {
				b.Fatal(err)
			}
			if err := os.WriteFile(path, data, 0600); err != nil {
				b.Fatal(err)
			}
			for _, disk := range []bool{false, true} {
				b.Run(fmt.Sprintf("n%d/keys%d/file%t", n, width, disk), func(b *testing.B) {
					var s GraphQLOpsSummary
					for b.Loop() {
						if disk {
							var err error
							s, err = GraphQLOpsFile(path, GraphQLOpsOptions{})
							if err != nil {
								b.Fatal(err)
							}
						} else {
							s = GraphQLOps(f, GraphQLOpsOptions{})
						}
					}
					if s.Matched != n || len(s.Ops) != 1 || s.Ops[0].Count != n || len(s.Ops[0].VariableKeys) != width {
						b.Fatal(s)
					}
				})
			}
		}
	}
}

// Mixed traffic includes distinct URLs, filtered hosts, GETs and nested JSON.
func BenchmarkMixed(b *testing.B) {
	for _, n := range []int{10, 1000} {
		f := File{}
		for i := range n {
			r := Request{Method: "GET", URL: fmt.Sprintf("https://api.example.org/feed/%d?page=%d", i%12, i)}
			switch i % 4 {
			case 0:
				r.URL = "https://other.example.net/"
			case 1:
				r.Method = "POST"
				r.PostData = &PostData{MimeType: "application/json", Text: fmt.Sprintf(`{"query":"query Feed { feed }","operationName":"Feed","variables":{"id":%d,"filter":{"tags":["news"]}}}`, i)}
			case 2:
				r.Headers = []Header{{Name: "Authorization"}, {Name: "Cookie"}}
			}
			f.Log.Entries = append(f.Log.Entries, Entry{Request: r})
		}
		b.Run(fmt.Sprintf("GraphQL/%d", n), func(b *testing.B) {
			for b.Loop() {
				GraphQLOps(f, GraphQLOpsOptions{Host: "example.org"})
			}
		})
		b.Run(fmt.Sprintf("Summary/%d", n), func(b *testing.B) {
			for b.Loop() {
				Summarize(f, SummarizeOptions{Host: "example.org"})
			}
		})
	}
}

func BenchmarkDuplicateVariables(b *testing.B) {
	f := graphqlCapture(`{"operationName":"A","variables":{` + strings.Repeat(`"x":0,`, 65536) + `"x":0}}`)
	for b.Loop() {
		GraphQLOps(f, GraphQLOpsOptions{})
	}
}

func BenchmarkEscapedQueries(b *testing.B) {
	var f File
	for i := range 1000 {
		body := fmt.Sprintf(`{"operationName":"Feed","query":"query Feed {\n feed\n}","variables":{"id":%d}}`, i)
		f.Log.Entries = append(f.Log.Entries, graphqlCapture(body).Log.Entries[0])
	}
	for b.Loop() {
		GraphQLOps(f, GraphQLOpsOptions{})
	}
}
