package main

import (
	"encoding/json"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

func TestReportSchema(t *testing.T) {
	for _, section := range fieldGuide {
		for _, cmd := range section.commands {
			args := append([]string{commandSelector(cmd)}, strings.Fields(section.modes())...)
			root, err := schemaFor(args)
			if err != nil {
				t.Fatal(args, err)
			}
			for _, field := range section.fields {
				node := root
				for part := range strings.SplitSeq(field.path[1:], ".") {
					key, array := strings.CutSuffix(part, "[]")
					if key != "" {
						if key == field.leaf() && slices.Contains(node.Required, key) == strings.HasSuffix(field.kind, "?") {
							t.Fatal(args, field.path, node.Required)
						}
						node = node.Properties[key]
					}
					if array && node != nil {
						node = node.Items
					}
					if node == nil {
						t.Fatal(args, field.path)
					}
				}
				if strings.Join(node.Type, "|") != strings.TrimSuffix(field.kind, "?") || node.Description != field.note {
					t.Fatal(args, field.path, node)
				}
			}
		}
	}
	for name, layout := range plainTables {
		root, err := schemaFor([]string{commandSelector(name), "--jsonl"})
		if err != nil || !slices.Equal(root.Required, layout.names()[:layout.defaults]) {
			t.Fatal(name, root, err)
		}
		for _, field := range layout.fields {
			row, err := schemaFor([]string{commandSelector(name), "--jsonl", "key." + field.name})
			if err != nil || !slices.Equal(row.Required, []string{field.name}) || strings.Join(row.Properties[field.name].Type, "|") != columnType(name, field.name) {
				t.Fatal(field, row, err)
			}
		}
	}
}

func TestReportContractOptions(t *testing.T) {
	for _, mode := range contractModes {
		code, out, diag := runForTest(t, []string{"help", mode, " "}, "")
		if code != 2 || out != "" || !strings.Contains(diag, "cmd.") {
			t.Errorf("%s blank selector: %d %q %q", mode, code, out, diag)
		}
		for _, q := range []string{"", "cmd.now cmd.queue", "cmd.queue --jsonl --json", "cmd.queue key.title", "cmd.queue --jsonl key.title key.title", "cmd.queue.shows --jsonl key.title", "cmd.now --jsonl", "cmd.config.show", "cmd.help --bad"} {
			code, out, diag := runForTest(t, append([]string{"help", mode}, strings.Fields(q)...), "")
			if code != 2 || out != "" || diag == "" {
				t.Fatal(mode, q, code, out, diag)
			}
		}
	}
	code, out, diag := runForTest(t, []string{"help", "--schema", "cmd.auth.logout"}, "")
	var root reportSchema
	if code != 0 || diag != "" || json.Unmarshal([]byte(out), &root) != nil || root.Properties["warning"] == nil || root.Properties["method"] != nil || !slices.Contains(root.Required, "status") {
		t.Fatal(code, out, diag)
	}
}

func TestReportValidators(t *testing.T) {
	for _, runtime := range []struct {
		mode, executable string
		command          func(string) *exec.Cmd
	}{
		{"--jq-errors", "jq", func(src string) *exec.Cmd { return exec.Command("jq", "-c", src) }},
		{"--python-errors", "python3", func(src string) *exec.Cmd {
			return exec.Command("python3", "-I", "-c", src+`
import sys
print(json.dumps(issues(json.load(sys.stdin)), separators=(",", ":")))`)
		}},
		{"--js-errors", "node", func(src string) *exec.Cmd {
			return exec.Command("node", "--input-type=module", "-e", src+`
import {readFileSync} from "node:fs"
console.log(JSON.stringify(issues(JSON.parse(readFileSync(0, "utf8")))))`)
		}},
	} {
		t.Run(runtime.mode, func(t *testing.T) {
			if _, err := exec.LookPath(runtime.executable); err != nil {
				t.Skip(err)
			}
			for _, tc := range []struct{ args, input, want string }{
				{"cmd.help --json-examples", `[{"task":"private","args":[]},{"task":false}]`, `[{"path":[1,"args"],"expected":["array"],"actual":"missing"},{"path":[1,"task"],"expected":["string"],"actual":"boolean"}]`},
				{"cmd.queue --jsonl key.saved_seconds", `{"saved_seconds":null,"extra":false}`, "[]"},
				{"cmd.queue --jsonl key.saved_seconds", `{"saved_seconds":"private"}`, `[{"path":["saved_seconds"],"expected":["number","null"],"actual":"string"}]`},
				{"cmd.queue", `{}`, `[{"path":[],"expected":["array"],"actual":"object"}]`},
				{"cmd.queue --jsonl key.saved_seconds", `{"saved_seconds":false}`, `[{"path":["saved_seconds"],"expected":["number","null"],"actual":"boolean"}]`},
			} {
				code, filter, diag := runForTest(t, append([]string{"help", runtime.mode}, strings.Fields(tc.args)...), "")
				if code != 0 || diag != "" {
					t.Fatal(code, diag)
				}
				cmd := runtime.command(filter)
				cmd.Stdin = strings.NewReader(tc.input)
				out, err := cmd.CombinedOutput()
				if err != nil || strings.TrimSpace(string(out)) != tc.want {
					t.Errorf("%s: %s %v", tc.args, out, err)
				}
			}
		})
	}
}
