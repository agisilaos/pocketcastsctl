package main

import (
	"fmt"
	"slices"
	"strings"
)

const harReportUsage = " [--host host] [--method verb] [--status code|class|unknown] [--path-prefix /path] [--min-count N] [--top N] [--json|--plain|--jsonl] [--columns names] [--header] (<file.har>|--stdin)"

const queueFilterUsage = " [--limit N] [--offset N] [--search q] [--show-id uuid] [--unplayed|--in-progress] [--since date] [--before date] [--publication state] [--occurrence kind] [--audio state]"
const queueGroupUsage = " [--min-count N] [--top N] [--json|--plain|--jsonl] [--columns names] [--header]"
const queueListingUsage = queueFilterUsage + " [--json|--plain|--jsonl|--count|--raw] [--columns names] [--header]\n    --raw ignores --search and --limit. Omit other filters and use zero offset with --raw."

var usageText = map[string]string{
	"alias": "pocketcastsctl alias <bash|zsh|fish>",

	"config init":         "pocketcastsctl config init [--force]",
	"config path":         "pocketcastsctl config path",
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
	"web tabs":            "pocketcastsctl web tabs [--browser <name>] [--browser-app <app>] [--json|--plain]",
	"web play":            "pocketcastsctl web play [--browser <name>] [--browser-app <app>] [--url-contains needle]",
	"web pause":           "pocketcastsctl web pause [--browser <name>] [--browser-app <app>] [--url-contains needle]",
	"web toggle":          "pocketcastsctl web toggle [--browser <name>] [--browser-app <app>] [--url-contains needle]",
	"web next":            "pocketcastsctl web next [--browser <name>] [--browser-app <app>] [--url-contains needle]",
	"web prev":            "pocketcastsctl web prev [--browser <name>] [--browser-app <app>] [--url-contains needle]",
	"web status":          "pocketcastsctl web status [--details] [--json|--plain] [--browser <name>] [--browser-app <app>] [--url-contains needle]",
	"queue inspect":       "pocketcastsctl queue inspect [--area name] [--metric name] [--show-id uuid] [--samples N]" + queueGroupUsage + " (<export.json>|--stdin)",
	"queue compare":       "pocketcastsctl queue compare --baseline before.json [--kind name] [--sort-by name] [--min-shift N] [--show-id uuid] [--offset N] [--limit N] [--json|--plain|--jsonl] [--columns names] [--header] (<current.json>|--stdin)",
	"queue ls":            "pocketcastsctl queue ls [--json|--plain|--jsonl|--count] [--columns names] [--header] [--search q] [--offset N] [--limit N] [--browser <name>] [--browser-app <app>] [--url-contains needle]",
	"queue api periods":   "pocketcastsctl queue api periods [--period unit]" + queueFilterUsage + queueGroupUsage,
	"queue api repeats":   "pocketcastsctl queue api repeats" + queueFilterUsage + queueGroupUsage,
	"queue api shows":     "pocketcastsctl queue api shows" + queueFilterUsage + queueGroupUsage,
	"queue api stats":     "pocketcastsctl queue api stats" + queueFilterUsage + " [--json|--plain]",
	"queue api ls":        "pocketcastsctl queue api ls" + queueListingUsage,
	"queue api add":       "pocketcastsctl queue api add [--dry-run] (--uuid id [--podcast id] [--title t] [--published rfc3339] [--url audioUrl] | --episode-json json) [--raw]",
	"queue api rm":        "pocketcastsctl queue api rm [--dry-run] [--force] [--no-input] [--raw] <episode-uuid...>\n    Non-interactive removal requires --force. Use --dry-run to preview without confirmation.",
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
	"har timeline":        "pocketcastsctl har timeline [--window width] [--from timestamp] [--until timestamp] [--measure name] [--rank statistic]" + harReportUsage,
	"har measures":        "pocketcastsctl har measures [--measure name] [--group dimension] [--rank statistic]" + harReportUsage,
	"har compare":         "pocketcastsctl har compare --baseline before.har [--section name] [--change mode] [--order mode] [--min-delta N]" + harReportUsage,
	"har stats":           "pocketcastsctl har stats [--section name]" + harReportUsage,
	"har statuses":        "pocketcastsctl har statuses [--by-host] [--by-method]" + harReportUsage,
	"har hosts":           "pocketcastsctl har hosts" + harReportUsage,
	"har summarize":       "pocketcastsctl har summarize" + harReportUsage,
	"har graphql":         "pocketcastsctl har graphql" + harReportUsage,
	"har redact":          "pocketcastsctl har redact <in.har> <out.har>",
	"doctor explain":      "pocketcastsctl doctor explain (<code> | --list [terms ...]) [--json|--plain]",
	"setup":               setupUsage,
	"setup run":           "pocketcastsctl setup run [--json|--plain] [--no-input]",
	"setup check":         "pocketcastsctl setup check [--json|--plain] [--no-input]",
	"setup auth":          "pocketcastsctl setup auth [--json|--plain] [--no-input]",
	"setup verify":        "pocketcastsctl setup verify [--json|--plain] [--no-input]",
	"continue":            "pocketcastsctl continue [--dry-run] [--local | [--browser <name>] [--browser-app <app>] [--url-contains needle] [--web-base url]]",
	"now":                 "pocketcastsctl now [--watch [--interval duration] [--max-updates N] | --interactive | --json | --plain] [--verify-auth]",
	"completion":          "pocketcastsctl completion <bash|zsh|fish>",
	"doctor":              "pocketcastsctl doctor [--json|--plain] [--quick|--full] [--fix [--apply]]",
	"auth":                "pocketcastsctl auth <login|import-browser|refresh|status|verify|logout>",
	"config":              "pocketcastsctl config <init|path|show|sources|set>",
	"web":                 "pocketcastsctl web <login|tabs|play|pause|toggle|next|prev|status> [--browser <name>] [--browser-app <app>]",
	"queue":               "pocketcastsctl queue" + queueListingUsage,
	"queue api":           "pocketcastsctl queue api <ls|stats|shows|periods|repeats|add|rm|play|pick|bump|move|dedupe>",
	"local":               "pocketcastsctl local <pick|play|pause|resume|stop|status>",
	"har":                 "pocketcastsctl har <summarize|graphql|hosts|statuses|stats|compare|measures|timeline|redact>",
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
	"har":              commandHost.printHARHelp,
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
	"next":   "web next",
	"prev":   "web prev",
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

func (cli commandHost) printRootHelp() {
	fmt.Fprint(cli.stdout, strings.TrimSpace(`
pocketcastsctl controls Pocket Casts playback and queue workflows from macOS.

Start here:
  pocketcastsctl setup
  pocketcastsctl now
  pocketcastsctl doctor
  pocketcastsctl help setup

Common tasks:
  Check playback and Up Next:
  pocketcastsctl now
  pocketcastsctl now --watch --max-updates 3

  Diagnose setup:
  pocketcastsctl doctor --quick          (skip API validation)
  pocketcastsctl doctor --fix            (suggest repairs)
  pocketcastsctl doctor --fix --apply    (can create a missing config)

  Sign in to the API:
  pocketcastsctl auth login              (email and password)
  pocketcastsctl auth import-browser --browser dia   (alternative)
  pocketcastsctl auth verify             (check the active session)

  Everyday shortcuts:
  pocketcastsctl queue                   (Up Next from the API)
  pocketcastsctl queue ls                (visible Web Player links)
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
  pocketcastsctl play 1 --dry-run       (check the target before playback)
  pocketcastsctl local play 1           (on this Mac)
  pocketcastsctl queue api play 1       (Web Player)

Command reference:
  pocketcastsctl --version
  pocketcastsctl version
  `+usageText["now"]+`
  `+usageText["doctor"]+`
  `+usageText["doctor explain"]+`
  `+usageText["setup"]+`
  `+usageText["auth login"]+`
  `+usageText["auth import-browser"]+`
  `+usageText["auth refresh"]+`
  `+usageText["auth status"]+`
  `+usageText["auth verify"]+`
  `+usageText["auth logout"]+`
  `+usageText["web login"]+`
  `+usageText["web tabs"]+`
  pocketcastsctl web <play|pause|toggle|next|prev> [--browser <name>] [--browser-app <app>] [--url-contains needle]
  `+usageText["web status"]+`
  pocketcastsctl alias <bash|zsh|fish>   (print optional pc shell function)
  `+usageText["queue"]+`
  `+usageText["continue"]+`
  pocketcastsctl play|pause|status [--local] [options]  (Web Player by default)
  pocketcastsctl next|prev|toggle         (Web Player)
  pocketcastsctl resume|stop              (local)
  `+usageText["queue ls"]+`
  `+usageText["queue inspect"]+`   (offline indicators)
  `+usageText["queue compare"]+`   (offline exports)
  `+usageText["queue api ls"]+`
  `+usageText["queue api stats"]+`
  `+usageText["queue api shows"]+`
  `+usageText["queue api periods"]+`
  `+usageText["queue api repeats"]+`
  `+usageText["queue api add"]+`
  `+usageText["queue api rm"]+`
  `+usageText["queue api play"]+`
  `+usageText["queue api pick"]+`
  `+usageText["queue api bump"]+`
  `+usageText["queue api move"]+`
  `+usageText["queue api dedupe"]+`
  `+usageText["local pick"]+`
  `+usageText["local play"]+`
  pocketcastsctl local pause|resume|stop
  `+usageText["local status"]+`
  `+usageText["har summarize"]+`   (use --host= to include all hosts)
  `+usageText["har graphql"]+`     (use --host= to include all hosts)
  `+usageText["har hosts"]+`   (all hosts by default)
  `+usageText["har statuses"]+`   (all hosts by default)
  `+usageText["har stats"]+`   (all hosts, counts only)
  `+usageText["har compare"]+`   (current minus baseline)
  `+usageText["har measures"]+`   (all hosts, elapsed milliseconds by default)
  `+usageText["har timeline"]+`   (one-minute UTC windows by default)
  `+usageText["har redact"]+`
  `+usageText["config init"]+`
  `+usageText["config path"]+`
  `+usageText["config show"]+`
  `+usageText["config sources"]+`
  `+usageText["config set"]+`
  `+usageText["completion"]+`
  pocketcastsctl help [command ...]
  pocketcastsctl help --list|--plain|--json|--examples|--flags|--fields|--json-fields|--json-flags|--json-examples|--layout|--json-layout|--values|--json-values [terms ...]
  pocketcastsctl help --layout queue --columns   (find selectable columns)
  pocketcastsctl help --fields queue uuid   (find JSON paths)
  pocketcastsctl help --flags --force   (compare effects by command)
  pocketcastsctl help --examples queue --dry-run   (show preview commands)
  pocketcastsctl help --list queue --dry-run   (find queue commands with previews)

Deprecated shortcut:
  pocketcastsctl start (use pocketcastsctl setup)
`)+"\n")
}

func (cli commandHost) printSetupHelp() {
	fmt.Fprint(cli.stdout, setupHelpText)
}

const setupUsage = "pocketcastsctl setup [run|check|auth|verify] [--json|--plain] [--no-input]"

const setupHelpText = `Usage:
  ` + setupUsage + `

Recommended first-run flow:
  1. pocketcastsctl setup          Sign in or import a session in a terminal.
  2. pocketcastsctl queue api ls   Choose a number from Up Next.
  3. If item 1 is listed, choose a player:
     pocketcastsctl local play 1       On this Mac
     pocketcastsctl queue api play 1   In a signed-in Web Player tab

  Preview your selection with pocketcastsctl play 1 --dry-run.
  For Web Player controls, sign in separately in the browser and check
  pocketcastsctl web status. API verification alone cannot confirm playback.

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
	cli.printUsageList("web login", "web tabs", "web play", "web pause", "web toggle", "web next", "web prev", "web status")
}

const queueReorderNotice = `
Queue reordering (preview only)
  bump      Move an episode to the front
  move      Move an episode to another position
  dedupe    Remove duplicate episodes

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

var queueAPITopics = []string{"queue api ls", "queue api stats", "queue api shows", "queue api periods", "queue api repeats", "queue api add", "queue api rm", "queue api play", "queue api pick", "queue api bump", "queue api move", "queue api dedupe"}

func (cli commandHost) printQueueHelp() {
	cli.printUsageList(append([]string{"queue", "queue ls", "queue inspect", "queue compare"}, queueAPITopics...)...)
	fmt.Fprint(cli.stdout, queueReorderNotice)
}

func (cli commandHost) printQueueAPIHelp() {
	cli.printUsageList(queueAPITopics...)
	fmt.Fprint(cli.stdout, queueReorderNotice)
}

func (cli commandHost) printLocalHelp() {
	cli.printUsageList("local pick", "local play", "local pause", "local resume", "local stop", "local status")
}

func (cli commandHost) printHARHelp() {
	cli.printUsageList("har summarize", "har graphql", "har hosts", "har statuses", "har stats", "har compare", "har measures", "har timeline", "har redact")
}

func (cli commandHost) printCompletionHelp() {
	cli.printUsage("completion")
	fmt.Fprint(cli.stdout, `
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
