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
	for report, field := range map[string]string{"graphql": "ops", "summarize": "endpoints"} {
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
	for _, report := range []string{"summarize", "graphql"} {
		for _, tc := range []struct {
			args       string
			code       int
			diagnostic string
		}{
			{"", 2, "usage:"}, {"a.har b.har", 2, "usage:"}, {"--bad", 2, "flag provided"},
			{"--stdin file", 2, "either --stdin"}, {"--stdin", 1, "parse HAR:"},
			{"--top -1 missing.har", 2, "nonnegative"}, {"--min-count=-2 missing.har", 2, "nonnegative"},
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
	if err := writeGraphQLRows(&checkedWriter{dst: &out}, sum); err != nil {
		t.Fatal(err)
	}
	want := "named\t/x\tRead More\t2\t[\"a,b\",\"x\\ty\"]\nunnamed\t/y\t\t\t[]\n"
	if out.String() != want {
		t.Fatalf("rows: %q", out.String())
	}
	for _, limit := range []int{1, 24, len(want) - 1} {
		short := &shortWriter{limit: limit}
		if err := writeGraphQLRows(&checkedWriter{dst: short}, sum); err == nil || short.buf.String() != want[:limit] {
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
