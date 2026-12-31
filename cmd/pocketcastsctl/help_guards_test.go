package main

import (
	"os/exec"
	"strings"
	"testing"
)

func TestFieldGuards(t *testing.T) {
	all := queryFields(t, "guard.all")
	if len(all) != len(queryFields(t)) || len(all) != len(queryFields(t, "guard.optional"))+len(queryFields(t, "guard.required")) {
		t.Fatal("guard coverage differs from field coverage")
	}
	for _, row := range all {
		if row.Guard == "" || strings.ContainsAny(row.Guard, "'\n") {
			t.Fatal(row)
		}
	}
	for _, terms := range []string{"guard.", "guard.other", "guard.optional guard.required", "cmd.queue guard.optional"} {
		if len(queryFields(t, strings.Fields(terms)...)) != 0 {
			t.Error(terms)
		}
	}
	for _, row := range queryFields(t) {
		if row.Guard != "" {
			t.Fatal(row)
		}
	}
	for _, row := range layoutMatches([]string{"--jsonl"}) {
		if row.Guard != "" {
			t.Fatal(row)
		}
	}
	if len(layoutMatches([]string{"guard.all", "--json"})) != 0 {
		t.Fatal("mixed formats")
	}
	lines := layoutMatches([]string{"guard.all"})
	if len(lines) != len(layoutMatches([]string{"--jsonl"})) {
		t.Fatal("incomplete column checks")
	}
	for _, row := range lines {
		if row.Format != "jsonl" || row.Guard == "" || strings.ContainsAny(row.Guard, "'\n") {
			t.Fatal(row)
		}
	}
}

func TestJQFieldGuards(t *testing.T) {
	jq, err := exec.LookPath("jq")
	if err != nil {
		t.Skip("jq unavailable")
	}
	for _, tc := range []struct{ terms, input, want string }{
		{"cmd.queue key.title", `[] [{"title":""}] [{"title":"ok"},{}] {} [null]`, "true true false false false"},
		{"cmd.now key.total", `{"queue":{"total":0}} {"queue":{}} {} {"queue":null}`, "true false false false"},
		{"cmd.doctor key.hint", `{"checks":[{}]} {"checks":[{"hint":null}]} {"checks":{}}`, "true false false"},
		{"cmd.help --json key.topic", `[{}] [{"plan":{}}] [{"plan":{"topic":"shell"}}] [{"plan":null}]`, "true false true false"},
		{"cmd.auth.verify key.verified", `{"verified":false} {"verified":0}`, "true false"},
	} {
		rows := queryFields(t, strings.Fields("guard.all "+tc.terms)...)
		if len(rows) != 1 {
			t.Fatalf("%s: %v", tc.terms, rows)
		}
		cmd := exec.Command(jq, "-c", rows[0].Guard)
		cmd.Stdin = strings.NewReader(tc.input)
		out, err := cmd.CombinedOutput()
		if err != nil || strings.Join(strings.Fields(string(out)), " ") != tc.want {
			t.Errorf("%s: %s %v", tc.terms, out, err)
		}
	}
	rows := layoutMatches([]string{"guard.all", "key.saved_seconds"})
	if len(rows) != 1 {
		t.Fatal(rows)
	}
	for _, tc := range []struct{ input, want string }{
		{`{"saved_seconds":null} {"saved_seconds":0}`, "true"},
		{`{} {"saved_seconds":0}`, "false"},
		{`{"saved_seconds":false}`, "false"},
	} {
		cmd := exec.Command(jq, "-n", "all(inputs; "+rows[0].Guard+")")
		cmd.Stdin = strings.NewReader(tc.input)
		out, err := cmd.CombinedOutput()
		if err != nil || strings.TrimSpace(string(out)) != tc.want {
			t.Errorf("%s: %s %v", tc.input, out, err)
		}
	}
}
