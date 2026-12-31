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
	var layouts []layoutEntry
	if err := json.Unmarshal([]byte(query("--json-layout")), &layouts); err != nil {
		t.Fatal(err)
	}
	covered := map[string]bool{}
	seen := map[string]bool{}
	for _, row := range layouts {
		key := row.Command + " " + strings.Join(row.Options, " ") + " " + row.Name
		if seen[key] || row.Description == "" || row.Name == "" {
			t.Error(key)
		}
		seen[key] = true
		covered[row.Command] = true
		if row.Command != "help" {
			for _, option := range row.Options {
				if !slices.Contains(synopsisTokens(usageText[row.Command]), option) {
					t.Error(key)
				}
			}
		}
	}
	for name := range commandSummaries {
		if covered[name] != slices.Contains(synopsisTokens(usageText[name]), "--plain") {
			t.Errorf("plain coverage: %s", name)
		}
	}
	for _, args := range [][]string{{"--json-layout", "--raw"}, {"--json-layout", "--col"}, {"--json-layout", "setup", "check", "api_verified"}} {
		if got := query(args...); got != "[]\n" {
			t.Errorf("%v: %s", args, got)
		}
	}
	layouts = nil // Omitted positions must not inherit values from a previous decode.
	if err := json.Unmarshal([]byte(query("--json-layout", "--columns")), &layouts); err != nil {
		t.Fatal(err)
	}
	for cmd, table := range plainTables {
		var names []string
		for _, row := range layouts {
			if row.Command != cmd {
				continue
			}
			names = append(names, row.Name)
			pos := len(names)
			if pos > table.defaults {
				pos = 0
			}
			if row.Format != "table" || row.Position != pos {
				t.Error(row)
			}
		}
		if !slices.Equal(names, table.names()) {
			t.Errorf("%s: %v", cmd, names)
		}
	}
	if got := query("--layout", "--details", "progress_percent"); !strings.Contains(got, "web status --plain --details") || strings.Contains(got, "web_progress_percent") {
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
	if err := json.Unmarshal([]byte(query("--json-fields", "now", "web.position_seconds")), &fields); err != nil || len(fields) != 1 || !fields[0].Optional || fields[0].Nullable || fields[0].Type != "number" || !slices.Equal(fields[0].Commands, []string{"now"}) {
		t.Fatalf("dashboard fields: %v %+v", err, fields)
	}
	if query("--json-fields", "--raw") != "[]\n" {
		t.Fatal("empty field export")
	}
	var flags []flagDescription
	if err := json.Unmarshal([]byte(query("--json-flags")), &flags); err != nil {
		t.Fatal(err)
	}
	byCommand := map[string]flagDescription{}
	for _, row := range flags {
		for _, command := range row.Commands {
			key := command + " " + row.Flag
			if byCommand[key].Flag != "" || row.Description != flagNote(command, row.Flag) || row.ValueHint != flagValueHint(command, strings.TrimPrefix(row.Flag, "--")) {
				t.Error(key)
			}
			byCommand[key] = row
		}
	}
	walkCompletion(cli.completionTree(), "", func(node completionCommand, path string) {
		for _, option := range node.options {
			if row, ok := byCommand[path+" --"+option.name]; ok && (row.TakesValue != option.takesValue || row.TakesValue != (row.ValueHint != "")) {
				t.Errorf("%s %s value", path, option.name)
			}
		}
	})
	if err := json.Unmarshal([]byte(query("--json-flags", "web", "--url")), &flags); err != nil || len(flags) != 1 || !slices.Equal(flags[0].Commands, []string{"web login"}) || !strings.Contains(flags[0].ValueHint, "page") {
		t.Errorf("%v %+v", err, flags)
	}
	var examples []exampleDescription
	if err := json.Unmarshal([]byte(query("--json-examples")), &examples); err != nil || len(examples) != len(helpExamples) {
		t.Fatalf("%v %d", err, len(examples))
	}
	for i, row := range examples {
		if row.Task != helpExamples[i].task || strings.Join(row.Args, " ") != helpExamples[i].args {
			t.Error(row)
		}
	}
	for _, mode := range []string{"--json-examples", "--json-flags"} {
		if query(mode, "--missing") != "[]\n" {
			t.Error(mode)
		}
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
			if strings.HasPrefix(flag, "--") && (flagNote(name, flag) == "" || byCommand[name+" "+flag].Flag == "") {
				t.Errorf("%s missing %s", name, flag)
			}
		}
	}
	if got := query("--flags", "QUEUE", "--force"); !strings.Contains(got, "queue rm") || strings.Contains(got, "auth login") || strings.Contains(got, "--dry-run  ") {
		t.Error(got)
	}
	if got := query("--flags", "--raw"); !strings.Contains(got, "No flags matched") {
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
	if got := query("--examples", "QUEUE", "--dry-run"); !strings.Contains(got, "play") || strings.Contains(got, "pick") {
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
		if row.Plan != nil || row.Usage != usageText[row.Command] || row.Usage == "" || row.Summary == "" {
			t.Fatalf("incomplete: %+v", row)
		}
		names = append(names, row.Command)
	}
	for topic := range usageText {
		switch topic {
		case "auth", "web", "config", "local":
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
		"SAVED progress": "continue\n", "--local": "continue\nlocal pause\nlocal play\nlocal status\npick\n",
		"--browser-app --details": "web status\n", "--browser-a": "", "--no-input --email": "auth login\n",
		"--dry-run --force": "queue rm\n", "--password-stdin": "auth login\n",
	} {
		if got := query("--plain", term); got != want {
			t.Errorf("%s: %q, want %q", term, got, want)
		}
	}
	if query("--json", "not-a-topic") != "[]\n" || !strings.Contains(query("--list", "not-a-topic"), "No commands matched") {
		t.Error("wrong no-match output")
	}
}

func TestCommandPlans(t *testing.T) {
	query := func(mode string, words ...string) string {
		t.Helper()
		cli := newInvocation("pc")
		args := append([]string{"help", mode}, words...)
		code, out, diag := cli.runForTestWithRunner(t, args, "", func(cli invocation, args []string) int {
			return cli.runWithConfigLoader(args, func() (config.Config, error) { t.Fatal("plan loaded configuration"); return config.Config{}, nil })
		})
		if code != 0 || diag != "" {
			t.Fatalf("%v: %d %q", args, code, diag)
		}
		return out
	}
	var rows []helpEntry
	if err := json.Unmarshal([]byte(query("--json", "plan.all")), &rows); err != nil || len(rows) != len(commandSummaries) || len(rows) != len(commandPlans) {
		t.Fatal(err, len(rows))
	}
	for _, row := range rows {
		p := row.Plan
		if p == nil || p.Before == "" || p.Effect == "" || p.Topic == "" {
			t.Fatalf("%+v", row)
		}
		selector := commandSelector(row.Command)
		if got := query("--plain", "plan."+p.Topic, selector); got != row.Command+"\n" {
			t.Errorf("%s: %q", selector, got)
		}
		text := query("--list", selector, "plan.all")
		for _, detail := range []string{p.Before, p.Effect, p.Check} {
			if !strings.Contains(text, detail) {
				t.Errorf("%s missing %s", selector, detail)
			}
		}
	}
	for terms, want := range map[string]string{
		"CMD.queue": "queue\n", "cmd.queue.rm plan.queue --force": "queue rm\n",
		"plan.all cmd.local.play --local": "local play\n", "PLAN.SESSION inconclusive": "auth verify\n",
		"plan.playback cmd.queue": "", "plan.unknown": "", "cmd.": "", "plan.": "", "cmd.queue cmd.pick": "", "plan.shell plan.session": "", "plan.all --for": "",
	} {
		if got := query("--plain", strings.Fields(terms)...); got != want {
			t.Errorf("%s: %q, want %q", terms, got, want)
		}
	}
}

func TestScopedFlagGuide(t *testing.T) {
	query := func(terms ...string) []flagDescription {
		t.Helper()
		code, out, diag := runForTest(t, append([]string{"help", "--json-flags"}, terms...), "")
		var rows []flagDescription
		if code != 0 || diag != "" || json.Unmarshal([]byte(out), &rows) != nil {
			t.Fatalf("%v: %d %q %q", terms, code, out, diag)
		}
		return rows
	}
	for _, row := range query() {
		if row.Conflicts != nil || row.Condition != "" {
			t.Fatal(row)
		}
	}
	for command := range commandSummaries {
		byFlag := map[string]flagDescription{}
		for _, row := range query(commandSelector(command)) {
			if !slices.Equal(row.Commands, []string{command}) || !slices.IsSorted(row.Conflicts) {
				t.Error(row)
			}
			byFlag[row.Flag] = row
		}
		for flag, row := range byFlag {
			for _, other := range row.Conflicts {
				if flag == other || !slices.Contains(byFlag[other].Conflicts, flag) {
					t.Error(command, flag, other)
				}
			}
		}
	}
	if rows := query("CMD.QUEUE", "--jsonl"); len(rows) != 1 || !slices.Equal(rows[0].Conflicts, []string{"--count", "--header", "--json", "--plain"}) {
		t.Error(rows)
	}
	if rows := query("cmd.local.status", "--plain"); len(rows) != 1 || len(rows[0].Conflicts) > 0 || !strings.Contains(rows[0].Condition, "precedence") {
		t.Error(rows)
	}
	if rows := query("cmd.queue", "cmd.queue.shows"); len(rows) != 0 {
		t.Error(rows)
	}
}
