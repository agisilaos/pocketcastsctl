package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"pocketcastsctl/internal/config"
	"pocketcastsctl/internal/har"
)

func TestHARReportOutput(t *testing.T) {
	t.Chdir(t.TempDir())
	const capture = `{"log":{"entries":[
 {"request":{"method":"POST","url":"https://api.pocketcasts.com/g?q=omitted","headers":[{"name":" Cookie ","value":"omitted"}],"postData":{"mimeType":"application/json","text":"{\"operationName\":\"Fetch\",\"variables\":{\"id\":\"omitted\"}}"}}},
 {"request":{"method":"post","url":"https://api.pocketcasts.com/g","headers":[{"name":"aUTHORIZATION"},{"name":"x-xsrf-token"}]}},
 {"request":{"method":"GET","url":"https://other.invalid/feed"}}
 ]}}`
	if err := os.WriteFile("input.har", []byte(capture), 0600); err != nil {
		t.Fatal(err)
	}
	// Offline reports must remain usable while diagnosing a broken profile.
	t.Setenv(config.EnvConfigPath, "broken.json")
	if err := os.WriteFile("broken.json", []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ command, want string }{
		{"summarize input.har --plain", "api.pocketcasts.com\tPOST\t/g\t2\t[\"authz\",\"cookie\",\"csrf\",\"graphql\",\"json\"]\n"},
		{"stats input.har --section method --min-count 1 --top 2 --columns metric,count --header", "metric\tcount\npost\t2\nget\t1\n"},
		{"stats --section status input.har --columns count,metric --jsonl --min-count 1", "{\"count\":3,\"metric\":\"unknown\"}\n"},
		{"statuses input.har --columns status,count,hosts,methods,paths", "unknown\t3\t2\t2\t2\n"},
		{"statuses input.har --by-host --by-method --columns method,count,host", "POST\t2\tapi.pocketcasts.com\nGET\t1\tother.invalid\n"},
		{"hosts input.har --columns unknown,host --header", "unknown\thost\n2\tapi.pocketcasts.com\n1\tother.invalid\n"},
		{"graphql --columns variables,operation input.har --plain --header", "variables\toperation\n[\"id\"]\tFetch\n"},
		{"summarize --header input.har --columns hints,count", "hints\tcount\n[\"authz\",\"cookie\",\"csrf\",\"graphql\",\"json\"]\t2\n"},
		{"graphql input.har --host=missing.invalid --header", "kind\tpath\toperation\tcount\tvariables\n"},
		{"graphql input.har --columns variables,count --jsonl", "{\"count\":1,\"variables\":[\"id\"]}\n"},
		{"statuses input.har --jsonl --columns status,count", "{\"count\":3,\"status\":\"unknown\"}\n"},
		{"hosts input.har --jsonl --host missing.invalid", ""},
		{"graphql --plain input.har", "named\t/g\tFetch\t1\t[\"id\"]\n"},
		{"summarize input.har --host=other.invalid --plain", "other.invalid\tGET\t/feed\t1\t[]\n"},
		{"graphql input.har --host=missing.invalid --plain", ""},
		{"summarize input.har", "Total entries: 3\nMatched host \"api.pocketcasts.com\": 2\n\nEndpoints:\n- api.pocketcasts.com POST /g [authz,cookie,csrf,graphql,json] (2)\n"},
		{"graphql input.har --host=", "Total entries: 3\nMatched: 3\n\nGraphQL operations:\n- /g Fetch (1) vars=id\n"},
		{"summarize input.har --host missing.invalid", "Total entries: 3\nMatched host \"missing.invalid\": 0\n"},
		{"summarize --host other.invalid input.har", "Total entries: 3\nMatched host \"other.invalid\": 1\n\nEndpoints:\n- other.invalid GET /feed (1)\n"},
	} {
		t.Run(tc.command, func(t *testing.T) {
			code, out, diag := runForTest(t, strings.Fields("har "+tc.command), "")
			if code != 0 || out != tc.want || diag != "" {
				t.Fatalf("exit %d, stdout %q, stderr %q", code, out, diag)
			}
		})
	}
	for report, field := range map[string]string{"statuses": "statuses", "hosts": "hosts", "graphql": "ops", "summarize": "endpoints"} {
		code, out, diag := runForTest(t, []string{"har", report, "input.har", "--host=missing.invalid", "--json"}, "")
		var result map[string]json.RawMessage
		if code != 0 || diag != "" || json.Unmarshal([]byte(out), &result) != nil || string(result[field]) != "[]" || string(result["matched"]) != "0" || string(result["total"]) != "3" {
			t.Errorf("%s empty report: exit %d, stdout %q, stderr %q", report, code, out, diag)
		}
	}
}

func TestHARReportFailures(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile("broken.har", []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, report := range []string{"summarize", "graphql", "hosts", "statuses", "stats", "measures", "timeline"} {
		for _, tc := range []struct {
			args       string
			code       int
			diagnostic string
		}{
			{"", 2, "usage:"}, {"a.har b.har", 2, "usage:"}, {"--bad", 2, "flag provided"},
			{"--stdin file", 2, "either --stdin"}, {"--stdin", 1, "parse HAR:"},
			{"--status 600 missing.har", 2, "--status"}, {"--top -1 missing.har", 2, "nonnegative"}, {"--min-count=-2 missing.har", 2, "nonnegative"},
			{"--path-prefix api missing.har", 2, "start --path-prefix"},
			{"missing.har --json --plain", 2, "use only one"}, {"missing.har", 1, report + " failed:"}, {"broken.har --json", 1, "parse HAR:"},
		} {
			t.Run(report+" "+tc.args, func(t *testing.T) {
				code, out, diag := runForTest(t, strings.Fields("har "+report+" "+tc.args), "")
				if code != tc.code || out != "" || !strings.Contains(diag, tc.diagnostic) {
					t.Fatalf("exit %d, stdout %q, stderr %q", code, out, diag)
				}
			})
		}
	}
}

func TestGraphQLPlainRows(t *testing.T) {
	var out strings.Builder
	sum := har.GraphQLOpsSummary{
		Ops:     []har.GraphQLOp{{OperationName: "Read\nMore", Path: "/x", Count: 2, VariableKeys: []string{"a,b", "x\ty"}}},
		Unknown: []har.GraphQLHit{{Path: "/y"}},
	}
	table := tableOptions{names: plainTables["har graphql"].names()}
	if err := table.writeGraphQLRows(&checkedWriter{dst: &out}, sum); err != nil {
		t.Fatal(err)
	}
	want := "named\t/x\tRead More\t2\t[\"a,b\",\"x\\ty\"]\nunnamed\t/y\t\t\t[]\n"
	if out.String() != want {
		t.Fatalf("rows: %q", out.String())
	}
	var lines strings.Builder
	jsonTable := tableOptions{command: "har graphql", names: table.names, jsonl: true}
	if err := jsonTable.writeGraphQLRows(&checkedWriter{dst: &lines}, sum); err != nil {
		t.Fatal(err)
	}
	var unnamed map[string]any
	rows := strings.Split(strings.TrimSpace(lines.String()), "\n")
	if len(rows) != 2 || json.Unmarshal([]byte(rows[1]), &unnamed) != nil || unnamed["kind"] != "unnamed" || unnamed["count"] != nil || len(unnamed) != 5 {
		t.Fatal(rows)
	}
	for _, limit := range []int{1, 24, len(want) - 1} {
		short := &shortWriter{limit: limit}
		if err := table.writeGraphQLRows(&checkedWriter{dst: short}, sum); err == nil || short.buf.String() != want[:limit] {
			t.Fatalf("limit %d: %v, %q", limit, err, short.buf.String())
		}
	}
}

func TestHARRequestFiltersAndRanking(t *testing.T) {
	var capture har.File
	for _, path := range []string{"/v/Z", "/v/A", "/v/Z", "/v/B", "/x?next=/v/", "/V/c", "/v%2Fc"} {
		capture.Log.Entries = append(capture.Log.Entries, har.Entry{Request: har.Request{
			URL: "https://api.pocketcasts.com" + path, Method: " Post ", PostData: &har.PostData{MimeType: "application/json", Text: "{\"operationName\":\"Fetch\"}"},
		}})
	}
	capture.Log.Entries = append(capture.Log.Entries, har.Entry{Request: har.Request{
		URL: "https://api.pocketcasts.com/v/A", Method: "GET",
	}})
	raw, err := json.Marshal(capture)
	if err != nil {
		t.Fatal(err)
	}
	for _, report := range []string{"summarize", "graphql"} {
		for _, tc := range []struct{ flags, paths string }{
			{"--top 2", "/v/Z /v/A"}, {"--top 0", "/v/A /v/B /v/Z"}, {"--min-count 2", "/v/Z"}, {"--min-count 3 --top 1", ""},
		} {
			code, out, diag := runForTest(t, strings.Fields("har "+report+" --stdin --json --method post --path-prefix /v/ "+tc.flags), string(raw))
			var result struct {
				Total, Matched int
				Endpoints, Ops []struct{ Path string }
			}
			if code != 0 || diag != "" || json.Unmarshal([]byte(out), &result) != nil || result.Total != 8 || result.Matched != 4 {
				t.Fatalf("%s %s: %d %q %q", report, tc.flags, code, out, diag)
			}
			var paths []string
			for _, row := range append(result.Endpoints, result.Ops...) {
				paths = append(paths, row.Path)
			}
			if strings.Join(paths, " ") != tc.paths {
				t.Errorf("%s %s: got %v", report, tc.flags, paths)
			}
		}
	}
}

func TestHostStatusReports(t *testing.T) {
	var f har.File
	for _, status := range []int{-1, 0, 100, 199, 200, 299, 300, 399, 400, 499, 500, 599, 600} {
		host := "API.PocketCasts.com:443"
		if status%2 == 0 {
			host = "api.pocketcasts.com"
		}
		f.Log.Entries = append(f.Log.Entries, har.Entry{Request: har.Request{URL: "https://" + host + "/private?key=private", Method: "GET"}, Response: har.Response{Status: status}})
	}
	f.Log.Entries = append(f.Log.Entries, har.Entry{Request: har.Request{URL: "https://other.invalid/private"}}, har.Entry{})
	raw, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ args, want string }{
		{"--plain", "api.pocketcasts.com\t13\t2\t2\t2\t2\t2\t3\nother.invalid\t1\t0\t0\t0\t0\t0\t1\n"},
		{"--plain --status unknown --min-count 2", "api.pocketcasts.com\t3\t0\t0\t0\t0\t0\t3\n"},
		{"--plain --status 4XX --top 1", "api.pocketcasts.com\t2\t0\t0\t0\t2\t0\t0\n"},
		{"--plain --status 401", ""},
	} {
		code, out, diag := runForTest(t, strings.Fields("har hosts --stdin "+tc.args), string(raw))
		if code != 0 || out != tc.want || diag != "" {
			t.Errorf("%s: %d %q %q", tc.args, code, out, diag)
		}
	}
	for _, report := range []string{"hosts", "graphql", "summarize", "statuses", "stats", "measures", "timeline"} {
		code, out, diag := runForTest(t, strings.Fields("har "+report+" --stdin --status=500 --json --method get --host pocketcasts.com --path-prefix /priv"), string(raw))
		var result struct{ Total, Matched int }
		if code != 0 || diag != "" || json.Unmarshal([]byte(out), &result) != nil || result.Total != 15 || result.Matched != 1 {
			t.Errorf("%s: %d %q %q", report, code, out, diag)
		}
	}
}

func TestHARStats(t *testing.T) {
	code, out, diag := runForTest(t, strings.Fields("har stats --section bogus no.har"), "")
	if code != 2 || out != "" || !strings.Contains(diag, "choose a section") {
		t.Fatalf("%d %q %q", code, out, diag)
	}
	const input = `{"log":{"entries":[{"request":{"url":"https://private.example/private","method":"private"}}]}}`
	for _, mode := range []string{"", "--json", "--plain", "--jsonl"} {
		code, out, diag := runForTest(t, strings.Fields("har stats --stdin --host private.example --section method --min-count 1 "+mode), input)
		if code != 0 || diag != "" || !strings.Contains(out, "other_method") || strings.Contains(out, "private") {
			t.Fatalf("%s: %d %q %q", mode, code, out, diag)
		}
	}
}

func TestHARMeasures(t *testing.T) {
	const raw = `{"log":{"entries":[{"request":{"url":"https://private.example"},"timings":{"dns":0.5}},{"request":{"url":"https://private.example"},"timings":{"dns":-1}}]}}`
	for _, tc := range []struct{ args, want string }{
		{"--measure dns --columns count,missing,p95 --header", "count\tmissing\tp95\n1\t1\t0.5\n"},
		{"--measure time --columns p50,zero --jsonl", "{\"p50\":null,\"zero\":0}\n"},
		{"--measure time --columns key,p95 --plain", "all\t\n"},
		{"--measure dns --min-count 2 --plain", ""},
	} {
		code, out, diag := runForTest(t, strings.Fields("har measures --stdin "+tc.args), raw)
		if code != 0 || out != tc.want || diag != "" {
			t.Errorf("%s: %d %q %q", tc.args, code, out, diag)
		}
	}
	for _, name := range []string{"measure", "group", "rank"} {
		code, out, diag := runForTest(t, []string{"har", "measures", "missing.har", "--" + name, "bogus"}, "")
		if code != 2 || out != "" || !strings.Contains(diag, "choose "+name) {
			t.Errorf("%d %q %q", code, out, diag)
		}
	}
}
