package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"pocketcastsctl/internal/config"
)

func TestHelpValues(t *testing.T) {
	path := filepath.Join(t.TempDir(), "broken")
	if err := os.WriteFile(path, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(config.EnvConfigPath, path)
	run := func(query string) string {
		t.Helper()
		code, out, diag := runForTest(t, strings.Fields("help "+query), "")
		if code != 0 || diag != "" {
			t.Fatalf("%s: %d %q", query, code, diag)
		}
		return out
	}
	var rows []valueDescription
	if err := json.Unmarshal([]byte(run("--json-values")), &rows); err != nil {
		t.Fatal(err)
	}
	expected := map[string]map[string]bool{}
	walkCompletion(completionTreeFor(nil), "", func(node completionCommand, path string) {
		if commandSummaries[path] == "" {
			return
		}
		for _, opt := range node.options {
			f := "--" + opt.name
			if valueNotes[f] == nil {
				continue
			}
			if len(opt.values) != len(valueNotes[f]) {
				t.Errorf("%s %s choices", path, f)
			}
			for _, v := range opt.values {
				k := f + " " + v
				if expected[k] == nil {
					expected[k] = map[string]bool{}
				}
				expected[k][path] = true
			}
		}
	})
	if len(rows) != 185 {
		t.Fatal(len(rows))
	}
	for _, r := range rows {
		key := r.Flag + " " + r.Value
		want := expected[key]
		if len(want) == 0 || len(want) != len(r.Commands) || r.Guidance == "" || !slices.IsSorted(r.Commands) {
			t.Error(r)
		}
		for _, p := range r.Commands {
			if !want[p] {
				t.Error(r, p)
			}
		}
		delete(expected, key)
	}
	if len(expected) != 0 {
		t.Fatal(expected)
	}
	if got := run("--values HAR --measure download"); !strings.Contains(got, "receive") || strings.Contains(got, "--rank") {
		t.Error(got)
	}
	if got := run("--json-values --mea"); got != "[]\n" {
		t.Error(got)
	}
	if got := run("--values --occurrence"); !strings.Contains(got, "queue api ls") || !strings.Contains(got, "repeat") {
		t.Error(got)
	}
}
