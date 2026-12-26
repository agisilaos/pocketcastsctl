package main

import (
	"fmt"
	"os"
	"slices"
	"strings"
)

var usageText = map[string]string{
	"alias": "pocketcastsctl alias <bash|zsh|fish>",

	"config init":         "pocketcastsctl config init [--force]",
	"config path":         "pocketcastsctl config path",
	"config show":         "pocketcastsctl config show [--saved] [--json] [--reveal-secrets]",
	"config set":          "pocketcastsctl config set browser <name>",
	"auth login":          "pocketcastsctl auth login [--email address] [--password-stdin] [--force] [--no-input] [--json|--plain]",
	"auth import-browser": "pocketcastsctl auth import-browser --browser <chrome|dia|safari> [--profile name] [--force] [--no-input] [--json|--plain]",
	"auth refresh":        "pocketcastsctl auth refresh [--json|--plain]",
	"auth status":         "pocketcastsctl auth status [--json|--plain]",
	"auth verify":         "pocketcastsctl auth verify [--json|--plain]",
	"auth logout":         "pocketcastsctl auth logout [--json|--plain]",
	"web login":           "pocketcastsctl web login [--browser <name>] [--browser-app <app>] [--url url]",
	"web tabs":            "pocketcastsctl web tabs [--browser <name>] [--browser-app <app>] [--json|--plain]",
	"web play":            "pocketcastsctl web play [--browser <name>] [--browser-app <app>] [--url-contains needle]",
	"web pause":           "pocketcastsctl web pause [--browser <name>] [--browser-app <app>] [--url-contains needle]",
	"web toggle":          "pocketcastsctl web toggle [--browser <name>] [--browser-app <app>] [--url-contains needle]",
	"web next":            "pocketcastsctl web next [--browser <name>] [--browser-app <app>] [--url-contains needle]",
	"web prev":            "pocketcastsctl web prev [--browser <name>] [--browser-app <app>] [--url-contains needle]",
	"web status":          "pocketcastsctl web status [--details] [--json|--plain] [--browser <name>] [--browser-app <app>] [--url-contains needle]",
	"queue ls":            "pocketcastsctl queue ls [--json|--plain] [--search q] [--limit N] [--browser <name>] [--browser-app <app>] [--url-contains needle]",
	"queue api ls":        "pocketcastsctl queue api ls [--limit N] [--search q] [--json|--plain|--raw]",
	"queue api add":       "pocketcastsctl queue api add (--uuid id --podcast id --title t --published rfc3339 --url audioUrl) | (--episode-json json) [--raw]",
	"queue api rm":        "pocketcastsctl queue api rm [--dry-run] [--force|--no-input] [--raw] <episode-uuid...>",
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
	"har summarize":       "pocketcastsctl har summarize [--host host] [--json] <file.har>",
	"har graphql":         "pocketcastsctl har graphql [--host host] [--json] <file.har>",
	"har redact":          "pocketcastsctl har redact <in.har> <out.har>",
	"doctor explain":      "pocketcastsctl doctor explain <code> [--json]",
	"setup":               "pocketcastsctl setup [run|check|auth|verify] [--json|--plain] [--no-input]",
	"setup run":           "pocketcastsctl setup run [--json|--plain] [--no-input]",
	"setup check":         "pocketcastsctl setup check [--json|--plain] [--no-input]",
	"setup auth":          "pocketcastsctl setup auth [--json|--plain] [--no-input]",
	"setup verify":        "pocketcastsctl setup verify [--json|--plain] [--no-input]",
	"continue":            "pocketcastsctl continue [--local] [--dry-run] [--browser <name>] [--browser-app <app>] [--url-contains needle] [--web-base url]",
	"now":                 "pocketcastsctl now [--watch] [--interactive] [--interval 5s] [--max-updates N] [--verify-auth] [--json|--plain]",
	"completion":          "pocketcastsctl completion [zsh|bash|fish]",
	"doctor":              "pocketcastsctl doctor [--json|--plain] [--quick|--full] [--fix [--apply]]",
	"auth":                "pocketcastsctl auth <login|import-browser|refresh|status|verify|logout>",
	"config":              "pocketcastsctl config <init|path|show|set>",
	"web":                 "pocketcastsctl web <login|tabs|play|pause|toggle|next|prev|status> [--browser <name>] [--browser-app <app>]",
	"queue":               "pocketcastsctl queue [--limit N] [--search q] [--json|--plain|--raw]",
	"queue api":           "pocketcastsctl queue api <ls|add|rm|play|pick|bump|move|dedupe>",
	"local":               "pocketcastsctl local <pick|play|pause|resume|stop|status>",
	"har":                 "pocketcastsctl har <summarize|graphql|redact>",
}

func printUsage(topic string) {
	if usage, ok := usageText[topic]; ok {
		fmt.Printf("Usage:\n  %s\n", usage)
	}
}

func printUsageList(topics ...string) {
	fmt.Println("Usage:")
	for _, topic := range topics {
		if usage, ok := usageText[topic]; ok {
			fmt.Printf("  %s\n", usage)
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

// helpTopics is private to explicit help routing; command dispatch and aliases
// retain their own compatibility and parser rules.
var helpTopics = map[string]func(){
	"":                    printRootHelp,
	"alias":               printAliasHelp,
	"config":              printConfigHelp,
	"auth":                printAuthHelp,
	"web":                 printWebHelp,
	"queue":               printQueueHelp,
	"queue api":           printQueueAPIHelp,
	"local":               printLocalHelp,
	"har":                 printHARHelp,
	"completion":          printCompletionHelp,
	"doctor":              printDoctorHelp,
	"setup":               printSetupHelp,
	"continue":            usageHelp("continue"),
	"now":                 printNowHelp,
	"config init":         usageHelp("config init"),
	"config path":         usageHelp("config path"),
	"config show":         usageHelp("config show"),
	"config set":          usageHelp("config set"),
	"auth login":          func() { fmt.Print(authLoginHelpText()) },
	"auth import-browser": usageHelp("auth import-browser"),
	"auth refresh":        usageHelp("auth refresh"),
	"auth status":         usageHelp("auth status"),
	"auth verify":         usageHelp("auth verify"),
	"auth logout":         usageHelp("auth logout"),
	"web login":           usageHelp("web login"),
	"web tabs":            usageHelp("web tabs"),
	"web play":            usageHelp("web play"),
	"web pause":           usageHelp("web pause"),
	"web toggle":          usageHelp("web toggle"),
	"web next":            usageHelp("web next"),
	"web prev":            usageHelp("web prev"),
	"web status":          usageHelp("web status"),
	"queue ls":            usageHelp("queue ls"),
	"queue api ls":        usageHelp("queue api ls"),
	"queue api add":       usageHelp("queue api add"),
	"queue api rm":        usageHelp("queue api rm"),
	"queue api play":      usageHelp("queue api play"),
	"queue api pick":      usageHelp("queue api pick"),
	"queue api bump":      queueReorderHelp("queue api bump"),
	"queue api move":      queueReorderHelp("queue api move"),
	"queue api dedupe":    queueReorderHelp("queue api dedupe"),
	"local pick":          usageHelp("local pick"),
	"local play":          usageHelp("local play"),
	"local pause":         usageHelp("local pause"),
	"local resume":        usageHelp("local resume"),
	"local stop":          usageHelp("local stop"),
	"local status":        usageHelp("local status"),
	"har summarize":       usageHelp("har summarize"),
	"har graphql":         usageHelp("har graphql"),
	"har redact":          usageHelp("har redact"),
	"doctor explain":      usageHelp("doctor explain"),
	"setup run":           usageHelp("setup run"),
	"setup check":         usageHelp("setup check"),
	"setup auth":          usageHelp("setup auth"),
	"setup verify":        usageHelp("setup verify"),
}

func usageHelp(topic string) func() {
	return func() { printUsage(topic) }
}

func runHelp(args []string) int {
	for _, arg := range args {
		if arg == "" || strings.Contains(arg, " ") {
			return unknownHelpTopic(args)
		}
	}
	if len(args) == 1 {
		if target, ok := playbackShortcuts[args[0]]; ok {
			printPlaybackShortcut(args[0], target)
			return 0
		}
	}
	canonical, _ := resolveCompatibilityAlias(args)
	render, ok := helpTopics[strings.Join(canonical, " ")]
	if !ok {
		return unknownHelpTopic(args)
	}
	render()
	return 0
}

func unknownHelpTopic(args []string) int {
	fmt.Fprintf(os.Stderr, "unknown help topic: %s\n\n", strings.Join(args, " "))
	printRootHelp()
	return 2
}

// Keep browser shortcuts deterministic even when a local player is active.
// Only a leading --local selects a different parser. Later tokens may be
// browser flag values or literal operands after --.
var playbackShortcuts = map[string]string{
	"play":   "queue api play",
	"pause":  "web pause",
	"status": "web status",
	"next":   "web next",
	"prev":   "web prev",
	"toggle": "web toggle",
	"resume": "local resume",
	"stop":   "local stop",
}

func hasLocalVariant(name string) bool {
	return name == "play" || name == "pause" || name == "status"
}

func printPlaybackShortcut(name, target string) {
	fmt.Println("Usage:")
	fmt.Println("  " + strings.Replace(usageText[target], "pocketcastsctl "+target, "pocketcastsctl "+name, 1))
	if hasLocalVariant(name) {
		fmt.Println("  " + strings.Replace(usageText["local "+name], "pocketcastsctl local "+name, "pocketcastsctl "+name+" --local", 1))
		fmt.Println("Uses the Web Player by default. Put --local immediately after the command for local playback.")
		if name == "play" {
			fmt.Println("Use index:N for a displayed queue position, id:PREFIX for an ID, or title:TEXT for a numeric or hexadecimal title.")
			fmt.Println("With --search, a bare result number that also labels a different queue position is ambiguous, even for repeated episodes.")
		}
	} else {
		fmt.Println("Runs pocketcastsctl " + target + ".")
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
			return append([]string{"local", args[0]}, args[2:]...)
		}
		return append(strings.Fields(target), args[1:]...)
	}
	if args[0] == "queue" && (len(args) == 1 || isQueueListingFlag(args[1])) {
		return append([]string{"queue", "api", "ls"}, args[1:]...)
	}
	return args
}

func printRootHelp() {
	fmt.Print(strings.TrimSpace(`
pocketcastsctl controls Pocket Casts playback and queue workflows from macOS.

Start here:
  pocketcastsctl setup
  pocketcastsctl now
  pocketcastsctl doctor
  pocketcastsctl help setup

Common tasks:
  Open the now-playing cockpit:
  pocketcastsctl now
  pocketcastsctl now --watch

  Run guided setup:
  pocketcastsctl setup

  Authenticate without opening a browser:
  pocketcastsctl auth login
  pocketcastsctl auth import-browser --browser dia
  pocketcastsctl auth verify

  Everyday shortcuts:
  pocketcastsctl queue
  pocketcastsctl continue                (choose unfinished episodes)
  pocketcastsctl continue --local        (requires mpv)
  pocketcastsctl play 3                  (Web Player)
  pocketcastsctl pause                   (Web Player)
  pocketcastsctl web play                (resume Web Player)
  pocketcastsctl play --local "Design Engineering"
  pocketcastsctl pause --local
  pocketcastsctl resume                  (local)
  pocketcastsctl status --local
  pocketcastsctl stop                    (local)
  pocketcastsctl help alias

  Control playback:
  pocketcastsctl web status
  pocketcastsctl web status --details
  pocketcastsctl web toggle
  pocketcastsctl web next

  Browse Up Next, then choose a listed episode:
  pocketcastsctl queue api ls
  pocketcastsctl local play 1           (on this Mac)
  pocketcastsctl queue api play 1       (Web Player)

Command reference:
  pocketcastsctl --version
  pocketcastsctl version
  pocketcastsctl now [--watch] [--interactive] [--interval 5s] [--max-updates N] [--verify-auth] [--json|--plain]
  pocketcastsctl doctor [--json|--plain] [--quick|--full] [--fix [--apply]]
  pocketcastsctl doctor explain <code> [--json]
  pocketcastsctl setup [run|check|auth|verify] [--json|--plain] [--no-input]
  pocketcastsctl auth login [--email address] [--password-stdin] [--force] [--no-input] [--json|--plain]
  pocketcastsctl auth import-browser --browser <chrome|dia|safari> [--profile name] [--force] [--no-input] [--json|--plain]
  pocketcastsctl auth refresh [--json|--plain]
  pocketcastsctl auth status [--json|--plain]
  pocketcastsctl auth verify [--json|--plain]
  pocketcastsctl auth logout [--json|--plain]
  pocketcastsctl web login [--browser <name>] [--browser-app <app>] [--url url]
  pocketcastsctl web tabs [--browser <name>] [--browser-app <app>] [--json|--plain]
  pocketcastsctl web <play|pause|toggle|next|prev> [--browser <name>] [--browser-app <app>] [--url-contains needle]
  pocketcastsctl web status [--details] [--json|--plain] [--browser <name>] [--browser-app <app>] [--url-contains needle]
  pocketcastsctl alias <bash|zsh|fish>   (print optional pc shell function)
  pocketcastsctl queue [--limit N] [--search q] [--json|--plain|--raw]
  pocketcastsctl continue [--local] [--dry-run] [--browser <name>] [--browser-app <app>] [--url-contains needle] [--web-base url]
  pocketcastsctl play|pause|status [--local] [options]  (Web Player by default)
  pocketcastsctl next|prev|toggle         (Web Player)
  pocketcastsctl resume|stop              (local)
  pocketcastsctl queue ls [--json|--plain] [--search q] [--limit N] [--browser <name>] [--browser-app <app>] [--url-contains needle]
  pocketcastsctl queue api ls [--limit N] [--search q] [--json|--plain|--raw]
  pocketcastsctl queue api add (--uuid id --podcast id --title t --published rfc3339 --url audioUrl) | (--episode-json json) [--raw]
  pocketcastsctl queue api rm [--dry-run] [--force|--no-input] [--raw] <episode-uuid...>
  pocketcastsctl queue api play <index|uuid|title> [--search q] [--dry-run] [--browser <name>] [--browser-app <app>] [--url-contains needle] [--web-base url]
  pocketcastsctl queue api pick [--search q] [--limit N] [--recent] [--unplayed|--in-progress] [--no-play] [--browser <name>] [--browser-app <app>] [--url-contains needle] [--web-base url]
  pocketcastsctl queue api bump <index|uuid> [--dry-run] [--json|--raw]
  pocketcastsctl queue api move <index|uuid> <to-index> [--dry-run] [--json|--raw]
  pocketcastsctl queue api dedupe [--dry-run] [--json|--raw]
  pocketcastsctl local pick [--search q] [--limit N] [--recent] [--unplayed|--in-progress] [--from-start]
  pocketcastsctl local play [--from-start] [--dry-run] <index|uuid|title>
  pocketcastsctl local pause|resume|stop
  pocketcastsctl local status [--json] [--plain]
  pocketcastsctl har summarize [--host host] [--json] <file.har>   (use --host= to disable filtering)
  pocketcastsctl har graphql [--host host] [--json] <file.har>     (use --host= to disable filtering)
  pocketcastsctl har redact <in.har> <out.har>
  pocketcastsctl config init|path|show|set
  pocketcastsctl completion [zsh|bash|fish]
  pocketcastsctl help [command ...]

Deprecated shortcut:
  pocketcastsctl start (use pocketcastsctl setup)
`) + "\n")
}

func printSetupHelp() {
	fmt.Print(setupHelpText)
}

const setupHelpText = `Usage:
  pocketcastsctl setup [run|check|auth|verify] [--json|--plain] [--no-input]

Recommended first-run flow:
  1. pocketcastsctl setup          Sign in or import a session in a terminal.
  2. pocketcastsctl queue api ls   Choose a number from Up Next.
  3. If item 1 is listed, choose a player:
     pocketcastsctl local play 1       On this Mac
     pocketcastsctl queue api play 1   In a signed-in Web Player tab

  If Up Next is empty, add an episode in Pocket Casts and list it again.
  Importing a session leaves your Web Player browser setting unchanged.
  If setup can't find a valid browser session, enter y to switch to email.

Modes:
  run      Sign in and verify the API session (default). Web Player optional.
  check    Check the environment, including Web Player requirements.
  auth     Configure sign-in without the final verification step.
  verify   Check whether the API accepts the active session.

Automation:
  --json, --plain and --no-input disable prompts. Skipped sign-in exits 0.
  Check api_verified in run or verify reports, then check Up Next separately.
  For unattended sign-in, see pocketcastsctl help auth login.
`

func authLoginHelpText() string {
	return "Usage:\n  " + usageText["auth login"] + "\n" + `
In a terminal, run pocketcastsctl auth login for a hidden password prompt.
For unattended sign-in, pipe a password from a secret manager. For example,
with 1Password, replace the item reference and email address below:
  op read 'op://Private/Pocket Casts/password' |
    pocketcastsctl auth login --email person@example.com --password-stdin

Or import an existing signed-in browser session:
  pocketcastsctl auth import-browser --browser safari --no-input

Check the active session with pocketcastsctl auth verify --json.
`
}

func printNowHelp() {
	fmt.Print(strings.TrimSpace(`
Usage:
  pocketcastsctl now [--watch] [--interactive] [--interval 5s] [--max-updates N] [--verify-auth] [--json|--plain]

Examples:
  pocketcastsctl now
  pocketcastsctl now --watch
  pocketcastsctl now --watch --interval 3s
  pocketcastsctl now --watch --max-updates 10
  pocketcastsctl now --json

--max-updates limits snapshots in watch mode (0 = unlimited).
`) + "\n")
}

func printConfigHelp() {
	printUsageList("config init", "config path", "config show", "config set")
}

func printAuthHelp() {
	printUsageList("auth login", "auth import-browser", "auth refresh", "auth status", "auth verify", "auth logout")
}

func printWebHelp() {
	printUsageList("web login", "web tabs", "web play", "web pause", "web toggle", "web next", "web prev", "web status")
}

const queueReorderNotice = `
Queue reordering (preview only)
  bump      Move an episode to the front
  move      Move an episode to another position
  dedupe    Remove duplicate episodes

  Use --dry-run to preview changes. These commands never change Up Next.
`

func queueReorderHelp(topic string) func() {
	return func() {
		fs, _, _, _ := newQueueReorderFlags(topic)
		fs.SetOutput(os.Stdout)
		fs.Usage()
	}
}

func queueReorderHelpText(topic string) string {
	var description, example string
	switch topic {
	case "queue api bump":
		description = "Preview moving an episode to the front of Up Next."
		example = "bump 3"
	case "queue api move":
		description = "Preview moving an episode to another position in Up Next."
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

func printQueueHelp() {
	printUsageList("queue", "queue ls", "queue api ls", "queue api add", "queue api rm", "queue api play", "queue api pick", "queue api bump", "queue api move", "queue api dedupe")
	fmt.Print(queueReorderNotice)
}

func printQueueAPIHelp() {
	printUsageList("queue api ls", "queue api add", "queue api rm", "queue api play", "queue api pick", "queue api bump", "queue api move", "queue api dedupe")
	fmt.Print(queueReorderNotice)
}

func printLocalHelp() {
	printUsageList("local pick", "local play", "local pause", "local resume", "local stop", "local status")
}

func printHARHelp() {
	printUsageList("har summarize", "har graphql", "har redact")
}

func printCompletionHelp() {
	printUsage("completion")
	fmt.Print(`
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

func printDoctorHelp() {
	printUsageList("doctor", "doctor explain")
}
