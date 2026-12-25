package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pocketcastsctl/internal/config"
)

func TestHelpExactUsageTopics(t *testing.T) {
	topics := []string{
		"config init", "config path", "config show", "config set",
		"auth login", "auth import-browser", "auth refresh", "auth sync", "auth tabs",
		"auth status", "auth verify", "auth clear", "auth logout",
		"web login", "web tabs", "web play", "web pause", "web toggle", "web next", "web prev", "web status",
		"queue ls", "queue api ls", "queue api add", "queue api rm", "queue api play",
		"queue api pick",
		"local pick", "local play", "local pause", "local resume", "local stop", "local status",
		"har summarize", "har graphql", "har redact", "doctor explain",
		"setup run", "setup check", "setup auth", "setup verify",
	}
	for _, topic := range topics {
		t.Run(topic, func(t *testing.T) {
			usage, ok := usageText[topic]
			if !ok {
				t.Fatalf("missing usage key %q", topic)
			}
			code, stdout, stderr := runForTest(t, append([]string{"help"}, strings.Fields(topic)...), "")
			want := fmt.Sprintf("Usage:\n  %s\n", usage)
			if code != 0 || stdout != want || stderr != "" {
				t.Fatalf("code=%d stdout=%q stderr=%q; want stdout=%q", code, stdout, stderr, want)
			}
		})
	}
}

func TestQueueReorderHelp(t *testing.T) {
	for _, tc := range []struct {
		action, description, example string
	}{
		{"bump", "front of Up Next", "bump 3 --dry-run"},
		{"move", "another position in Up Next", "move 5 1 --dry-run"},
		{"dedupe", "first occurrence", "dedupe --dry-run"},
	} {
		topic := "queue api " + tc.action
		for _, command := range []string{"help " + topic, topic + " --help"} {
			t.Run(command, func(t *testing.T) {
				code, out, stderr := runForTestWithRunner(t, strings.Fields(command), "", func(args []string) int {
					return runWithConfigLoader(args, func() (config.Config, error) {
						t.Fatal("help tried to load config")
						return config.Config{}, nil
					})
				})
				text, other := out, stderr
				if strings.HasSuffix(command, "--help") {
					text, other = stderr, out
				}
				if code != 0 || other != "" || strings.Contains(text, "final mutation call") {
					t.Fatalf("exit=%d stdout=%q stderr=%q", code, out, stderr)
				}
				for _, want := range []string{
					tc.description, "Usage:\n  " + usageText[topic], "Preview only",
					"pocketcastsctl queue api " + tc.example + "\n",
					"pocketcastsctl queue api " + tc.example + " --json",
					"never changes your queue", "0  Preview succeeded or no change was needed",
					"1  A change was requested without --dry-run", "2  Invalid arguments",
					"--raw", "accepted for compatibility", "no effect on output",
				} {
					if !strings.Contains(text, want) {
						t.Fatalf("missing %q in:\n%s", want, text)
					}
				}
			})
		}
	}
}

func TestHelpParentOrdering(t *testing.T) {
	const previewNotice = `
Queue reordering (preview only)
  bump      Move an episode to the front
  move      Move an episode to another position
  dedupe    Remove duplicate episodes

  Use --dry-run to preview changes. These commands never change Up Next.
`
	tests := []struct {
		topic string
		keys  []string
		tail  string
	}{
		{"config", []string{"config init", "config path", "config show", "config set"}, ""},
		{"auth", []string{"auth login", "auth import-browser", "auth refresh", "auth status", "auth verify", "auth logout"}, "\nDeprecated: auth sync, auth tabs, auth clear\n"},
		{"web", []string{"web login", "web tabs", "web play", "web pause", "web toggle", "web next", "web prev", "web status"}, ""},
		{"queue", []string{"queue", "queue ls", "queue api ls", "queue api add", "queue api rm", "queue api play", "queue api pick", "queue api bump", "queue api move", "queue api dedupe"}, previewNotice},
		{"queue api", []string{"queue api ls", "queue api add", "queue api rm", "queue api play", "queue api pick", "queue api bump", "queue api move", "queue api dedupe"}, previewNotice},
		{"local", []string{"local pick", "local play", "local pause", "local resume", "local stop", "local status"}, ""},
		{"har", []string{"har summarize", "har graphql", "har redact"}, ""},
		{"doctor", []string{"doctor", "doctor explain"}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.topic, func(t *testing.T) {
			want := "Usage:\n"
			for _, key := range tt.keys {
				usage, ok := usageText[key]
				if !ok {
					t.Fatalf("missing usage key %q", key)
				}
				want += "  " + usage + "\n"
			}
			want += tt.tail
			code, stdout, stderr := runForTest(t, append([]string{"help"}, strings.Fields(tt.topic)...), "")
			if code != 0 || stdout != want || stderr != "" {
				t.Fatalf("code=%d stdout=%q stderr=%q; want stdout=%q", code, stdout, stderr, want)
			}
		})
	}
}

func TestHelpSetupAliases(t *testing.T) {
	want, err := os.ReadFile(filepath.Join("..", "..", "docs", "help", "start.txt"))
	if err != nil {
		t.Fatal(err)
	}
	for _, topic := range []string{"setup", "start", "getting-started"} {
		t.Run(topic, func(t *testing.T) {
			code, stdout, stderr := runForTest(t, []string{"help", topic}, "")
			if code != 0 || stderr != "" {
				t.Fatalf("code=%d stderr=%q", code, stderr)
			}
			if stdout != string(want) {
				t.Fatalf("alias %q differs from canonical start help; run scripts/update-help.sh", topic)
			}
		})
	}
}

func TestHelpRejectsExtraWordsAndMissingTopicsWithoutConfig(t *testing.T) {
	_, root, _ := runForTest(t, []string{"help"}, "")
	topics := []string{"missing", "auth missing", "queue api missing", "config set browser", "login", "queue api remove", "version"}
	for topic := range helpTopics {
		if topic != "" {
			topics = append(topics, topic+" unexpected", topic+" unexpected more")
		}
	}
	arguments := [][]string{{""}, {"auth login"}, {"queue api", "rm"}, {"config init"}, {"auth", " login"}, {"auth", "login "}}
	for _, topic := range topics {
		arguments = append(arguments, strings.Fields(topic))
	}
	for _, args := range arguments {
		t.Run(fmt.Sprintf("%q", args), func(t *testing.T) {
			loads := 0
			code, stdout, stderr := runForTestWithRunner(t, append([]string{"help"}, args...), "", func(args []string) int {
				return runWithConfigLoader(args, func() (config.Config, error) {
					loads++
					return config.Config{}, errors.New("malformed config")
				})
			})
			wantErr := "unknown help topic: " + strings.Join(args, " ") + "\n\n"
			if code != 2 || stdout != root || stderr != wantErr || loads != 0 {
				t.Fatalf("code=%d loads=%d stdout=%q stderr=%q", code, loads, stdout, stderr)
			}
		})
	}
}

func TestAllExplicitHelpSkipsConfigLoader(t *testing.T) {
	for topic := range helpTopics {
		t.Run(topic, func(t *testing.T) {
			loads := 0
			code, stdout, stderr := runForTestWithRunner(t, append([]string{"help"}, strings.Fields(topic)...), "", func(args []string) int {
				return runWithConfigLoader(args, func() (config.Config, error) {
					loads++
					return config.Config{}, errors.New("config must not load")
				})
			})
			if code != 0 || loads != 0 || stdout == "" || stderr != "" {
				t.Fatalf("code=%d loads=%d stdout=%q stderr=%q", code, loads, stdout, stderr)
			}
		})
	}
}
