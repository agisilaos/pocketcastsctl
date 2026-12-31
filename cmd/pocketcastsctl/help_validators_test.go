package main

import (
	"os/exec"
	"strings"
	"testing"
)

func TestReportMask(t *testing.T) {
	for _, runtime := range []struct {
		mode, exe string
		args      []string
		driver    string
	}{
		{"--python-errors", "python3", []string{"-I", "-c"}, `
import sys
value = json.load(sys.stdin)
before = json.dumps(value)
try:
    result = mask(value)
except ValueError as error:
    print(error)
else:
    print(json.dumps(result, sort_keys=True, separators=(",", ":")))
    if isinstance(result, list) and result:
        result[0]["args"].append("changed")
assert json.dumps(value) == before
`},
		{"--js-errors", "node", []string{"--input-type=module", "-e"}, `
import {readFileSync} from "node:fs"
const value = JSON.parse(readFileSync(0, "utf8"))
const before = JSON.stringify(value)
try {
  const result = mask(value)
  console.log(JSON.stringify(result))
  if (Array.isArray(result) && result.length) result[0].args.push("changed")
} catch (error) {
  if (!(error instanceof TypeError)) throw error
  console.log(error.message)
}
if (JSON.stringify(value) !== before) throw new Error("mutated input")
`},
	} {
		t.Run(runtime.mode, func(t *testing.T) {
			if _, err := exec.LookPath(runtime.exe); err != nil {
				t.Skip(err)
			}
			for _, tc := range []struct{ args, input, want string }{
				{"cmd.queue --jsonl key.title key.saved_seconds key.has_audio", `{"title":"private","has_audio":true,"saved_seconds":null,"extra":"private"}`, `{"has_audio":false,"saved_seconds":null,"title":""}`},
				{"cmd.queue --jsonl key.position", `{"position":42}`, `{"position":0}`},
				{"cmd.help --json-examples", `[{"task":"private","args":["private",{"private":42}],"other":true}]`, `[{"args":["",""],"task":""}]`},
				{"cmd.now --offline", `{"status":"stopped"}`, `{"status":""}`},
				{"cmd.queue", `[{"title":"private"}]`, "report shape mismatch"},
				{"cmd.queue --jsonl key.saved_seconds", `{"saved_seconds":false}`, "report shape mismatch"},
			} {
				src := reportProgram(t, runtime.mode+" "+tc.args)
				cmd := exec.Command(runtime.exe, append(runtime.args, src+runtime.driver)...)
				cmd.Stdin = strings.NewReader(tc.input)
				out, err := cmd.CombinedOutput()
				if err != nil || strings.TrimSpace(string(out)) != tc.want {
					t.Errorf("%s: %v got %s want %s", tc.args, err, out, tc.want)
				}
			}
		})
	}
}
