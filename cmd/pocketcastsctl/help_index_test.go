package main

import (
	"encoding/json"
	"pocketcastsctl/internal/config"
	"slices"
	"strings"
	"testing"
)

func TestHelpDirectory(t *testing.T) {
	cli := newInvocation("pc")
	query := func(args ...string) string {
		t.Helper()
		code, out, diag := cli.runForTestWithRunner(t, append([]string{"help"}, args...), "", func(cli invocation, args []string) int {
			return cli.runWithConfigLoader(args, func() (config.Config, error) { t.Fatal("help read config"); return config.Config{}, nil })
		})
		if code != 0 || diag != "" {
			t.Fatalf("%q: %d %q", args, code, diag)
		}
		return out
	}
	if got := query("--fields", "HAR", "variablekeys"); !strings.Contains(got, ".ops[].variableKeys") || strings.Contains(got, ".total") {
		t.Error(got)
	}
	if got := query("--fields", "--dry-run", "uuid"); !strings.Contains(got, ".removed_uuids") || strings.Contains(got, ".[].uuid") {
		t.Error(got)
	}
	if got := query("--fields", "--dry"); !strings.Contains(got, "No documented fields matched") {
		t.Error(got)
	}
	if got := query("--fields", "--list", "code"); !strings.Contains(got, ".[].code") || strings.Contains(got, ".checks[]") {
		t.Error(got)
	}
	if got := query("--fields", "now", "queue.in_progress_count"); !strings.Contains(got, "Distinct queued episode IDs") {
		t.Error(got)
	}
	var fields []fieldDescription
	if err := json.Unmarshal([]byte(query("--json-fields", "--dry-run", "removed_uuids")), &fields); err != nil || len(fields) != 1 || fields[0].Path != ".removed_uuids" || fields[0].Type != "array" || !fields[0].Nullable || fields[0].Optional || !slices.Equal(fields[0].Options, []string{"--dry-run", "--json"}) {
		t.Fatalf("preview fields: %v %+v", err, fields)
	}
	if err := json.Unmarshal([]byte(query("--json-fields", "now", "web.position_seconds")), &fields); err != nil || len(fields) != 1 || !fields[0].Optional || fields[0].Nullable || fields[0].Type != "number" || !slices.Equal(fields[0].Commands, []string{"now"}) {
		t.Fatalf("dashboard fields: %v %+v", err, fields)
	}
	if query("--json-fields", "--raw") != "[]\n" {
		t.Fatal("empty field export")
	}
	guide := query("--flags")
	for _, flag := range []string{"--browser", "--browser-app"} {
		if got := query("--flags", "web", "login", flag); !strings.Contains(got, "save") {
			t.Error(got)
		}
	}
	for flag, note := range flagNotes {
		if !strings.Contains(guide, flag+"  "+note+"\n") {
			t.Errorf("unused note: %s", flag)
		}
	}
	for name := range commandSummaries {
		for _, flag := range synopsisTokens(usageText[name]) {
			if strings.HasPrefix(flag, "--") && flagNote(name, flag) == "" {
				t.Errorf("%s missing %s", name, flag)
			}
		}
	}
	if got := query("--flags", "QUEUE", "--force"); !strings.Contains(got, "queue api rm") || strings.Contains(got, "auth login") || strings.Contains(got, "--dry-run  ") {
		t.Error(got)
	}
	if got := query("--flags", "--raw"); strings.Count(got, "--raw  ") != 3 {
		t.Error(got)
	}
	if got := query("--flags", "confirmation", "config"); !strings.Contains(got, "No flags matched") {
		t.Error(got)
	}
	if got := query("--flags", "--bro"); !strings.Contains(got, "No flags matched") {
		t.Error(got)
	}
	all := query("--examples")
	for _, example := range helpExamples {
		if !strings.Contains(all, "  pocketcastsctl "+example.args+"\n") {
			t.Error(example.args)
		}
	}
	if got := query("--examples", "QUEUE", "--dry-run"); !strings.Contains(got, "queue api move") || strings.Contains(got, "queue api pick") {
		t.Error(got)
	}
	if got := query("--examples", "--host"); !strings.Contains(got, "--host=") || !strings.Contains(got, "--host pocketcasts.com") {
		t.Error(got)
	}
	if got := query("--examples", "--dry"); !strings.Contains(got, "No examples matched") {
		t.Error(got)
	}
	var rows []helpEntry
	if err := json.Unmarshal([]byte(query("--json")), &rows); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, row := range rows {
		if row.Usage != usageText[row.Command] || row.Usage == "" || row.Summary == "" {
			t.Fatalf("incomplete: %+v", row)
		}
		names = append(names, row.Command)
	}
	for topic := range usageText {
		switch topic {
		case "auth", "web", "queue", "queue api", "config", "har", "local":
			continue
		}
		if !slices.Contains(names, topic) {
			t.Errorf("missing %s", topic)
		}
	}
	if !slices.IsSorted(names) || query("--plain") != strings.Join(names, "\n")+"\n" {
		t.Fatal("inconsistent order")
	}
	for term, want := range map[string]string{
		"SAVED progress": "continue\n", "--local": "continue\nlocal pause\nlocal play\nlocal status\n",
		"--browser-app --details": "web status\n", "--browser-a": "", "--no-input --email": "auth login\n",
		"queue api remove": "queue api rm\n", "--dry-run --force": "queue api rm\n", "--password-stdin": "auth login\n",
	} {
		if got := query("--plain", term); got != want {
			t.Errorf("%s: %q, want %q", term, got, want)
		}
	}
	if query("--json", "not-a-topic") != "[]\n" || !strings.Contains(query("--list", "not-a-topic"), "No commands matched") {
		t.Error("wrong no-match output")
	}
	if got := query("--list", "har", "mask"); !strings.Contains(got, "har redact") {
		t.Error(got)
	}
}
