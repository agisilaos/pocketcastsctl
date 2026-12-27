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
	_, releases, _ := strings.Cut(releaseDoc(t, "CHANGELOG.md"), "\n## [")
	version, _, ok := strings.Cut(releases, "]")
	if !ok || !strings.Contains(intro, "/tree/"+version+"#readme") {
		t.Errorf("link the current release %q before installation", version)
	}
	for _, previous := range []string{"v0.4.0", "v0.3.0", "v0.2.0"} {
		if !strings.Contains(intro, "/tree/"+previous+"#readme") {
			t.Errorf("missing instructions for %s", previous)
		}
	}
	_, warning, found := strings.Cut(intro, "> [!WARNING]")
	warning, _, _ = strings.Cut(warning, "\n\n")
	if !found || !strings.Contains(warning, "(#upgrading-from-v040)") {
		t.Error("link the v0.4.0 upgrade instructions in the warning before installation")
	}
	if !strings.Contains(intro, "#upgrading-from-v030") || !strings.Contains(intro, "POCKETCASTS_CONFIG") {
		t.Error("warn custom profile users before installation")
	}
	_, upgrade, ok := strings.Cut(readme, "## Upgrading from v0.2.0\n")
	upgrade, _, _ = strings.Cut(upgrade, "\n## ")
	if !ok || !strings.Contains(upgrade, "docs/automation.md#removed-aliases") || !strings.Contains(upgrade, "docs/automation.md#queue-output") {
		t.Error("missing upgrade guidance for removed aliases or queue output")
	}
	for _, name := range []string{"authentication", "automation", "configuration", "playback", "queue", "shell-completion", "troubleshooting"} {
		path := "docs/" + name + ".md"
		guide := releaseDoc(t, path)
		if !strings.Contains(readme, "("+path+")") || !strings.Contains(guide, "/blob/"+version+"/"+path+")") {
			t.Errorf("%s: missing README entry or link to %s guide", path, version)
		}
		for _, anchor := range []string{"upgrading-from-v040", "upgrading-from-v030", "upgrading-from-v020"} {
			if !strings.Contains(guide, "../README.md#"+anchor) {
				t.Errorf("%s: missing upgrade link to %s", path, anchor)
			}
		}
		if strings.Contains(guide, "#coming-next") || strings.Contains(guide, "after v0.2.0") {
			t.Errorf("%s: stale preview notice", path)
		}
	}
}

func TestReleaseDocsCustomProfileUpgrade(t *testing.T) {
	for path, heading := range map[string]string{
		"README.md":        "## Upgrading from v0.3.0",
		"docs/playback.md": "### Process management and upgrades",
	} {
		_, section, _ := strings.Cut(releaseDoc(t, path), heading+"\n")
		section, _, _ = strings.Cut(section, "\n##")
		for _, term := range []string{
			"POCKETCASTS_CONFIG", "state.json", "delete", "`now`", "`now --watch`",
			"`local status`", "`local stop`", "`stop`", "`resume`", "`--local`",
		} {
			if !strings.Contains(section, term) {
				t.Errorf("%s: missing %q in the v0.3.0 playback state warning", path, term)
			}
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
