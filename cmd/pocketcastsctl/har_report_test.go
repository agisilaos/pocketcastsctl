package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"pocketcastsctl/internal/config"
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
			{"missing.har", 1, report + " failed:"}, {"broken.har --json", 1, "parse HAR:"},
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
