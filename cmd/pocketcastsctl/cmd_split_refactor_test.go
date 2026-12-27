package main

import "testing"

func TestRunUnknownSubcommand(t *testing.T) {
	for _, group := range []string{"queue", "local"} {
		t.Run(group, func(t *testing.T) {
			code, stdout, stderr := runForTest(t, []string{group, "nope"}, "")
			if code != 2 || stdout != "" || stderr != "unknown "+group+" subcommand: nope\n" {
				t.Fatalf("exit=%d stdout=%q stderr=%q", code, stdout, stderr)
			}
		})
	}
}
