package main

import (
	"fmt"
	"slices"
	"strings"
)

const queueFilterUsage = " [--search q] [--unplayed|--in-progress] [--since date] [--before date]"
const queueEpisodeUsage = " [--show-id uuid]" + queueFilterUsage
const queueGroupUsage = " [--min-count N] [--top N] [--json|--plain|--jsonl] [--columns names] [--header]"
const queueListingUsage = " [--limit N] [--offset N]" + queueEpisodeUsage + " [--json|--plain|--jsonl|--count] [--columns names] [--header]"

var usageText = map[string]string{
	"web":          "pocketcastsctl web <login|play|pick|continue|pause|resume|status>",
	"web login":    "pocketcastsctl web login [--browser <name>]",
	"web play":     "pocketcastsctl web play <index|uuid|title> [--dry-run] [--browser <name>]",
	"web pick":     "pocketcastsctl web pick [--search q] [--browser <name>]",
	"web continue": "pocketcastsctl web continue [--dry-run] [--browser <name>]",
	"web pause":    "pocketcastsctl web pause [--browser <name>]",
	"web resume":   "pocketcastsctl web resume [--browser <name>]",
	"web status":   "pocketcastsctl web status [--json|--plain] [--browser <name>]",
	"pick":         "pocketcastsctl pick [--search q] [--from-start]",
	"continue":     "pocketcastsctl continue [--dry-run]",
	"alias":        "pocketcastsctl alias <bash|zsh|fish>",

	"config path":         "pocketcastsctl config path\n    Print the path without reading or creating the file. POCKETCASTS_CONFIG overrides the default.",
	"config sources":      "pocketcastsctl config sources [--json|--plain]",
	"config show":         "pocketcastsctl config show [--saved] [--json]",
	"config set":          "pocketcastsctl config set browser <name>",
	"auth login":          "pocketcastsctl auth login [--email address] [--password-stdin] [--force] [--no-input] [--json|--plain]",
	"auth import-browser": "pocketcastsctl auth import-browser --browser <chrome|dia|safari> [--profile name] [--force] [--no-input] [--json|--plain]",
	"auth refresh":        "pocketcastsctl auth refresh [--json|--plain]",
	"auth status":         "pocketcastsctl auth status [--json|--plain]",
	"auth verify":         "pocketcastsctl auth verify [--json|--plain]",
	"auth logout":         "pocketcastsctl auth logout [--json|--plain]",
	"queue shows":         "pocketcastsctl queue shows" + queueFilterUsage + queueGroupUsage,
	"queue stats":         "pocketcastsctl queue stats" + queueEpisodeUsage + " [--json]",
	"queue add":           "pocketcastsctl queue add [--dry-run] (<episode-uuid> | --episode-json json)",
	"queue rm":            "pocketcastsctl queue rm [--dry-run] [--force] [episode-uuid...]\n    Omit IDs in a terminal to choose one episode. Forced removal requires IDs.\n    Non-interactive removal requires --force. Use --dry-run to preview without confirmation.",
	"play":                "pocketcastsctl play [--from-start] [--dry-run] <index|uuid|title>",
	"pause":               "pocketcastsctl pause",
	"resume":              "pocketcastsctl resume",
	"stop":                "pocketcastsctl stop",
	"status":              "pocketcastsctl status [--json] [--plain]",
	"doctor explain":      "pocketcastsctl doctor explain (<code> | --list [terms ...]) [--json|--plain]",
	"setup":               setupUsage,

	"now":        "pocketcastsctl now [--watch | --json | --plain]",
	"completion": "pocketcastsctl completion <bash|zsh|fish>",
	"doctor":     "pocketcastsctl doctor [--json|--plain] [--quick] [--fix]",
	"auth":       "pocketcastsctl auth <login|import-browser|refresh|status|verify|logout>",
	"config":     "pocketcastsctl config <path|show|sources|set>",
	"queue":      "pocketcastsctl queue" + queueListingUsage,
}

func (cli commandHost) printUsage(topic string) {
	if usage, ok := usageText[topic]; ok {
		fmt.Fprintf(cli.stdout, "Usage:\n  %s\n", usage)
	}
}

func (cli commandHost) printUsageList(topics ...string) {
	fmt.Fprintln(cli.stdout, "Usage:")
	for _, topic := range topics {
		if usage, ok := usageText[topic]; ok {
			fmt.Fprintf(cli.stdout, "  %s\n", usage)
		}
	}
}

func isHelpArg(s string) bool {
	switch s {
	case "help", "-h", "--help":
		return true
	default:
		return false
	}
}

// customHelp is private to explicit help routing; command dispatch and aliases
// retain their own compatibility and parser rules.
var customHelp = map[string]func(commandHost){
	"":           commandHost.printRootHelp,
	"alias":      commandHost.printAliasHelp,
	"config":     commandHost.printConfigHelp,
	"auth":       commandHost.printAuthHelp,
	"web":        commandHost.printWebHelp,
	"queue":      commandHost.printQueueHelp,
	"completion": commandHost.printCompletionHelp,
	"doctor":     commandHost.printDoctorHelp,
	"setup":      commandHost.printSetupHelp,

	"now":        commandHost.printNowHelp,
	"auth login": func(cli commandHost) { fmt.Fprint(cli.stdout, authLoginHelpText()) },
}

func (cli commandHost) runHelp(args []string) int {
	if len(args) > 0 && slices.Contains(helpListModes, args[0]) {
		return cli.listHelp(args[0], args[1:])
	}
	for _, arg := range args {
		if arg == "" || strings.Contains(arg, " ") {
			return cli.unknownHelpTopic(args)
		}
	}
	out := cli.checkedStdout()
	cli.stdout = out
	topic := strings.Join(args, " ")
	if render, ok := customHelp[topic]; ok {
		render(cli)
	} else if _, ok := usageText[topic]; ok {
		cli.printUsage(topic)
	} else {
		return cli.unknownHelpTopic(args)
	}
	return cli.outputStatus("help", out.err)
}

func (cli commandHost) unknownHelpTopic(args []string) int {
	fmt.Fprintf(cli.stderr, "unknown help topic: %s\n\n", strings.Join(args, " "))
	if len(args) > 0 {
		cli.suggestTopic(strings.Join(args[:len(args)-1], " "), args[len(args)-1])
	}
	cli.printRootHelp()
	return 2
}

func isQueueListingFlag(arg string) bool {
	return strings.HasPrefix(arg, "-") && arg != "-" && arg != "--" && !isHelpArg(arg)
}

func (cli commandHost) printSetupHelp() {
	fmt.Fprint(cli.stdout, setupHelpText)
}

const setupUsage = "pocketcastsctl setup [--json|--plain] [--no-input]"

const setupHelpText = `Usage:
  ` + setupUsage + `

Recommended first-run flow:
  1. pocketcastsctl setup          Sign in or import a session in a terminal.
  2. pocketcastsctl queue          Choose a number from Up Next.
  3. If item 1 is listed, choose a player:
     pocketcastsctl play 1             On this Mac
     pocketcastsctl web play 1         In a signed-in Web Player tab

  Preview your selection with pocketcastsctl play 1 --dry-run.
  For Web Player controls, sign in separately in the browser and check
  pocketcastsctl web status. API verification alone cannot confirm playback.

  If Up Next is empty, add an episode in Pocket Casts and list it again.
  Importing a session leaves your Web Player browser setting unchanged.
  If setup can't find a valid browser session, enter y to switch to email.

Related commands:
  pocketcastsctl doctor --quick   Check local and Web Player requirements.
  pocketcastsctl auth verify      Verify the current API session.

Automation:
  --json, --plain and --no-input disable prompts. Skipped sign-in exits 0.
  Check api_verified in the setup report, then check Up Next separately.
  For unattended sign-in, see pocketcastsctl help auth login.
`

func authLoginHelpText() string {
	return "Usage:\n  " + usageText["auth login"] + "\n" + `
In a terminal, run pocketcastsctl auth login for a hidden password prompt.
With --json, --plain, --no-input or redirected stdin, supply both --email
and --password-stdin. Unset POCKETCASTS_ACCESS_TOKEN before saving a session.
Use --force only to skip confirmation when replacing saved credentials.

For unattended sign-in, pipe a password from a secret manager. For example,
with 1Password, replace the item reference and email address below:
  op read 'op://Private/Pocket Casts/password' |
    pocketcastsctl auth login --email person@example.com --password-stdin

Or import an existing signed-in browser session:
  pocketcastsctl auth import-browser --browser safari --no-input

Check the active session with pocketcastsctl auth verify --json.
`
}

func (cli commandHost) printNowHelp() {
	fmt.Fprint(cli.stdout, strings.TrimSpace(`
Usage:
  `+usageText["now"]+`

Examples:
  pocketcastsctl now
  pocketcastsctl now --watch
  pocketcastsctl now --json

Watch refreshes every five seconds. Press Ctrl+C to stop. Use --json or --plain for one snapshot.
`)+"\n")
}

func (cli commandHost) printConfigHelp() {
	cli.printUsageList("config path", "config show", "config sources", "config set")
}

func (cli commandHost) printAuthHelp() {
	cli.printUsageList("auth login", "auth import-browser", "auth refresh", "auth status", "auth verify", "auth logout")
}

func (cli commandHost) printWebHelp() {
	cli.printUsageList("web login", "web play", "web pause", "web resume", "web pick", "web continue", "web status")
}

func (cli commandHost) printCompletionHelp() {
	cli.printUsage("completion")
	fmt.Fprint(cli.stdout, `
Complete commands, flags and values in your shell. Load completion before the optional pc alias.

Install (zsh):
  mkdir -p ~/.zsh/completions
  pocketcastsctl completion zsh > ~/.zsh/completions/_pocketcastsctl
  fpath=(~/.zsh/completions $fpath)
  autoload -Uz compinit && compinit
  Add the fpath line to ~/.zshrc before compinit.

Install (bash):
  mkdir -p ~/.local/share/pocketcastsctl
  pocketcastsctl completion bash > ~/.local/share/pocketcastsctl/completion.bash
  source ~/.local/share/pocketcastsctl/completion.bash
  Add the source line to ~/.bash_profile for login shells or ~/.bashrc for non-login interactive shells.

Install (fish):
  mkdir -p ~/.config/fish/completions
  pocketcastsctl completion fish > ~/.config/fish/completions/pocketcastsctl.fish
  Start a new Fish shell to load the generated completions.
`)
}

func (cli commandHost) printDoctorHelp() {
	cli.printUsageList("doctor", "doctor explain")
}

func (cli commandHost) printRootHelp() {
	fmt.Fprintln(cli.stdout, `pocketcastsctl — Browse Up Next and play podcasts on your Mac.

Get started
  pocketcastsctl setup           Sign in to Pocket Casts
  pocketcastsctl queue           List Up Next
  pocketcastsctl now             Check playback and Up Next
  pocketcastsctl doctor          Diagnose setup problems

Listen with pocketcastsctl <command>
                       This Mac          Web Player
  Play item 1          play 1            web play 1
  Choose an episode    pick              web pick
  Unfinished episode   continue          web continue
  Pause                pause             web pause
  Resume paused audio  resume            web resume
  Check status         status            web status
  Stop                 stop              —

Explore
  pocketcastsctl help --list     Browse the command catalog
  pocketcastsctl help play       See playback options
  pocketcastsctl help queue      See queue commands and filters
  pocketcastsctl help <topic>    auth, config, doctor, web
  pocketcastsctl help alias      Set up the optional pc shortcut`)
}

func (cli commandHost) printQueueHelp() {
	cli.printUsage("queue")
	fmt.Fprintln(cli.stdout, `
Use the numbers from Up Next with pocketcastsctl play 1.
Use pocketcastsctl pick to choose interactively.
Use pocketcastsctl help --flags queue to explore filters and output formats.

Up Next commands`)
	cli.printUsageList("queue stats", "queue shows", "queue add", "queue rm")
}
