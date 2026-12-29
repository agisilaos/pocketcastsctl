package main

import (
	"strings"
	"testing"
)

func TestWebQueueListRejectsInvalidArgumentsBeforeBrowser(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	const helpHint = "hint: Run pocketcastsctl help queue ls for usage."
	const conflict = "error: Choose either --json or --plain.\n"
	for _, tt := range []struct {
		name string
		args []string
		want string
	}{
		{"bare title", []string{"Design"}, "error: Unexpected argument \"Design\".\nhint: To search episodes, use --search.\n\n  pocketcastsctl queue ls --search \"Design\"\n"},
		{"shell expression", []string{"$(date)"}, "error: Unexpected argument \"$(date)\".\nhint: To search episodes, use --search.\n"},
		{"invisible character", []string{"Design\u200bNotes"}, "error: Unexpected argument \"Design\\u200bNotes\".\nhint: To search episodes, use --search.\n"},
		{"extra after limit", []string{"--limit", "5", "extra"}, "error: Unexpected argument \"extra\".\n" + helpHint + "\n"},
		{"after terminator", []string{"--", "extra"}, "error: Unexpected argument \"extra\".\n" + helpHint + "\n"},
		{"missing browser", []string{"--browser", "missing", "extra"}, "error: Unexpected argument \"extra\".\n" + helpHint + "\n"},
		{"already searching", []string{"--search", "Design", "Notes"}, "error: Unexpected argument \"Notes\".\n" + helpHint + "\n"},
		{"both formats", []string{"--json", "--plain"}, conflict},
		{"reverse order", []string{"--plain", "--json"}, conflict},
		{"before controller options", []string{"--url-contains=", "--json", "--plain"}, conflict},
	} {
		t.Run(tt.name, func(t *testing.T) {
			writeSmokeConfig(t, "https://example.invalid")
			probe := cli.installWebRuntimeProbe(t)
			code, out, err := cli.runForTest(t, append([]string{"queue", "ls"}, tt.args...), "")
			if code != 2 || out != "" || err != tt.want || len(probe.applicationNames) != 0 || len(probe.controllerOptions) != 0 {
				t.Fatalf("exit=%d stdout=%q stderr=%q browser=%+v", code, out, err, probe)
			}
		})
	}
}

func TestWebQueueListHelp(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	probe := cli.installWebRuntimeProbe(t)
	for _, tt := range []struct {
		args []string
		want string
	}{
		{[]string{"help", "queue", "ls"}, "[--json|--plain|--jsonl|--count]"},
		{[]string{"queue", "ls", "--help"}, "cannot combine with --plain"},
	} {
		code, out, err := cli.runForTest(t, tt.args, "")
		if code != 0 || len(probe.applicationNames) != 0 || len(probe.controllerOptions) != 0 ||
			!strings.Contains(out+err, tt.want) {
			t.Errorf("%v: exit=%d stdout=%q stderr=%q browser=%+v", tt.args, code, out, err, probe)
		}
	}
}

func TestWebQueueListSearch(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	cli.setupWebActionFakeOsa(t, `[{"title":"History","href":"h"},{"title":"Design Notes","href":"d"},{"title":"Design Talk","href":"t"}]`)
	code, out, err := cli.runForTest(t, []string{"queue", "ls", "--browser", "safari", "--search", "Design", "--limit", "1", "--plain", "--json=false"}, "")
	if code != 0 || out != "2\tDesign Notes\td\n" || err != "" {
		t.Fatalf("exit=%d stdout=%q stderr=%q", code, out, err)
	}
}

func TestWebQueuePaging(t *testing.T) {
	cli := newInvocation("pocketcastsctl")
	cli.setupWebActionFakeOsa(t, `[{"title":"History","href":"h"},{"title":"Design Notes","href":"d"},{"title":"Design Talk","href":"t"}]`)
	for _, tc := range []struct{ args, want string }{
		{"--offset 1 --plain", "3\tDesign Talk\tt\n"},
		{"--offset 2 --count", "0\n"},
		{"--offset 1 --count", "1\n"},
	} {
		code, out, diag := cli.runForTest(t, strings.Fields("queue ls --browser safari --search Design "+tc.args), "")
		if code != 0 || out != tc.want || diag != "" {
			t.Errorf("%s: %d %q %q", tc.args, code, out, diag)
		}
	}
}
