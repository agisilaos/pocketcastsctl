package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pocketcastsctl/internal/config"
	"pocketcastsctl/internal/upnextcache"
)

func TestConfigSources(t *testing.T) {
	sourceSettings := []string{"profile", "browser", "browser_app", "url_contains", "api_base_url", "api_headers", "auth", "credential", "queue_cache"}
	path := filepath.Join(t.TempDir(), "PRIVATE")
	t.Setenv(config.EnvConfigPath, path)
	for _, env := range []string{config.EnvBrowser, config.EnvBrowserApp, config.EnvURLContains, config.EnvAPIBaseURL, config.EnvAccessToken, upnextcache.EnvUpNextCache} {
		t.Setenv(env, "")
	}
	run := func(args string, want int) string {
		t.Helper()
		code, out, diag := runForTest(t, strings.Fields("config sources "+args), "")
		if code != want || strings.Contains(out+diag, "PRIVATE") || (want != 0 && out != "") {
			t.Fatalf("%s: %d %q %q", args, code, out, diag)
		}
		return out
	}
	if out := run("--plain", 0); !strings.Contains(out, "profile\tenvironment\tabsent\tPOCKETCASTS_CONFIG\n") {
		t.Fatal(out)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	write := func(data string) {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	data := `{"browser":"PRIVATE","browser_app":"","url_contains":" ","api_headers":{},"auth":{"session_key":"PRIVATE"}}`
	write(data)
	t.Setenv(config.EnvBrowser, "PRIVATE")
	t.Setenv(config.EnvAPIBaseURL, " ")
	t.Setenv(upnextcache.EnvUpNextCache, "1")
	var rows []sourceRow
	if err := json.Unmarshal([]byte(run("--json", 0)), &rows); err != nil || len(rows) != len(sourceSettings) {
		t.Fatal(err, rows)
	}
	for i, want := range []string{"environment present", "environment set", "default empty", "saved set", "environment absent", "saved empty", "saved set", "keychain n/a", "environment n/a"} {
		r := rows[i]
		if r.Setting != sourceSettings[i] || r.Source+" "+r.Saved != want {
			t.Error(r, want)
		}
	}
	t.Setenv(config.EnvAccessToken, "PRIVATE")
	if got := run("--plain", 0); strings.Count(got, "\n") != 9 || !strings.Contains(got, "credential\tenvironment\tn/a\tPOCKETCASTS_ACCESS_TOKEN\n") || !strings.Contains(got, "browser\tenvironment\tset\tPOCKETCASTS_BROWSER\n") {
		t.Fatal(got)
	}
	run("", 0)
	if b, err := os.ReadFile(path); err != nil || string(b) != data {
		t.Fatal("file changed", err)
	}
	t.Setenv(config.EnvAccessToken, "")
	t.Setenv(config.EnvBrowser, "")
	write(`{"Auth":{"session_key":"PRIVATE"},"auth":null,"Browser":"PRIVATE","browser":null,"API_HEADERS":{"X":"PRIVATE"},"api_headers":null}`)
	if got := run("--plain", 0); !strings.Contains(got, "credential\tkeychain\t") || !strings.Contains(got, "browser\tsaved\t") || !strings.Contains(got, "api_headers\tdefault\t") {
		t.Fatal(got)
	}
	write(`{"browser":42,"PRIVATE":true}`)
	run("--json", 1)
	for _, bad := range []string{"--setting browser", "--overrides", "--plain --json", "--header", "--jsonl", "--columns setting", "extra"} {
		run(bad, 2)
	}
}
