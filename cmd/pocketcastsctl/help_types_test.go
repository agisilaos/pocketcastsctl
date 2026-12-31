package main

import (
	"strings"
	"testing"
)

func TestReportTypes(t *testing.T) {
	for _, tc := range []struct {
		args               string
		python, typescript []string
	}{
		{"cmd.queue", []string{`"uuid": str,`, "Report: typing.TypeAlias = list[ReportItem]"}, []string{`"uuid": string;`, "export type Report = ReportItem[];"}},
		{"cmd.doctor", []string{`"checks": list[Report_checks_item]`, `"hint": typing.NotRequired[str]`, `"suggested_fixes": list[str]`}, []string{`"checks": Report_checks_item[]`, `"hint"?: string`, `"suggested_fixes": string[]`}},
		{"cmd.web.status", []string{`"progress_percent": typing.NotRequired[float]`}, []string{`"progress_percent"?: number`}},
		{"cmd.now", []string{`"meta": typing.NotRequired[dict[str, str]]`, `"local": Report_local`, `"total": int`}, []string{`"meta"?: Record<string, string>`, `"local": Report_local`, `"total": number`}},
		{"cmd.queue --jsonl key.saved_seconds key.has_audio", []string{`"has_audio": bool`, `"saved_seconds": int | None`}, []string{`"has_audio": boolean`, `"saved_seconds": number | null`}},
	} {
		for mode, patterns := range map[string][]string{"--python": tc.python, "--typescript": tc.typescript} {
			args := append([]string{"help", mode}, strings.Fields(tc.args)...)
			code, out, diag := runForTest(t, args, "")
			if code != 0 || diag != "" {
				t.Fatal(args, code, diag)
			}
			for _, pattern := range patterns {
				if !strings.Contains(out, pattern) {
					t.Errorf("%v missing %q in %s", args, pattern, out)
				}
			}
			if tc.args == "cmd.now" && strings.Contains(out, `"web"`) {
				t.Error("dashboard includes browser state")
			}
			if strings.Contains(tc.args, "--jsonl") && strings.Contains(out, `"title"`) {
				t.Errorf("%v included an unselected column", args)
			}
		}
	}
}
