package main

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Only runnable topics appear here. Keep option spelling and operand syntax
// in usageText so the directory and individual help cannot drift apart.
var commandSummaries = map[string]string{
	"alias":               "Print a shell function for the pc shortcut without replacing an existing command.",
	"auth import-browser": "Import an API session from a signed-in browser profile into Keychain.",
	"auth login":          "Sign in with email and password and save the API session in Keychain.",
	"auth logout":         "Remove the saved API session while keeping the Web Player signed in.",
	"auth refresh":        "Renew API access using the saved refresh token.",
	"auth status":         "Inspect the credential source and token expiry without contacting the API.",
	"auth verify":         "Check whether the API accepts the active session.",
	"completion":          "Generate Tab completion for Bash, Zsh or Fish.",
	"config init":         "Create a configuration file or replace it with --force.",
	"config path":         "Print the location of the configuration file.",
	"config set":          "Save the preferred browser for Web Player commands.",
	"config sources":      "Trace settings to defaults, environment or saved configuration without printing values.",
	"config show":         "Inspect saved or effective settings with sensitive values hidden by default.",
	"continue":            "Resume an unfinished episode from saved progress in the Web Player or locally.",
	"doctor":              "Diagnose setup problems and preview available repairs with --fix.",
	"doctor explain":      "Look up a diagnostic code, suggested fix and follow-up check.",
	"har timeline":        "Locate traffic bursts, errors and latency changes in UTC windows of a HAR capture.",
	"har measures":        "Compare latency percentiles and transfer sizes from a HAR capture.",
	"har compare":         "Compare traffic counts and percentage points across two HAR captures offline.",
	"har stats":           "Count traffic indicators without listing URLs, header values or bodies.",
	"har statuses":        "Count exact HTTP statuses across a capture, optionally grouped by host and method.",
	"har hosts":           "Count requests and HTTP response classes by hostname across a capture.",
	"har graphql":         "List GraphQL operations and variable names from a network capture.",
	"har redact":          "Write a masked HAR copy for inspection before sharing.",
	"har summarize":       "Count requests by endpoint and inspect authentication hints in a HAR file.",
	"local pause":         "Pause local playback started by pocketcastsctl.",
	"local pick":          "Choose an episode from Up Next for local audio playback.",
	"local play":          "Start local playback by queue position, UUID or title.",
	"local resume":        "Continue paused local audio without selecting another episode.",
	"local status":        "Check the current local player and episode.",
	"local stop":          "End local playback and wait for the player to stop.",
	"now":                 "Monitor playback, session health and Up Next in one dashboard.",
	"queue api add":       "Add an episode to Up Next by UUID or episode JSON.",
	"queue api bump":      "Preview moving one episode to the front of Up Next. Writes are blocked.",
	"queue api dedupe":    "Preview removing duplicate occurrences while keeping the first. Writes are blocked.",
	"queue api periods":   "Group Up Next by UTC publication period without printing episode details.",
	"queue api repeats":   "Locate repeated episode IDs and compare their positions and metadata.",
	"queue api shows":     "Group Up Next by podcast ID and compare episode counts and progress.",
	"queue api stats":     "Count Up Next episodes, repeats, shows and progress without printing episode details.",
	"queue api ls":        "List account Up Next episodes with their original queue positions.",
	"queue api move":      "Preview moving an episode to another queue position. Writes are blocked.",
	"queue api pick":      "Choose from Up Next or print the selected UUID without playback.",
	"queue api play":      "Play an Up Next episode in the Web Player by position, UUID or title.",
	"queue api rm":        "Remove episodes from Up Next by UUID or preview removal against Up Next.",
	"queue inspect":       "Inspect a saved Up Next export for missing metadata, repeated entries and audio link patterns offline.",
	"queue compare":       "Compare two saved Up Next JSON exports offline without printing episode details.",
	"queue ls":            "List visible episode links in the Web Player tab.",
	"setup":               "Start first-run sign-in and verify API access.",
	"setup auth":          "Configure sign-in without the final setup verification step.",
	"setup check":         "Inspect the local environment and Web Player requirements.",
	"setup run":           "Run the default setup flow explicitly, including API verification.",
	"setup verify":        "Report API session verification in the setup report format.",
	"web login":           "Open the Web Player in a browser to sign in.",
	"web next":            "Activate the next control in the Web Player.",
	"web pause":           "Pause playback in the Web Player.",
	"web play":            "Start or resume playback in the current Web Player tab.",
	"web prev":            "Activate the previous control in the Web Player.",
	"web status":          "Read Web Player playback state and optional episode details.",
	"web tabs":            "List tab URLs across all sites in the selected browser.",
	"web toggle":          "Switch between play and pause in the Web Player.",
}

type helpEntry struct {
	Command string   `json:"command"`
	Summary string   `json:"summary"`
	Usage   string   `json:"usage"`
	Aliases []string `json:"aliases,omitempty"`
}

func helpAliases() map[string][]string {
	aliases := map[string][]string{"queue api ls": {"queue"}}
	for name, target := range playbackShortcuts {
		aliases[target] = append(aliases[target], name)
		if hasLocalVariant(name) {
			local := "local " + name
			aliases[local] = append(aliases[local], name+" --local")
		}
	}
	for _, alias := range compatibilityAliases {
		if !alias.deprecated {
			key := strings.Join(alias.target, " ")
			aliases[key] = append(aliases[key], strings.Join(alias.name, " "))
		}
	}
	return aliases
}

var helpListModes = []string{"--list", "--plain", "--json", "--examples", "--flags", "--fields", "--json-fields", "--json-flags", "--json-examples", "--layout", "--json-layout", "--values", "--json-values"}

func synopsisTokens(usage string) []string {
	synopsis, _, _ := strings.Cut(usage, "\n")
	return strings.FieldsFunc(synopsis, func(r rune) bool { return strings.ContainsRune(" []()|", r) })
}

func (entry helpEntry) matches(words []string) bool {
	if len(words) == 0 {
		return true
	}
	aliases := strings.Join(entry.Aliases, " ")
	synopsis, _, _ := strings.Cut(entry.Usage, "\n")
	return matchesHelp(words, entry.Command+" "+entry.Summary+" "+aliases, synopsis+" "+aliases)
}

// Match prose and command text by substring, but flags only as whole
// tokens in the supplied syntax. The empty --host= value is intentional.
func matchesHelp(words []string, summary, syntax string) bool {
	var text string
	var options []string
	for _, word := range words {
		if strings.HasPrefix(word, "--") {
			if options == nil {
				options = synopsisTokens(syntax)
			}
			if !slices.Contains(options, word) && !slices.Contains(options, word+"=") {
				return false
			}
			continue
		}
		if text == "" {
			text = strings.ToLower(summary)
		}
		if !strings.Contains(text, word) {
			return false
		}
	}
	return true
}

func searchWords(args []string) ([]string, bool) {
	words := strings.Fields(strings.ToLower(strings.Join(args, " ")))
	return words, len(args) == 0 || len(words) > 0
}

func (cli commandHost) listHelp(mode string, args []string) int {
	words, valid := searchWords(args)
	if !valid {
		cli.errln("help: enter a search term or omit it to list all commands")
		return 2
	}
	if mode == "--values" || mode == "--json-values" {
		return cli.printValues(words, mode == "--json-values")
	}
	if mode == "--layout" || mode == "--json-layout" {
		return cli.printLayouts(words, mode == "--json-layout")
	}
	if mode == "--json-fields" {
		return cli.exportFieldGuide(words)
	}
	if mode == "--fields" {
		return cli.printFieldGuide(words)
	}
	if mode == "--flags" || mode == "--json-flags" {
		return cli.printFlagGuide(words, mode == "--json-flags")
	}
	if mode == "--examples" || mode == "--json-examples" {
		return cli.printExamples(words, mode == "--json-examples")
	}
	aliases := helpAliases()
	entries := make([]helpEntry, 0, len(commandSummaries))
	for _, name := range slices.Sorted(maps.Keys(commandSummaries)) {
		entry := helpEntry{Command: name, Summary: commandSummaries[name], Usage: usageText[name], Aliases: aliases[name]}
		if entry.matches(words) {
			entries = append(entries, entry)
		}
	}
	if mode == "--json" {
		return cli.renderJSON("help", entries)
	}
	out := cli.checkedStdout()
	if mode == "--list" && len(entries) == 0 {
		fmt.Fprintln(out, "No commands matched. Try fewer words or run pocketcastsctl help --list.")
	}
	for _, entry := range entries {
		if mode == "--plain" {
			fmt.Fprintln(out, entry.Command)
		} else {
			fmt.Fprintf(out, "%-20s  %s\n", entry.Command, entry.Summary)
		}
		if out.err != nil {
			break
		}
	}
	return cli.outputStatus("help", out.err)
}
