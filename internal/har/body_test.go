package har

import (
	"encoding/json"
	"reflect"
	"sort"
	"strings"
	"testing"
)

func graphqlCapture(bodies ...string) File {
	var f File
	for _, text := range bodies {
		f.Log.Entries = append(f.Log.Entries, Entry{Request: Request{URL: "https://example.org/graphql", PostData: &PostData{MimeType: "application/json", Text: text}}})
	}
	return f
}

func TestVariableKeyPresence(t *testing.T) {
	const missing = `{"operationName":"A"}`
	const empty = `{"operationName":"A","variables":{}}`
	const populated = `{"operationName":"A","variables":{"id":1}}`
	for _, tc := range []struct {
		bodies []string
		want   []string
	}{
		{[]string{missing, empty}, nil},
		{[]string{empty, missing}, []string{}},
		{[]string{missing, populated, empty}, []string{"id"}},
		{[]string{populated, empty, populated}, []string{"id"}},
	} {
		got := GraphQLOps(graphqlCapture(tc.bodies...), GraphQLOpsOptions{})
		if len(got.Ops) != 1 || got.Ops[0].Count != len(tc.bodies) || !reflect.DeepEqual(got.Ops[0].VariableKeys, tc.want) {
			t.Fatalf("bodies %q: got %#v, want keys %#v", tc.bodies, got, tc.want)
		}
	}
}

// Compare public results against the original encoding/json map semantics.
func FuzzGraphQLReport(f *testing.F) {
	for _, s := range []string{
		`{"operationName":" Get ","variables":{"z":[{"nested":true}],"a":"}:","a":0}}`,
		`{"operationName":"A","variables":{"ignore":1},"variables":{"id":2}}`,
		`{"operationName":"A","variables":{},"variables":false}`,
		`{"operationName":"A","operationName":null,"query":"{ viewer }"}`,
		`{"operationName":"A","extra":1e999}`,
		`{"operationName":"A","variables":{"id":-0.1e-3,"sub":{"x":1}},"extra":{"secret":1}}`,
		`{"operation\u004eame":"A","variables":{"\u0061":1}}`,
		`{"query":" \n\t","operationName":null}`,
		`{"query":"x\\\"x","operationName":"A\uD83D\uDE80","variables":{"a\"b":1,"\\":2}}`,
		`{"operationName":"old","operation\u004eame":" new ","variables":{"id":1,"\u0069d":2}}`,
		`{"query":"\n","variables":{"x":"\\"},"extra":1e999}`,
		`{"operationName":"A"} trailing`,
		"{\"operationName\":\"\xff\"}",
		" \n{ \"query\" : \"x\" }",
		`[{"operationName":"A"}]`,
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, text string) {
		var body map[string]any
		if json.Unmarshal([]byte(text), &body) != nil {
			body = nil
		}
		name, _ := body["operationName"].(string)
		query, _ := body["query"].(string)
		want := GraphQLOpsSummary{Total: 1, Matched: 1, Ops: []GraphQLOp{}}
		if strings.TrimSpace(name) != "" {
			op := GraphQLOp{OperationName: name, Path: "/graphql", Count: 1}
			if vars, ok := body["variables"].(map[string]any); ok {
				op.VariableKeys = []string{}
				for k := range vars {
					op.VariableKeys = append(op.VariableKeys, k)
				}
				sort.Strings(op.VariableKeys)
			}
			want.Ops = append(want.Ops, op)
		} else if strings.TrimSpace(query) != "" {
			want.Unknown = []GraphQLHit{{Path: "/graphql"}}
		}
		capture := graphqlCapture(text)
		hints := []string{"json"}
		if len(want.Ops)+len(want.Unknown) > 0 {
			hints = []string{"graphql", "json"}
		}
		summary := Summarize(capture, SummarizeOptions{})
		if len(summary.Endpoints) != 1 || !reflect.DeepEqual(summary.Endpoints[0].Hints, hints) {
			t.Fatalf("summary %#v, want hints %v", summary, hints)
		}
		got := GraphQLOps(capture, GraphQLOpsOptions{})
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %#v, want %#v", got, want)
		}
	})
}

func TestDuplicateVariableNames(t *testing.T) {
	small := graphqlCapture(`{"operationName":"A","variables":{"x":0}}`)
	large := graphqlCapture(`{"operationName":"A","variables":{` + strings.Repeat(`"x":0,`, 65536) + `"x":0}}`)
	want := GraphQLOps(small, GraphQLOpsOptions{})
	if got := GraphQLOps(large, GraphQLOpsOptions{}); !reflect.DeepEqual(got, want) {
		t.Fatalf("duplicate keys changed report: %#v", got)
	}
	// Input validation needs a larger byte buffer, but collecting one distinct
	// name should not grow a slice or a set for every occurrence.
	allocations := func(f File) float64 {
		return testing.AllocsPerRun(5, func() { GraphQLOps(f, GraphQLOpsOptions{}) })
	}
	if single, repeated := allocations(small), allocations(large); repeated > single+5 {
		t.Fatalf("one key: %.0f allocations, same key repeated: %.0f", single, repeated)
	}
}

func TestVariableNamesAcrossDecoderPaths(t *testing.T) {
	f := graphqlCapture(
		`{"operationName":"A","variables":{"a":1}}`,
		`{"operationName":"B","query":"query B {\n viewer }","variables":{"b":1}}`,
		`{"operationName":"C","variables":{"x":1},"variables":{"c":1}}`,
		`{"operationName":"D","variables":{"ignore":1},"extra":1e999}`,
		`{"operationName":"E","variables":{}}`,
	)
	want := []GraphQLOp{
		{OperationName: "A", Path: "/graphql", Count: 1, VariableKeys: []string{"a"}},
		{OperationName: "B", Path: "/graphql", Count: 1, VariableKeys: []string{"b"}},
		{OperationName: "C", Path: "/graphql", Count: 1, VariableKeys: []string{"c"}},
		{OperationName: "E", Path: "/graphql", Count: 1, VariableKeys: []string{}},
	}
	if got := GraphQLOps(f, GraphQLOpsOptions{}); !reflect.DeepEqual(got.Ops, want) {
		t.Fatalf("got %#v, want %#v", got.Ops, want)
	}
}

func TestInterleavedRequestMetadata(t *testing.T) {
	const a = `{"operationName":"A","variables":{"x":1}}`
	const b = `{"operationName":"B","variables":{"y":2}}`
	f := graphqlCapture(a, a, b, a, b, b, a)
	f.Log.Entries[2].Request.PostData.MimeType = "text/plain"
	f.Log.Entries[3].Request.PostData.MimeType = "Application/JSON"
	for i, name := range []string{"aUThorization", " Cookie ", "Content-Type", "X-Csrf-Token"} {
		f.Log.Entries[i].Request.Headers = []Header{{Name: name}}
	}
	got := GraphQLOps(f, GraphQLOpsOptions{})
	want := []GraphQLOp{
		{OperationName: "A", Path: "/graphql", Count: 4, VariableKeys: []string{"x"}},
		{OperationName: "B", Path: "/graphql", Count: 2, VariableKeys: []string{"y"}},
	}
	if !reflect.DeepEqual(got.Ops, want) {
		t.Fatalf("ops = %#v", got.Ops)
	}
	sum := Summarize(f, SummarizeOptions{})
	if len(sum.Endpoints) != 1 || strings.Join(sum.Endpoints[0].Hints, ",") != "authz,cookie,csrf,graphql,json" {
		t.Fatalf("summary = %#v", sum)
	}
}
