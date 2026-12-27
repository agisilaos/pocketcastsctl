package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pocketcastsctl/internal/config"
)

func TestUsageRegistryContainsCriticalTopics(t *testing.T) {
	critical := []string{
		"config init",
		"auth refresh",
		"web status",
		"queue api rm",
		"doctor explain",
	}
	for _, k := range critical {
		if _, ok := usageText[k]; !ok {
			t.Fatalf("usageText missing key %q", k)
		}
	}
}

func TestRunHelpQueueAPIRmIncludesUsage(t *testing.T) {
	code, stdout, stderr := runForTest(t, []string{"help", "queue", "api", "rm"}, "")
	if code != 0 {
		t.Fatalf("code = %d, stderr=%q", code, stderr)
	}
	if !strings.Contains(stdout, "Usage:") {
		t.Fatalf("stdout missing Usage header: %q", stdout)
	}
	if !strings.Contains(stdout, usageText["queue api rm"]) {
		t.Fatalf("stdout missing usage line for queue api rm: %q", stdout)
	}
}

func TestWebStatusHelpIncludesDetails(t *testing.T) {
	code, stdout, stderr := runForTest(t, []string{"help", "web", "status"}, "")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0; stderr=%q", code, stderr)
	}
	if !strings.Contains(stdout, "--details") {
		t.Fatalf("stdout missing --details: %q", stdout)
	}
	if !strings.Contains(stdout, "--json|--plain") {
		t.Fatalf("stdout does not mark output modes as exclusive: %q", stdout)
	}
}

func TestDirectHelpRejectsQuotedCommandWordsOnce(t *testing.T) {
	_, root, _ := runForTest(t, []string{"--help"}, "")
	for _, broken := range []bool{false, true} {
		if broken {
			path := filepath.Join(t.TempDir(), "config.json")
			t.Setenv(config.EnvConfigPath, path)
			if err := os.WriteFile(path, []byte("{"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		code, out, diag := runForTest(t, []string{"queue api rm", "--help"}, "")
		if code != 2 || diag != "unknown command: queue api rm\n\n" || out != root {
			t.Errorf("quoted root, broken config %t: exit %d, root copies %d, stderr %q", broken, code, strings.Count(out, root), diag)
		}
	}
}

func TestDirectHelpDoesNotProbeQuotedSubcommand(t *testing.T) {
	code, out, diag := runForTest(t, []string{"queue", "api rm", "--help"}, "")
	if code != 2 || diag != "unknown queue subcommand: api rm\n" || out != "" {
		t.Errorf("exit %d, stdout %q, stderr %q", code, out, diag)
	}
}

func TestCommandTopicWorkIndependentOfOperandCount(t *testing.T) {
	args := []string{"queue", "api", "rm", "--dry-run"}
	for range 256 {
		args = append(args, "a1111111-1111-1111-1111-111111111111")
	}
	cost := func(argv []string) float64 {
		return testing.AllocsPerRun(5, func() {
			if topic, n := commandTopic(argv); topic != "queue api rm" || n != 3 {
				t.Fatalf("topic %q ends at %d", topic, n)
			}
		})
	}
	if one, many := cost(args[:5]), cost(args); many > one+1 {
		t.Fatalf("help lookup allocated %.0f times with one ID and %.0f times with 256 IDs", one, many)
	}
}

func TestCommandTopicRecognizesEveryUsage(t *testing.T) {
	for name := range usageText {
		words := strings.Fields(name)
		if got, n := commandTopic(words); got != name || n != len(words) {
			t.Errorf("topic %q matched %q after %d words", name, got, n)
		}
	}
}
