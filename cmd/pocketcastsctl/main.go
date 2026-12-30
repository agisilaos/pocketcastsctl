package main

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"

	"pocketcastsctl/internal/config"
	"pocketcastsctl/internal/localplayback"
)

var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
)

func main() {
	worker := localplayback.EnableWorker()
	cli := newInvocation(os.Args[0])
	cli.worker = worker
	os.Exit(cli.run(os.Args[1:]))
}

type configLoader func() (config.Config, error)

func (cli invocation) run(args []string) int {
	return cli.runWithConfigLoader(args, config.Load)
}

func (cli invocation) runWithConfigLoader(args []string, loadConfig configLoader) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		return cli.runHelp(nil)
	}
	if args[0] == "help" {
		return cli.runHelp(args[1:])
	}
	if args[0] == "--version" || args[0] == "version" {
		return cli.plainStatus("version", cli.writeLine(cli.versionText))
	}

	shortcut := args[0]
	args, warning := resolveCompatibilityAlias(args)
	if warning != "" {
		fmt.Fprintln(cli.stderr, warning)
	}
	args = rewriteAliases(args)

	if _, known := usageText[args[0]]; !known || strings.Contains(args[0], " ") {
		return cli.unknownCommand(args[0])
	}
	if !requiresConfig(args) {
		return cli.dispatch(args, config.Default(), loadConfig)
	}
	if slices.ContainsFunc(args[1:], isHelpArg) {
		topic, argumentStart := commandTopic(args)
		if hasDirectGroupHelp(topic, args[argumentStart:]) {
			return cli.dispatch(args, config.Default(), loadConfig)
		}
		if help, ok := cli.probeDirectFlagHelp(args, topic, argumentStart); ok {
			out := cli.checkedStderr()
			out.WriteString(help)
			if hasLocalVariant(shortcut) && args[0] != "local" {
				fmt.Fprintf(out, "\nFor local playback use pocketcastsctl %s --local. See pocketcastsctl help %s.\n", shortcut, shortcut)
			}
			if out.err != nil {
				return 1
			}
			return 0
		}
	}

	cfg, err := loadConfig()
	if err != nil {
		return cli.configLoadFailure(err)
	}
	return cli.dispatch(args, cfg, loadConfig)
}

func (cli invocation) dispatch(args []string, cfg config.Config, loadConfig configLoader) int {
	switch args[0] {
	case "config":
		return cli.runConfig(args[1:])
	case "setup":
		return cli.runSetup(args[1:], cfg, loadConfig)
	case "continue":
		return cli.runContinue(args[1:], cfg)
	case "now":
		return cli.runNow(args[1:], cfg, loadConfig)
	case "doctor":
		return cli.runDoctor(args[1:], cfg)
	case "auth":
		return cli.runAuth(args[1:], cfg)
	case "local":
		return cli.runLocal(args[1:], cfg)
	case "web":
		return cli.runWeb(args[1:], cfg)
	case "play":
		return cli.runPlay(args[1:], cfg, context.Background())
	case "pick":
		return cli.runPick(args[1:], cfg, context.Background())
	case "queue":
		return cli.runQueue(args[1:], cfg)
	case "alias":
		return cli.runAlias(args[1:])
	case "completion":
		return cli.runCompletion(args[1:])
	default:
		return cli.unknownCommand(args[0])
	}
}

func (cli commandHost) unknownCommand(word string) int {
	fmt.Fprintf(cli.stderr, "unknown command: %s\n\n", word)
	cli.suggestTopic("", word)
	cli.printRootHelp()
	return 2
}

func requiresConfig(args []string) bool {
	switch args[0] {
	case "config", "completion", "alias":
		return false
	case "doctor":
		return len(args) < 2 || args[1] != "explain"
	case "local":
		if len(args) == 1 {
			return false
		}
		switch args[1] {
		case "pause", "resume", "stop", "status":
			return false
		default:
			return true
		}
	case "auth", "web":
		return len(args) > 1
	case "queue":
		return len(args) == 1 || !isHelpArg(args[1])
	default:
		return true
	}
}

func hasDirectGroupHelp(topic string, args []string) bool {
	if len(args) == 0 {
		return false
	}
	switch topic {
	case "auth", "local", "queue", "web":
		return isHelpArg(args[0])
	case "doctor", "setup":
		return args[0] == "-h" || args[0] == "--help"
	default:
		return false
	}
}

// Each word extends a registered topic. Stop before flags and operands so
// a long list of episode IDs never becomes part of a help lookup.
func commandTopic(args []string) (string, int) {
	var topic string
	for i, word := range args {
		if strings.HasPrefix(word, "-") || strings.Contains(word, " ") {
			return topic, i
		}
		candidate := word
		if i > 0 {
			candidate = topic + " " + word
		}
		if _, ok := usageText[candidate]; !ok {
			return topic, i
		}
		topic = candidate
	}
	return topic, len(args)
}

func hasHelpSubtopics(topic string) bool {
	prefix := topic + " "
	for candidate := range usageText {
		if strings.HasPrefix(candidate, prefix) {
			return true
		}
	}
	return false
}

func (cli invocation) probeDirectFlagHelp(args []string, topic string, argumentStart int) (string, bool) {
	if topic == "queue" && (argumentStart >= len(args) || !isQueueListingFlag(args[argumentStart])) {
		return "", false
	}
	if topic == "" || !strings.Contains(usageText[topic], "--") {
		return "", false
	}
	found := false
	for _, arg := range args[argumentStart:] {
		if arg == "-h" || arg == "--help" {
			found = true
			break
		}
		if topic == "setup" && !strings.HasPrefix(arg, "-") {
			return "", false
		}
	}
	if !found {
		return "", false
	}

	if hasHelpSubtopics(topic) && topic != "doctor" && topic != "setup" && topic != "queue" {
		return "", false
	}
	probe := &flagHelpProbeState{}
	// Only the copy doing this parse can write the probe.
	cli.helpProbe = probe
	cli.dispatch(args, config.Default(), config.Load)
	return probe.output.String(), probe.requested
}

func formatVersion(version, commit, date string) string {
	return "pocketcastsctl " + version + " (" + commit + ") " + date
}
