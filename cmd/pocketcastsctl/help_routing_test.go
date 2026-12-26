package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pocketcastsctl/internal/authn"
	"pocketcastsctl/internal/config"
)

func TestHelpExactUsageTopics(t *testing.T) {
	topics := []string{
		"config init", "config path", "config show", "config set",
		"auth import-browser", "auth refresh",
		"auth status", "auth verify", "auth logout",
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
	cli := newInvocation("pocketcastsctl")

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
				code, out, stderr := cli.runForTestWithRunner(t, strings.Fields(command), "", func(cli invocation, args []string) int {
					return cli.runWithConfigLoader(args, func() (config.Config, error) {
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
		{"auth", []string{"auth login", "auth import-browser", "auth refresh", "auth status", "auth verify", "auth logout"}, ""},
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

func TestFirstRunHelp(t *testing.T) {
	for _, tt := range []struct {
		topic string
		want  []string
	}{
		{"setup", []string{"pocketcastsctl queue api ls", "pocketcastsctl local play 1", "pocketcastsctl queue api play 1", "Web Player", "api_verified", "pocketcastsctl help auth login", "switch to email"}},
		{"auth login", []string{"--password-stdin", "op read", "pocketcastsctl auth import-browser --browser safari", "pocketcastsctl auth verify --json"}},
	} {
		for _, command := range []string{"help " + tt.topic, tt.topic + " --help"} {
			t.Run(command, func(t *testing.T) {
				code, stdout, stderr := runForTest(t, strings.Fields(command), "")
				text, other := stdout, stderr
				if strings.HasSuffix(command, "--help") {
					text, other = stderr, stdout
				}
				if code != 0 || other != "" || !strings.Contains(text, usageText[tt.topic]) {
					t.Fatalf("exit=%d stdout=%q stderr=%q", code, stdout, stderr)
				}
				for _, want := range tt.want {
					if !strings.Contains(text, want) {
						t.Errorf("missing %q in %s", want, command)
					}
				}
			})
		}
	}
}

func TestHelpSetupAliases(t *testing.T) {
	want, err := os.ReadFile(filepath.Join("..", "..", "docs", "help", "setup.txt"))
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
				t.Fatalf("alias %q differs from canonical setup help; run scripts/update-help.sh", topic)
			}
		})
	}
}

func TestHelpRejectsExtraWordsAndMissingTopicsWithoutConfig(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	_, root, _ := cli.runForTest(t, []string{"help"}, "")
	topics := []string{"missing", "auth missing", "queue api missing", "config set browser", "login", "queue api remove extra", "start unexpected", "getting-started unexpected", "version"}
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
			code, stdout, stderr := cli.runForTestWithRunner(t, append([]string{"help"}, args...), "", func(cli invocation, args []string) int {
				return cli.runWithConfigLoader(args, func() (config.Config, error) {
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
	cli := newInvocation("pocketcastsctl")

	for topic := range helpTopics {
		t.Run(topic, func(t *testing.T) {
			loads := 0
			code, stdout, stderr := cli.runForTestWithRunner(t, append([]string{"help"}, strings.Fields(topic)...), "", func(cli invocation, args []string) int {
				return cli.runWithConfigLoader(args, func() (config.Config, error) {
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

func TestConfigLeafHelp(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	t.Setenv(config.EnvConfigPath, path)
	if err := os.WriteFile(path, []byte("{broken"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, topic := range []string{"set", "path"} {
		_, want, _ := runForTest(t, []string{"help", "config", topic}, "")
		for _, flag := range []string{"-h", "--help"} {
			t.Run(topic+flag, func(t *testing.T) {
				code, out, stderr := runForTest(t, []string{"config", topic, flag}, "")
				if code != 0 || out != want || out == "" || stderr != "" {
					t.Fatalf("exit=%d stdout=%q stderr=%q", code, out, stderr)
				}
				if code, _, _ := runForTest(t, []string{"config", topic, flag, "extra"}, ""); code != 2 {
					t.Fatalf("extra argument returned %d", code)
				}
			})
		}
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != "{broken" {
		t.Fatalf("config changed: %q, %v", b, err)
	}
}

func TestCompatibilityHelp(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	oldStore, oldBrowser := cli.credentialStoreFactory, cli.browserReaderFactory
	t.Cleanup(func() { cli.credentialStoreFactory, cli.browserReaderFactory = oldStore, oldBrowser })
	cli.credentialStoreFactory = func() authn.Store { t.Error("help constructed credential store"); return newCommandMemoryStore() }
	cli.browserReaderFactory = func() authn.BrowserReader { t.Error("help constructed browser reader"); return commandBrowserReader{} }
	runHelpOnly := func(t *testing.T, cmd string) (int, string, string) {
		return cli.runForTestWithRunner(t, strings.Fields(cmd), "", func(cli invocation, args []string) int {
			return cli.runWithConfigLoader(args, func() (config.Config, error) {
				t.Error("help loaded config")
				return config.Config{}, errors.New("bad config")
			})
		})
	}
	for _, tc := range []struct {
		alias, target string
		deprecated    bool
	}{
		{"start", "setup", true}, {"getting-started", "setup", true}, {"queue api remove", "queue api rm", false},
	} {
		t.Run(tc.alias, func(t *testing.T) {
			_, want, _ := runHelpOnly(t, "help "+tc.target)
			code, out, stderr := runHelpOnly(t, "help "+tc.alias)
			if code != 0 || out != want || out == "" || stderr != "" {
				t.Errorf("explicit help exit=%d, stderr=%q", code, stderr)
			}
			for _, flag := range []string{"-h", "--help"} {
				_, _, usage := runHelpOnly(t, tc.target+" "+flag)
				code, out, stderr := runHelpOnly(t, tc.alias+" "+flag)
				expected := usage
				if tc.deprecated {
					expected = fmt.Sprintf("warning: `%s` is deprecated; use `pocketcastsctl %s`\n", tc.alias, tc.target) + usage
				}
				if code != 0 || out != "" || usage == "" || stderr != expected {
					t.Errorf("%s exit=%d stdout=%q stderr=%q, want %q", flag, code, out, stderr, expected)
				}
			}
		})
	}
}

func TestQueueFlagHelpSkipsCredentialSetup(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	previous := cli.credentialStoreFactory
	t.Cleanup(func() { cli.credentialStoreFactory = previous })
	cli.credentialStoreFactory = func() authn.Store {
		t.Error("queue help constructed a credential store")
		return newCommandMemoryStore()
	}
	code, stdout, stderr := cli.runForTest(t, []string{"queue", "api", "ls", "--help"}, "")
	if code != 0 || stdout != "" || !strings.Contains(stderr, "-plain") {
		t.Fatalf("exit=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
}
