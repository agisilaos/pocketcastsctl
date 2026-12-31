package main

import (
	"go/parser"
	"go/token"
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
			checkTypeOutput(t, tc.args, mode, patterns)
		}
	}
}

func TestNativeReportTypes(t *testing.T) {
	for _, tc := range []struct {
		args            string
		swift, goFields []string
	}{
		{"cmd.queue", []string{"typealias Report = [ReportItem]", "let uuid: String"}, []string{"type Report = []ReportItem", "UUID string `json:\"uuid\"`"}},
		{"cmd.doctor", []string{"let checks: [ReportChecksItem]", "let hint: String?", "let suggestedFixes: [String]"}, []string{"Checks []ReportChecksItem", "Hint *string `json:\"hint,omitempty\"`", "SuggestedFixes []string"}},
		{"cmd.now", []string{"let meta: [String: String]?", "let local: ReportLocal"}, []string{"Meta *map[string]string", "Local ReportLocal", "Total int64"}},
		{"cmd.web.status", []string{"let progressPercent: Double?", "case progressPercent = \"progress_percent\""}, []string{"ProgressPercent *float64"}},
		{"cmd.help --json-fields", []string{"case guardFilter = \"guard\"", "let guardFilter: String?"}, []string{"Guard *string"}},
		{"cmd.queue --jsonl key.saved_seconds key.has_audio", []string{"let savedSeconds: Int64?", "let hasAudio: Bool"}, []string{"SavedSeconds *int64 `json:\"saved_seconds\"`", "HasAudio bool"}},
	} {
		for mode, patterns := range map[string][]string{"--swift": tc.swift, "--go": tc.goFields} {
			checkTypeOutput(t, tc.args, mode, patterns)
		}
	}
}

func TestGoReportSyntax(t *testing.T) {
	for _, section := range fieldGuide {
		args := append([]string{commandSelector(section.commands[0])}, strings.Fields(section.modes())...)
		schema, err := schemaFor(args)
		if err != nil {
			t.Fatal(args, err)
		}
		if _, err := parser.ParseFile(token.NewFileSet(), "report.go", schema.declarations("--go"), parser.AllErrors); err != nil {
			t.Errorf("%v: %v", args, err)
		}
	}
}

func checkTypeOutput(t *testing.T, query, mode string, patterns []string) {
	t.Helper()
	args := append([]string{"help", mode}, strings.Fields(query)...)
	code, out, diag := runForTest(t, args, "")
	if code != 0 || diag != "" {
		t.Fatal(args, code, diag)
	}
	for _, pattern := range patterns {
		if !strings.Contains(out, pattern) {
			t.Errorf("%v missing %q in %s", args, pattern, out)
		}
	}
	if query == "cmd.now" && strings.Contains(out, "progress_percent") {
		t.Errorf("%v included browser progress", args)
	}
	if strings.Contains(query, "--jsonl") && strings.Contains(out, `"title"`) {
		t.Errorf("%v included an unselected column", args)
	}
}
