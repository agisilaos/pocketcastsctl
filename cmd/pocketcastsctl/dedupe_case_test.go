package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestDedupePreviewIgnoresUUIDCase(t *testing.T) {
	upper := strings.ToUpper(continueA)
	cli := newInvocation("pocketcastsctl")
	cli.continueFixture(t, `{"episodes":[{"uuid":"`+continueA+`","title":"One"},{"uuid":"`+upper+`","title":"Repeat"}]}`)
	code, out, stderr := cli.runForTest(t, strings.Fields("queue api dedupe --dry-run --json"), "")
	var plan struct {
		Changed bool
		Target  int      `json:"target_count"`
		Removed []string `json:"removed_uuids"`
	}
	if code != 0 || json.Unmarshal([]byte(out), &plan) != nil || !plan.Changed || plan.Target != 1 || len(plan.Removed) != 1 || plan.Removed[0] != upper {
		t.Fatalf("want second occurrence removed, got %d %q %q", code, out, stderr)
	}
}
