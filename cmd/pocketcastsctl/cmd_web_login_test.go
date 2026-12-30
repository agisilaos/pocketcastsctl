package main

import (
	"strings"
	"testing"
)

func TestRunWebLoginRejectsEmptyURL(t *testing.T) {
	cli := newInvocation("pocketcastsctl")
	cli.applicationAvailable = func(string) bool { return true }
	cli.lookPath = func(name string) (string, error) {
		t.Fatalf("unexpected lookup of %q for an empty URL", name)
		return "", nil
	}
	code, _, stderr := cli.runForTest(t, []string{"web", "login", "--url", ""}, "")
	if code != 1 {
		t.Fatalf("exit code = %d, want 1", code)
	}
	if !strings.Contains(stderr, "web login failed: url cannot be empty") {
		t.Fatalf("stderr missing empty-url error: %q", stderr)
	}
}
