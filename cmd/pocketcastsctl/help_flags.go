package main

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// The command synopsis determines where a flag is available. These notes
// describe its effect, including exceptions to the common meaning.
var flagNotes = map[string]string{
	"--since":  "Include episodes published on or after the given UTC date.",
	"--before": "Exclude episodes published on or after the given UTC date. Undated entries are omitted.",
	"--jsonl":  "Write one JSON object per row. Use --columns to select keys and omit --header.",
	"--header": "Start plain output with column names. Omit JSON, JSON Lines and count modes.",

	"--count":          "Print only the number of matches on this page, including zero.",
	"--offset":         "Skip N matches before applying the limit. Numbered rows retain original positions.",
	"--show-id":        "Match an exact podcast UUID, ignoring case. Read the podcast field from queue --json.",
	"--browser":        "Choose the browser for Web Player automation.",
	"--browser-app":    "Specify the macOS application name, quoting any spaces.",
	"--details":        "Include episode and position details in text output.",
	"--dry-run":        "Resolve the episode without starting playback.",
	"--email":          "Set the sign-in address without prompting for it.",
	"--episode-json":   "Pass one quoted episode object instead of a positional ID.",
	"--fix":            "Suggest repairs without applying them.",
	"--force":          "Skip account replacement confirmation. Unset POCKETCASTS_ACCESS_TOKEN first.",
	"--from-start":     "Play from the beginning even when a saved position exists.",
	"--in-progress":    "Show episodes with a saved position, excluding conflicting progress.",
	"--interactive":    "Prompt to run a suggested dashboard action.",
	"--interval":       "Set the delay between watch updates with a positive duration such as 5s.",
	"--json":           "Write structured JSON for scripts.",
	"--limit":          "Cap results after filtering. Zero removes the cap.",
	"--list":           "Browse diagnostic codes or filter by code, title and description.",
	"--local":          "Resume with mpv instead of the Web Player. Omit browser flags.",
	"--max-updates":    "Stop watch mode after N snapshots. Zero keeps watching.",
	"--no-input":       "Disable interactive prompts.",
	"--id-only":        "Print the chosen episode UUID without opening the Web Player.",
	"--password-stdin": "Read the password from standard input so it stays out of command arguments.",
	"--plain":          "Write line-oriented output for shell pipelines.",
	"--profile":        "Choose a Chrome or Dia profile directory. Omit for Safari.",
	"--quick":          "Skip API validation during Doctor checks.",
	"--recent":         "Sort newest first, keeping queue order for ties and undated episodes last.",
	"--saved":          "Read stored settings without defaults or environment overrides.",
	"--search":         "Filter episodes by a title substring.",
	"--top":            "Show the N podcasts with the most entries, breaking ties by first position.",
	"--unplayed":       "Show episodes without saved progress, excluding conflicting positions.",
	"--url-contains":   "Target a browser tab by a substring of its URL.",
	"--verify-auth":    "Check the active session against the API when loading the dashboard.",
	"--watch":          "Refresh the dashboard repeatedly until interrupted or the snapshot limit is reached.",
	"--web-base":       "Set the Web Player base URL used to build episode links.",
}

func flagNote(command, flag string) string {
	if flag == "--columns" {
		return "Choose columns for plain or JSON Lines output from " + strings.Join(plainTables[command].names(), ", ") + "."
	}
	switch command + " " + flag {
	case "pick --local":
		return "Play the selected episode on this Mac."
	case "pick --from-start":
		return "With --local, ignore any saved position."
	case "queue shows --min-count":
		return "Include podcasts with at least this many matching entries."
	case "auth import-browser --browser":
		return "Select Chrome, Dia or Safari as the API session source."
	case "queue rm --force":
		return "Remove without confirmation. Required for noninteractive removal."
	case "queue add --dry-run":
		return "Check Up Next without adding the episode."
	case "queue rm --dry-run":
		return "Check full episode UUIDs against Up Next without removing anything."
	case "continue --dry-run":
		return "List unfinished episodes and positions without choosing a target."
	case "web login --browser":
		return "Open the Web Player and save the selected browser preference."
	case "web login --browser-app":
		return "Open the named macOS application and save the app preference."
	case "web login --url":
		return "Open this page instead of the default Web Player sign-in page."
	case "play --search":
		return "Filter titles before resolving a selector. Use index:N for an original position."
	case "doctor explain --plain":
		return "Print codes only with --list or one tab-separated explanation."
	case "queue --plain":
		return "Print position, title, disambiguated ID and date as tab-separated fields."
	}
	return flagNotes[flag]
}

// These conditions depend on values, operands or output precedence and
// cannot be expressed as mutually exclusive pairs of switches.
var flagConditions = map[string]string{
	"auth import-browser --browser":  "Required. Select chrome, dia or safari.",
	"auth import-browser --profile":  "Safari rejects a nonblank profile.",
	"auth import-browser --no-input": "Select a profile with --profile if more than one signed-in profile matches.",
	"auth login --no-input":          "Supply both --email and --password-stdin when prompts are disabled.",
	"pick --from-start":              "Requires --local.",
	"queue rm --force":               "Pass full episode UUIDs. Forced removal cannot open the picker.",
	"queue add --episode-json":       "Omit the positional episode UUID when supplying an episode object.",
	"queue --offset":                 "Use a nonnegative number of matches to skip.",
	"queue shows --min-count":        "Use a nonnegative threshold. Filtering happens before --top.",
	"queue shows --top":              "Use a nonnegative count. Zero leaves the number of groups unlimited.",
	"now --interval":                 "Must be positive even outside watch mode. Only --watch uses the delay.",
	"now --max-updates":              "Must be nonnegative. Only --watch uses the cap.",
	"local status --plain":           "If --json is also set, JSON takes precedence.",
	"doctor explain --list":          "Following words filter the catalog instead of selecting a single diagnostic.",
	"queue --since":                  "If --before is set, the start date must be strictly earlier.",
}

func flagConflicts(command, flag string, options []string) []string {
	if command == "local status" {
		return nil
	}
	for _, rule := range completionExclusions() {
		if rule.option != flag {
			continue
		}
		var conflicts []string
		for _, other := range rule.hides {
			if slices.Contains(options, other) {
				conflicts = append(conflicts, other)
			}
		}
		slices.Sort(conflicts)
		return conflicts
	}
	return nil
}

type flagTopic struct{ flag, note string }

type flagDescription struct {
	Flag        string   `json:"flag"`
	Description string   `json:"description"`
	Commands    []string `json:"commands"`
	TakesValue  bool     `json:"takes_value"`
	ValueHint   string   `json:"value_hint,omitempty"`
	Conflicts   []string `json:"conflicts,omitempty"`
	Condition   string   `json:"condition,omitempty"`
}

func (cli commandHost) printFlagGuide(words []string, export bool) int {
	terms, scopes := splitHelpSelectors(words, "")
	var scopedOptions []string
	// Match before grouping so a command term narrows the displayed scope.
	topics := make(map[flagTopic][]string)
	for _, command := range slices.Sorted(maps.Keys(commandSummaries)) {
		if len(scopes) > 0 {
			selector := commandSelector(command)
			if slices.ContainsFunc(scopes, func(s string) bool { return s != selector }) {
				continue
			}
		}
		options := synopsisTokens(usageText[command])
		if len(scopes) > 0 {
			scopedOptions = options
		}
		for _, flag := range options {
			if !strings.HasPrefix(flag, "--") {
				continue
			}
			note := flagNote(command, flag)
			if len(terms) == 0 || matchesHelp(terms, command+" "+flag+" "+note, flag) {
				topic := flagTopic{flag, note}
				topics[topic] = append(topics[topic], command)
			}
		}
	}
	// Use the same option metadata as shell completion for argument requirements.
	// The wording or availability of a value hint is independent.
	valueOptions := map[string]bool{}
	if export && len(topics) > 0 {
		walkCompletion(canonicalCommands(nil, completionCommand{name: "help"}), "", func(node completionCommand, path string) {
			for _, option := range node.options {
				if option.takesValue {
					valueOptions[path+" --"+option.name] = true
				}
			}
		})
	}
	rows := make([]flagDescription, 0)
	out := cli.checkedStdout()
	if !export && len(topics) == 0 {
		fmt.Fprintln(out, "No flags matched. Try fewer words or run pocketcastsctl help --flags.")
	}
	for _, topic := range slices.SortedFunc(maps.Keys(topics), func(a, b flagTopic) int {
		return cmp.Or(cmp.Compare(a.flag, b.flag), cmp.Compare(a.note, b.note))
	}) {
		commands := topics[topic]
		var conflicts []string
		var condition string
		if len(scopes) > 0 {
			conflicts = flagConflicts(commands[0], topic.flag, scopedOptions)
			condition = flagConditions[commands[0]+" "+topic.flag]
		}
		if export {
			hint := flagValueHint(commands[0], strings.TrimPrefix(topic.flag, "--"))
			rows = append(rows, flagDescription{Flag: topic.flag, Description: topic.note, Commands: commands, TakesValue: valueOptions[commands[0]+" "+topic.flag], ValueHint: hint, Conflicts: conflicts, Condition: condition})
			continue
		}
		if _, err := fmt.Fprintf(out, "%s  %s\n  %s\n", topic.flag, topic.note, strings.Join(commands, ", ")); err != nil {
			break
		}
		if len(conflicts) > 0 {
			fmt.Fprintln(out, "  Conflicts with", strings.Join(conflicts, ", "))
		}
		if condition != "" {
			fmt.Fprintln(out, "  "+condition)
		}
	}
	if export {
		return cli.renderJSON("help", rows)
	}
	return cli.outputStatus("help", out.err)
}
