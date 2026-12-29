package har

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSummarize(t *testing.T) {
	f := File{
		Log: Log{
			Entries: []Entry{
				{Request: Request{Method: "POST", URL: "https://play.pocketcasts.com/graphql"}},
				{Request: Request{Method: "POST", URL: "https://play.pocketcasts.com/graphql"}},
				{Request: Request{Method: "GET", URL: "https://example.com/other"}},
			},
		},
	}
	s := Summarize(f, SummarizeOptions{Host: "play.pocketcasts.com"})
	if s.Total != 3 {
		t.Fatalf("Total=%d", s.Total)
	}
	if s.Matched != 2 {
		t.Fatalf("Matched=%d", s.Matched)
	}
	if len(s.Endpoints) != 1 {
		t.Fatalf("Endpoints=%d", len(s.Endpoints))
	}
	if s.Endpoints[0].Path != "/graphql" || s.Endpoints[0].Count != 2 {
		t.Fatalf("unexpected endpoint: %+v", s.Endpoints[0])
	}
}

func TestRedactFile(t *testing.T) {
	tmp := t.TempDir()
	inPath := filepath.Join(tmp, "in.har")
	outPath := filepath.Join(tmp, "out.har")
	secrets := []string{
		"url-user",
		"url-password",
		"url-access-token",
		"url-fragment-secret",
		"authorization-secret",
		"request-cookie-secret",
		"query-secret",
		"request-body-secret",
		"request-param-secret",
		"set-cookie-secret",
		"response-cookie-secret",
		"response-body-secret",
		"redirect-secret",
		"websocket-extension-secret",
		"initiator-extension-secret",
	}

	input := map[string]any{
		"log": map[string]any{
			"entries": []any{
				map[string]any{
					"_webSocketMessages": []any{
						map[string]any{"data": "websocket-extension-secret"},
					},
					"_initiator": map[string]any{
						"url": "https://example.com/?token=initiator-extension-secret",
					},
					"request": map[string]any{
						"method": "POST",
						"url":    "https://url-user:url-password@play.pocketcasts.com/graphql?access_token=url-access-token#url-fragment-secret",
						"headers": []any{
							map[string]any{"name": "Authorization", "value": "Bearer authorization-secret"},
							map[string]any{"name": "Content-Type", "value": "application/json"},
						},
						"cookies": []any{
							map[string]any{"name": "session", "value": "request-cookie-secret"},
						},
						"queryString": []any{
							map[string]any{"name": "access_token", "value": "query-secret"},
						},
						"postData": map[string]any{
							"mimeType": "application/json",
							"text":     `{"operationName":"Refresh","variables":{"refresh_token":"request-body-secret"}}`,
							"params": []any{
								map[string]any{"name": "refresh_token", "value": "request-param-secret"},
							},
						},
					},
					"response": map[string]any{
						"status": 200,
						"headers": []any{
							map[string]any{"name": "Set-Cookie", "value": "session=set-cookie-secret"},
							map[string]any{"name": "Content-Type", "value": "application/json"},
						},
						"cookies": []any{
							map[string]any{"name": "session", "value": "response-cookie-secret"},
						},
						"content": map[string]any{
							"mimeType": "application/json",
							"text":     `{"access_token":"response-body-secret"}`,
						},
						"redirectURL": "https://play.pocketcasts.com/callback?token=redirect-secret",
					},
					"time": 42,
				},
			},
		},
	}
	writeHARFixture(t, inPath, input)
	if err := os.WriteFile(outPath, []byte("old"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(outPath, 0o666); err != nil {
		t.Fatal(err)
	}

	if err := RedactFile(inPath, outPath); err != nil {
		t.Fatal(err)
	}

	out, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	assertSecretsAbsent(t, out, secrets)
	s := string(out)
	if strings.Contains(s, "_webSocketMessages") || strings.Contains(s, "_initiator") {
		t.Fatalf("browser extension fields were retained: %s", s)
	}

	info, err := os.Stat(outPath)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Fatalf("output mode = %o, want 600", got)
	}

	redacted, err := ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(redacted.Log.Entries) != 1 {
		t.Fatalf("entries = %d, want 1", len(redacted.Log.Entries))
	}
	entry := redacted.Log.Entries[0]
	if entry.Request.Method != "POST" || entry.Request.URL != "https://play.pocketcasts.com/graphql" {
		t.Fatalf("request metadata not preserved: %+v", entry.Request)
	}
	if entry.Response.Status != 200 {
		t.Fatalf("response status = %d, want 200", entry.Response.Status)
	}

	summary := Summarize(redacted, SummarizeOptions{Host: "play.pocketcasts.com"})
	if summary.Matched != 1 || len(summary.Endpoints) != 1 || summary.Endpoints[0].Path != "/graphql" {
		t.Fatalf("redacted HAR is not useful for endpoint summaries: %+v", summary)
	}
}

func TestRedactFileRemovesPageTitlesAndPreservesPageReferences(t *testing.T) {
	dir := t.TempDir()
	inPath, outPath := filepath.Join(dir, "in.har"), filepath.Join(dir, "out.har")
	const input = `{"log":{
		"pages":[
			{"id":"page_1","title":"https://example.invalid/open?episode=DEMO_MARKER","pageTimings":{"onLoad":42}},
			{"id":"page_2","title":"Listening history for PRIVATE_NAME"}
		],
		"entries":[{"pageref":"page_1","request":{
			"url":"https://example.invalid/open?episode=DEMO_MARKER",
			"queryString":[{"name":"episode","value":"DEMO_MARKER"}]
		},"response":{"status":200}}]
	}}`
	if err := os.WriteFile(inPath, []byte(input), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := RedactFile(inPath, outPath); err != nil {
		t.Fatal(err)
	}
	out, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	assertSecretsAbsent(t, out, []string{"DEMO_MARKER", "PRIVATE_NAME"})
	var got struct {
		Log struct {
			Pages []struct {
				ID, Title   string
				PageTimings struct{ OnLoad int }
			}
			Entries []struct{ PageRef string }
		}
	}
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatal(err)
	}
	pages, entries := got.Log.Pages, got.Log.Entries
	if len(pages) != 2 || pages[0].Title != "<redacted>" || pages[1].Title != "<redacted>" {
		t.Fatalf("expected both page titles to use %q", "<redacted>")
	}
	if len(entries) != 1 || entries[0].PageRef != "page_1" || pages[0].ID != entries[0].PageRef ||
		pages[1].ID != "page_2" || pages[0].PageTimings.OnLoad != 42 {
		t.Fatal("redaction changed page references or timings")
	}
}

func TestRedactFileFailsClosedForOpaqueBodiesAndInvalidURLs(t *testing.T) {
	tmp := t.TempDir()
	inPath := filepath.Join(tmp, "in.har")
	outPath := filepath.Join(tmp, "out.har")
	input := map[string]any{
		"log": map[string]any{
			"entries": []any{
				map[string]any{
					"request": map[string]any{
						"method": "POST",
						"url":    "file:///tmp/invalid-url-secret",
						"postData": map[string]any{
							"mimeType": "multipart/form-data; boundary=secret",
							"text":     "opaque-request-secret",
						},
					},
					"response": map[string]any{
						"status":      302,
						"redirectURL": "https://%zz/invalid-redirect-secret",
						"content": map[string]any{
							"encoding": "base64",
							"text":     "opaque-response-secret",
						},
					},
				},
			},
		},
	}
	writeHARFixture(t, inPath, input)
	if err := RedactFile(inPath, outPath); err != nil {
		t.Fatal(err)
	}

	out, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	assertSecretsAbsent(t, out, []string{
		"invalid-url-secret",
		"opaque-request-secret",
		"invalid-redirect-secret",
		"opaque-response-secret",
	})
	redacted, err := ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	if got := redacted.Log.Entries[0].Request.URL; got != "<redacted>" {
		t.Fatalf("non-HTTP URL = %q, want %q", got, "<redacted>")
	}
}

func TestRedactFileRejectsMalformedHARWithoutReplacingOutput(t *testing.T) {
	tmp := t.TempDir()
	inPath := filepath.Join(tmp, "in.har")
	outPath := filepath.Join(tmp, "out.har")
	for _, tc := range []struct{ field, input string }{
		{"request.method", `{"log":{"entries":[{"request":{"method":null,"url":"https://example.invalid"},"response":{"status":200}}]}}`},
		{"response.status", `{"log":{"entries":[{"request":{"method":"GET","url":"https://example.invalid"},"response":{"status":null}}]}}`},
		{"request.method", `{"log":{"entries":[{"request":{"method":123,"url":"https://example.invalid"},"response":{"status":200}}]}}`},
		{"response.status", `{"log":{"entries":[{"request":{"method":"GET","url":"https://example.invalid"},"response":{"status":"oops"}}]}}`},
		{"log.entries", `{"log":{"entries":"not-an-array-with-secret"}}`},
		{"log.pages", `{"log":{"entries":[],"pages":{"title":"private"}}}`},
		{"log.pages[1]", `{"log":{"entries":[],"pages":[{"title":"private"},"invalid"]}}`},
		{"log", `{"log":{"entries":[]},"Log":{"pages":[{"title":"PRIVATE"}]}}`},
		{"entries", `{"log":{"entries":[],"Entries":[{"request":{"url":"https://example.invalid/?x=PRIVATE"}}]}}`},
		{"pages", `{"log":{"entries":[],"Pages":[{"title":"PRIVATE"}]}}`},
		{"fileName", `{"log":{"entries":[],"Filename":"PRIVATE"}}`},
		{"comment", `{"log":{"entries":[],"Comment":"PRIVATE"}}`},
		{"title", `{"log":{"entries":[],"pages":[{"Title":"PRIVATE"}]}}`},
		{"request", `{"log":{"entries":[{"request":{},"Request":{"url":"https://example.invalid/?x=PRIVATE"},"response":{}}]}}`},
		{"url", `{"log":{"entries":[{"request":{"URL":"https://example.invalid/?x=PRIVATE"},"response":{}}]}}`},
		{"value", `{"log":{"entries":[{"request":{"headers":[{"name":"Authorization","value":"ok","Value":"PRIVATE"}]},"response":{}}]}}`},
		{"headers", `{"log":{"entries":[{"request":{},"response":{"Headerſ":[{"value":"PRIVATE"}]}}]}}`},
		{"params", `{"log":{"entries":[{"request":{"postData":{"Params":[{"value":"PRIVATE"}]}},"response":{}}]}}`},
		{"text", `{"log":{"entries":[{"request":{},"response":{"content":{"Text":"PRIVATE"}}}]}}`},
		{"redirectURL", `{"log":{"entries":[{"request":{},"response":{"redirectUrl":"https://example.invalid/?x=PRIVATE"}}]}}`},
	} {
		t.Run(tc.field, func(t *testing.T) {
			if err := os.WriteFile(inPath, []byte(tc.input), 0o600); err != nil {
				t.Fatal(err)
			}
			const original = `{"log":{"entries":[],"_marker":"existing-output"}}`
			if err := os.WriteFile(outPath, []byte(original), 0o600); err != nil {
				t.Fatal(err)
			}

			err := RedactFile(inPath, outPath)
			if err == nil || !strings.Contains(err.Error(), tc.field) {
				t.Errorf("error = %v, want malformed %s error", err, tc.field)
			}
			out, readErr := os.ReadFile(outPath)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if string(out) != original {
				t.Fatalf("output changed after failed redaction: %q", out)
			}
		})
	}
}

func writeHARFixture(t *testing.T, path string, value any) {
	t.Helper()
	b, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func assertSecretsAbsent(t *testing.T, output []byte, secrets []string) {
	t.Helper()
	s := string(output)
	for _, secret := range secrets {
		if strings.Contains(s, secret) {
			t.Errorf("secret %q was not redacted: %s", secret, s)
		}
	}
}

func TestRedactMetadata(t *testing.T) {
	dir := t.TempDir()
	input, output := filepath.Join(dir, "in"), filepath.Join(dir, "out")
	data := `{"log":{"comment":"PRIVATE log","entries":[{"serverIPAddress":"PRIVATE host","time":0.01234567890123456789,"request":{"bodySize":9007199254740993,"postData":{"params":[{"name":"attachment","fileName":"PRIVATE path"}]}},"response":{"status":200,"content":{"comment":"PRIVATE note"}},"cache":{"beforeRequest":{"eTag":"PRIVATE identifier"}}}]}}`
	if err := os.WriteFile(input, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	if err := RedactFile(input, output); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	assertSecretsAbsent(t, b, []string{"PRIVATE log", "PRIVATE host", "PRIVATE path", "PRIVATE note", "PRIVATE identifier"})
	for _, want := range []string{"9007199254740993", "0.01234567890123456789", "attachment"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("missing %s", want)
		}
	}
}

func TestReportCellBoundaries(t *testing.T) {
	summary := FormatSummaryText(Summary{Endpoints: []EndpointCount{{Method: "GET\nPOST", Host: "host\u2028next", Path: "/x\tpath", Count: 1}}})
	ops := FormatGraphQLOpsText(GraphQLOpsSummary{Ops: []GraphQLOp{{OperationName: "Read\x1b[0m", Path: "/g\rql", VariableKeys: []string{"", "a,b", "c\nd", "id"}}}, Unknown: []GraphQLHit{{Path: "/missing\npath"}}})
	for _, want := range []string{"\"GET\\nPOST\"", "\"host\\u2028next\"", "\"/x\\tpath\""} {
		if !strings.Contains(summary, want) {
			t.Errorf("missing %s in %q", want, summary)
		}
	}
	for _, want := range []string{"\"Read\\x1b[0m\"", "\"/g\\rql\"", "\"/missing\\npath\"", "vars=\"\",\"a,b\",\"c\\nd\",id"} {
		if !strings.Contains(ops, want) {
			t.Errorf("missing %s in %q", want, ops)
		}
	}
}
