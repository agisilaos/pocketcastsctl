package main

import (
	"os"
	"strings"
	"testing"
)

func releaseDoc(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile("../../" + path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestReleaseDocsNavigation(t *testing.T) {
	readme := releaseDoc(t, "README.md")
	intro, _, _ := strings.Cut(readme, "## Install")
	if !strings.Contains(intro, "v0.3.0") || !strings.Contains(intro, "/tree/v0.2.0") {
		t.Error("identify the target version and link the v0.2.0 instructions before installation")
	}
	_, upgrade, ok := strings.Cut(readme, "## Upgrading from v0.2.0\n")
	upgrade, _, _ = strings.Cut(upgrade, "\n## ")
	if !ok || !strings.Contains(upgrade, "docs/automation.md#removed-aliases") || !strings.Contains(upgrade, "docs/automation.md#queue-output") {
		t.Error("missing upgrade guidance for removed aliases or queue output")
	}
	for _, name := range []string{"authentication", "automation", "configuration", "playback", "queue", "shell-completion", "troubleshooting"} {
		path := "docs/" + name + ".md"
		guide := releaseDoc(t, path)
		if !strings.Contains(readme, "("+path+")") || !strings.Contains(guide, "../README.md#upgrading-from-v020") {
			t.Errorf("%s: missing README or upgrade link", path)
		}
		if strings.Contains(guide, "#coming-next") || strings.Contains(guide, "after v0.2.0") {
			t.Errorf("%s: stale preview notice", path)
		}
	}
}

func TestReleaseDocsExamples(t *testing.T) {
	readme := releaseDoc(t, "README.md")
	_, usage, _ := strings.Cut(readme, "## Usage\n")
	usage, _, _ = strings.Cut(usage, "\n## ")
	for _, example := range []string{
		"queue", "queue --search \"Design\"", "play 1", "play --local 1",
		"play \"Design Engineering\" --dry-run", "play --local \"Design Engineering\"",
		"continue --dry-run", "continue", "continue --local",
	} {
		if !strings.Contains(usage, "\npocketcastsctl "+example+"\n") {
			t.Errorf("missing usage example: %s", example)
		}
		args := strings.Fields(example)
		code, help, stderr := runForTest(t, []string{"help", args[0]}, "")
		if code != 0 {
			t.Fatalf("help %s: %s", args[0], stderr)
		}
		for _, arg := range args[1:] {
			if strings.HasPrefix(arg, "--") && !strings.Contains(help, arg) {
				t.Errorf("%s: flag %s missing from help", example, arg)
			}
		}
	}
}
