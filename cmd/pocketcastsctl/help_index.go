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
	"config path":         "Print the location of the configuration file.",
	"config set":          "Save the preferred browser for Web Player commands.",
	"config sources":      "Trace settings to defaults, environment or saved configuration without printing values.",
	"config show":         "Inspect saved or effective settings with sensitive values hidden.",
	"continue":            "Resume an unfinished episode from saved progress in the Web Player or locally.",
	"doctor":              "Diagnose setup problems and preview available repairs with --fix.",
	"doctor explain":      "Look up a diagnostic code, suggested fix and follow-up check.",
	"local pause":         "Pause local playback started by pocketcastsctl.",
	"local play":          "Start local playback by queue position, UUID or title.",
	"local resume":        "Continue paused local audio without selecting another episode.",
	"local status":        "Check the current local player and episode.",
	"local stop":          "End local playback and wait for the player to stop.",
	"now":                 "Monitor playback, session health and Up Next in one dashboard.",
	"queue add":           "Add an episode to Up Next by UUID or episode JSON.",
	"queue shows":         "Group Up Next by podcast ID and compare episode counts and progress.",
	"queue stats":         "Count Up Next episodes, shows and progress without printing episode details.",
	"queue":               "List account Up Next episodes with their original queue positions.",
	"pick":                "Choose an episode for web or local playback, or print its UUID.",
	"play":                "Play an Up Next episode in the Web Player by position, UUID or title.",
	"queue rm":            "Choose an episode to remove or supply full episode UUIDs.",
	"setup":               "Start first-run sign-in and verify API access.",
	"web login":           "Open the Web Player in a browser to sign in.",
	"web pause":           "Pause playback in the Web Player.",
	"web play":            "Start or resume playback in the current Web Player tab.",
	"web status":          "Read Web Player playback state and optional episode details.",
	"web toggle":          "Switch between play and pause in the Web Player.",
}

type helpEntry struct {
	Command string       `json:"command"`
	Summary string       `json:"summary"`
	Usage   string       `json:"usage"`
	Aliases []string     `json:"aliases,omitempty"`
	Plan    *commandPlan `json:"plan,omitempty"`
}

func helpAliases() map[string][]string {
	aliases := map[string][]string{"local play": {"play --local"}}
	for name, target := range playbackShortcuts {
		aliases[target] = append(aliases[target], name)
		if hasLocalVariant(name) {
			local := "local " + name
			aliases[local] = append(aliases[local], name+" --local")
		}
	}
	return aliases
}

var contractModes = slices.Concat([]string{"--schema", "--jq-errors"}, slices.Sorted(maps.Keys(reportLanguages)))

var helpListModes = slices.Concat([]string{"--list", "--plain", "--json", "--examples", "--flags", "--fields", "--json-fields", "--json-flags", "--json-examples", "--layout", "--json-layout"}, contractModes)

func synopsisTokens(usage string) []string {
	synopsis, _, _ := strings.Cut(usage, "\n")
	return strings.FieldsFunc(synopsis, func(r rune) bool { return strings.ContainsRune(" []()|", r) })
}

// Match prose and command text by substring, but flags only as whole
// tokens in the supplied syntax.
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

func commandSelector(command string) string {
	return "cmd." + strings.ReplaceAll(command, " ", ".")
}

func splitHelpSelectors(words []string, fieldPrefix string) (terms, selectors []string) {
	for _, word := range words {
		if strings.HasPrefix(word, "cmd.") || (fieldPrefix != "" && strings.HasPrefix(word, fieldPrefix)) {
			selectors = append(selectors, word)
		} else {
			terms = append(terms, word)
		}
	}
	return terms, selectors
}

func searchWords(args []string) ([]string, bool) {
	words := strings.Fields(strings.ToLower(strings.Join(args, " ")))
	return words, len(args) == 0 || len(words) > 0
}

func (cli commandHost) listHelp(mode string, args []string) int {
	words, valid := searchWords(args)
	if slices.Contains(contractModes, mode) {
		return cli.printContract(words, mode)
	}
	if !valid {
		cli.errln("help: enter a search term or omit it to list all commands")
		return 2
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
	return cli.printDirectory(mode, parseDirectoryQuery(words))
}

func (cli commandHost) printDirectory(mode string, q directoryQuery) int {
	aliases := helpAliases()
	entries := make([]helpEntry, 0)
	if mode == "--json" && q.command == "" {
		entries = make([]helpEntry, 0, len(commandSummaries))
	}
	out := cli.checkedStdout()
	found := false
	for _, name := range slices.Sorted(maps.Keys(commandSummaries)) {
		if q.invalid || q.command != "" && commandSelector(name) != q.command {
			continue
		}
		entry := helpEntry{Command: name, Summary: commandSummaries[name], Usage: usageText[name], Aliases: aliases[name]}
		if q.topic != "" {
			entry.Plan = commandPlans[name]
			if entry.Plan == nil || q.topic != "all" && entry.Plan.Topic != q.topic {
				continue
			}
		}
		if !entry.matches(q) {
			continue
		}
		found = true
		switch mode {
		case "--json":
			entries = append(entries, entry)
		case "--plain":
			fmt.Fprintln(out, entry.Command)
		default:
			fmt.Fprintf(out, "%-20s  %s\n", entry.Command, entry.Summary)
			if p := entry.Plan; p != nil {
				fmt.Fprintf(out, "  Before  %s\n  Effect  %s\n", p.Before, p.Effect)
				if p.Check != "" {
					fmt.Fprintf(out, "  Check   %s\n", p.Check)
				}
			}
		}
		if out.err != nil {
			break
		}
	}
	if mode == "--json" {
		return cli.renderJSON("help", entries)
	}
	if mode == "--list" && !found {
		fmt.Fprintln(out, "No commands matched. Try fewer words or run pocketcastsctl help --list.")
	}
	return cli.outputStatus("help", out.err)
}
