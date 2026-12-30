package main

import (
	"fmt"
	"slices"
	"strings"
)

const queueFilterUsage = " [--limit N] [--offset N] [--search q] [--show-id uuid] [--unplayed|--in-progress] [--since date] [--before date] [--publication state] [--occurrence kind] [--audio state]"
const queueGroupUsage = " [--min-count N] [--top N] [--json|--plain|--jsonl] [--columns names] [--header]"
const queueListingUsage = queueFilterUsage + " [--json|--plain|--jsonl|--count|--raw] [--columns names] [--header]\n    --raw ignores --search and --limit. Omit other filters and use zero offset with --raw."

var usageText = map[string]string{
	"alias": "pocketcastsctl alias <bash|zsh|fish>",

	"config init":         "pocketcastsctl config init [--force]",
	"config path":         "pocketcastsctl config path\n    Print the path without reading or creating the file. POCKETCASTS_CONFIG overrides the default.",
	"config sources":      "pocketcastsctl config sources [--setting name] [--overrides] [--json|--plain|--jsonl] [--columns names] [--header]",
	"config show":         "pocketcastsctl config show [--saved] [--json] [--reveal-secrets]",
	"config set":          "pocketcastsctl config set browser <name>",
	"auth login":          "pocketcastsctl auth login [--email address] [--password-stdin] [--force] [--no-input] [--json|--plain]",
	"auth import-browser": "pocketcastsctl auth import-browser --browser <chrome|dia|safari> [--profile name] [--force] [--no-input] [--json|--plain]",
	"auth refresh":        "pocketcastsctl auth refresh [--json|--plain]",
	"auth status":         "pocketcastsctl auth status [--json|--plain]",
	"auth verify":         "pocketcastsctl auth verify [--json|--plain]",
	"auth logout":         "pocketcastsctl auth logout [--json|--plain]",
	"web login":           "pocketcastsctl web login [--browser <name>] [--browser-app <app>] [--url url]",
	"web play":            "pocketcastsctl web play [--browser <name>] [--browser-app <app>] [--url-contains needle]",
	"web pause":           "pocketcastsctl web pause [--browser <name>] [--browser-app <app>] [--url-contains needle]",
	"web toggle":          "pocketcastsctl web toggle [--browser <name>] [--browser-app <app>] [--url-contains needle]",
	"web status":          "pocketcastsctl web status [--details] [--json|--plain] [--browser <name>] [--browser-app <app>] [--url-contains needle]",
	"queue ls":            "pocketcastsctl queue ls [--json|--plain|--jsonl|--count] [--columns names] [--header] [--search q] [--offset N] [--limit N] [--browser <name>] [--browser-app <app>] [--url-contains needle]",
	"queue api shows":     "pocketcastsctl queue api shows" + queueFilterUsage + queueGroupUsage,
	"queue api stats":     "pocketcastsctl queue api stats" + queueFilterUsage + " [--json|--plain]",
	"queue api ls":        "pocketcastsctl queue api ls" + queueListingUsage,
	"queue api add":       "pocketcastsctl queue api add [--dry-run] (--uuid id [--podcast id] [--title t] [--published rfc3339] [--url audioUrl] | --episode-json json) [--raw]",
	"queue api rm":        "pocketcastsctl queue api rm [--dry-run] [--force] [--no-input] [--raw] [episode-uuid...]\n    Omit IDs in a terminal to choose one episode. Forced removal requires IDs.\n    Non-interactive removal requires --force. Use --dry-run to preview without confirmation.",
	"queue api play":      "pocketcastsctl queue api play <index|uuid|title> [--search q] [--dry-run] [--browser <name>] [--browser-app <app>] [--url-contains needle] [--web-base url]",
	"queue api pick":      "pocketcastsctl queue api pick [--search q] [--limit N] [--recent] [--unplayed|--in-progress] [--no-play] [--browser <name>] [--browser-app <app>] [--url-contains needle] [--web-base url]",
	"queue api bump":      "pocketcastsctl queue api bump <index|uuid> [--dry-run] [--json|--raw]",
	"queue api move":      "pocketcastsctl queue api move <index|uuid> <to-index> [--dry-run] [--json|--raw]",
	"queue api dedupe":    "pocketcastsctl queue api dedupe [--dry-run] [--json|--raw]",
	"local pick":          "pocketcastsctl local pick [--search q] [--limit N] [--recent] [--unplayed|--in-progress] [--from-start]",
	"local play":          "pocketcastsctl local play [--from-start] [--dry-run] <index|uuid|title>",
	"local pause":         "pocketcastsctl local pause",
	"local resume":        "pocketcastsctl local resume",
	"local stop":          "pocketcastsctl local stop",
	"local status":        "pocketcastsctl local status [--json] [--plain]",
	"doctor explain":      "pocketcastsctl doctor explain (<code> | --list [terms ...]) [--json|--plain]",
	"setup":               setupUsage,
	"setup run":           "pocketcastsctl setup run [--json|--plain] [--no-input]",
	"setup check":         "pocketcastsctl setup check [--json|--plain] [--no-input]",
	"setup verify":        "pocketcastsctl setup verify [--json|--plain] [--no-input]",
	"continue":            "pocketcastsctl continue [--dry-run] [--local | [--browser <name>] [--browser-app <app>] [--url-contains needle] [--web-base url]]",
	"now":                 "pocketcastsctl now [--watch [--interval duration] [--max-updates N] | --interactive | --json | --plain] [--verify-auth]",
	"completion":          "pocketcastsctl completion <bash|zsh|fish>",
	"doctor":              "pocketcastsctl doctor [--json|--plain] [--quick] [--fix]",
	"auth":                "pocketcastsctl auth <login|import-browser|refresh|status|verify|logout>",
	"config":              "pocketcastsctl config <init|path|show|sources|set>",
	"web":                 "pocketcastsctl web <login|play|pause|toggle|status> [--browser <name>] [--browser-app <app>]",
	"queue":               "pocketcastsctl queue" + queueListingUsage,
	"queue api":           "pocketcastsctl queue api <ls|stats|shows|add|rm|play|pick|bump|move|dedupe>",
	"local":               "pocketcastsctl local <pick|play|pause|resume|stop|status>",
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
	"":                 commandHost.printRootHelp,
	"alias":            commandHost.printAliasHelp,
	"config":           commandHost.printConfigHelp,
	"auth":             commandHost.printAuthHelp,
	"web":              commandHost.printWebHelp,
	"queue":            commandHost.printQueueHelp,
	"queue api":        commandHost.printQueueAPIHelp,
	"local":            commandHost.printLocalHelp,
	"completion":       commandHost.printCompletionHelp,
	"doctor":           commandHost.printDoctorHelp,
	"setup":            commandHost.printSetupHelp,
	"now":              commandHost.printNowHelp,
	"auth login":       func(cli commandHost) { fmt.Fprint(cli.stdout, authLoginHelpText()) },
	"queue api bump":   queueReorderHelp("queue api bump"),
	"queue api move":   queueReorderHelp("queue api move"),
	"queue api dedupe": queueReorderHelp("queue api dedupe"),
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
	if len(args) == 1 {
		if target, ok := playbackShortcuts[args[0]]; ok {
			cli.printPlaybackShortcut(args[0], target)
			return cli.outputStatus("help", out.err)
		}
	}
	canonical, _ := resolveCompatibilityAlias(args)
	topic := strings.Join(canonical, " ")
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

// Keep browser shortcuts deterministic even when a local player is active.
// Only a leading --local selects a different parser. Later tokens may be
// browser flag values or literal operands after --.
var playbackShortcuts = map[string]string{
	"play":   "queue api play",
	"pause":  "web pause",
	"status": "web status",
	"toggle": "web toggle",
	"resume": "local resume",
	"stop":   "local stop",
}

func hasLocalVariant(name string) bool {
	return name == "play" || name == "pause" || name == "status"
}

func (cli commandHost) printPlaybackShortcut(name, target string) {
	fmt.Fprintln(cli.stdout, "Usage:")
	fmt.Fprintln(cli.stdout, "  "+strings.Replace(usageText[target], "pocketcastsctl "+target, "pocketcastsctl "+name, 1))
	if hasLocalVariant(name) {
		fmt.Fprintln(cli.stdout, "  "+strings.Replace(usageText["local "+name], "pocketcastsctl local "+name, "pocketcastsctl "+name+" --local", 1))
		fmt.Fprintln(cli.stdout, "Uses the Web Player by default. Put --local immediately after the command for local playback.")
		if name == "play" {
			fmt.Fprintln(cli.stdout, "Use index:N for a displayed queue position, id:PREFIX for an ID, or title:TEXT for a numeric or hexadecimal title.")
			fmt.Fprintln(cli.stdout, "With --search, a bare result number that also labels a different queue position is ambiguous, even for repeated episodes.")
		}
	} else {
		fmt.Fprintln(cli.stdout, "Runs pocketcastsctl "+target+".")
	}
}

func isQueueListingFlag(arg string) bool {
	return strings.HasPrefix(arg, "-") && arg != "-" && arg != "--" && !isHelpArg(arg)
}

// Compatibility aliases share the canonical parser and help. Only direct
// invocations of deprecated spellings emit a warning.
type compatibilityAlias struct {
	name, target []string
	deprecated   bool
}

var compatibilityAliases = []compatibilityAlias{
	{name: []string{"start"}, target: []string{"setup"}, deprecated: true},
	{name: []string{"getting-started"}, target: []string{"setup"}, deprecated: true},
	{name: []string{"queue", "api", "remove"}, target: []string{"queue", "api", "rm"}},
}

func resolveCompatibilityAlias(args []string) ([]string, string) {
	for _, alias := range compatibilityAliases {
		n := len(alias.name)
		if len(args) < n || !slices.Equal(args[:n], alias.name) {
			continue
		}
		var warning string
		if alias.deprecated {
			warning = fmt.Sprintf("warning: `%s` is deprecated; use `pocketcastsctl %s`", strings.Join(alias.name, " "), strings.Join(alias.target, " "))
		}
		return slices.Concat(alias.target, args[n:]), warning
	}
	return args, ""
}

func rewriteAliases(args []string) []string {
	if len(args) == 0 {
		return args
	}
	if target, ok := playbackShortcuts[args[0]]; ok {
		if hasLocalVariant(args[0]) && len(args) > 1 && args[1] == "--local" {
			return slices.Concat([]string{"local", args[0]}, args[2:])
		}
		expanded := make([]string, 0, len(args)+2)
		for word := range strings.FieldsSeq(target) {
			expanded = append(expanded, word)
		}
		return append(expanded, args[1:]...)
	}
	if args[0] == "queue" && (len(args) == 1 || isQueueListingFlag(args[1])) {
		return slices.Concat([]string{"queue", "api", "ls"}, args[1:])
	}
	return args
}

func (cli commandHost) printSetupHelp() {
	fmt.Fprint(cli.stdout, setupHelpText)
}

const setupUsage = "pocketcastsctl setup [check|verify] [--json|--plain] [--no-input]"

const setupHelpText = `Usage:
  ` + setupUsage + `

Recommended first-run flow:
  1. pocketcastsctl setup          Sign in or import a session in a terminal.
  2. pocketcastsctl queue          Choose a number from Up Next.
  3. If item 1 is listed, choose a player:
     pocketcastsctl play --local 1     On this Mac
     pocketcastsctl play 1             In a signed-in Web Player tab

  Preview your selection with pocketcastsctl play 1 --dry-run.
  For Web Player controls, sign in separately in the browser and check
  pocketcastsctl web status. API verification alone cannot confirm playback.

  If Up Next is empty, add an episode in Pocket Casts and list it again.
  Importing a session leaves your Web Player browser setting unchanged.
  If setup can't find a valid browser session, enter y to switch to email.

Modes:
  Default  Sign in and verify the API session. Web Player optional.
  check    Require Web Player readiness. For diagnostic details, use pocketcastsctl doctor --quick.
  verify   Produce a setup report. For a session check, use pocketcastsctl auth verify.

Automation:
  --json, --plain and --no-input disable prompts. Skipped sign-in exits 0.
  Check api_verified in setup or verify reports, then check Up Next separately.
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
  pocketcastsctl now --watch --interval 3s
  pocketcastsctl now --watch --max-updates 10
  pocketcastsctl now --json

Watch and interactive mode each require human output. Use --json or --plain
for one snapshot. With --interactive, press Enter to skip the suggested action.
--interval takes a positive duration such as 3s or 1m (default 5s).
--max-updates limits snapshots in watch mode (0 = unlimited).
`)+"\n")
}

func (cli commandHost) printConfigHelp() {
	cli.printUsageList("config init", "config path", "config show", "config sources", "config set")
}

func (cli commandHost) printAuthHelp() {
	cli.printUsageList("auth login", "auth import-browser", "auth refresh", "auth status", "auth verify", "auth logout")
}

func (cli commandHost) printWebHelp() {
	cli.printUsageList("web login", "web play", "web pause", "web toggle", "web status")
}

const queueReorderNotice = `
Preview only · Queue reordering
  queue api bump      Move an episode to the front
  queue api move      Move an episode to another position
  queue api dedupe    Remove duplicate episodes

  Use --dry-run to preview changes. These commands never change Up Next.
`

func queueReorderHelp(topic string) func(commandHost) {
	return func(cli commandHost) {
		fs, _, _, _ := cli.newQueueReorderFlags(topic)
		fs.SetOutput(cli.stdout)
		fs.Usage()
	}
}

func queueReorderHelpText(topic string) string {
	var description, example string
	switch topic {
	case "queue api bump":
		description = "Preview moving an episode to the front of Up Next.\nUse index:N to choose a specific occurrence of a repeated episode."
		example = "bump 3"
	case "queue api move":
		description = "Preview moving an episode to another position in Up Next.\nUse index:N for the source occurrence and a one-based number for the destination."
		example = "move 5 1"
	case "queue api dedupe":
		description = "Preview removing duplicates from Up Next, keeping the first occurrence of each episode."
		example = "dedupe"
	}
	return fmt.Sprintf(`%s

Usage:
  %s

Examples:
  pocketcastsctl queue api %s --dry-run
  pocketcastsctl queue api %s --dry-run --json

Preview only
  To prevent data loss during sync, this command never changes your queue.

Exit codes
  0  Preview succeeded or no change was needed.
  1  A change was requested without --dry-run, or the queue could not be read.
  2  Invalid arguments.

Flags:
`, description, usageText[topic], example, example)
}

func (cli commandHost) printLocalHelp() {
	cli.printUsageList("local pick", "local play", "local pause", "local resume", "local stop", "local status")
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
                       Web Player          This Mac
  Play item 1          play 1              play --local 1
  Unfinished episode   continue            continue --local (requires mpv)
  Pause                pause               pause --local
  Resume paused audio  web play            resume
  Check status         status              status --local
  Stop                 —                   stop

Explore
  pocketcastsctl help --list     Browse the command catalog
  pocketcastsctl help play       See playback options
  pocketcastsctl help queue      See queue commands and filters
  pocketcastsctl help <topic>    auth, config, doctor, local, web
  pocketcastsctl help alias      Set up the optional pc shortcut`)
}

func (cli commandHost) printQueueHelp() {
	cli.printUsage("queue")
	fmt.Fprintln(cli.stdout, `
Use the numbers from Up Next with pocketcastsctl play 1.
For listing flags and filters, see pocketcastsctl help queue api ls.

Web Player links
  pocketcastsctl queue ls   List visible episode links. These numbers are separate from Up Next.

Up Next commands`)
	cli.printQueueOperations()
}

func (cli commandHost) printQueueAPIHelp() {
	cli.printQueueOperations("queue api ls")
}

func (cli commandHost) printQueueOperations(topics ...string) {
	cli.printUsageList(append(topics, "queue api stats", "queue api shows", "queue api add", "queue api rm", "queue api play", "queue api pick")...)
	fmt.Fprint(cli.stdout, queueReorderNotice)
}
