package main

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

type valueDescription struct {
	Flag     string   `json:"flag"`
	Value    string   `json:"value"`
	Guidance string   `json:"guidance"`
	Commands []string `json:"commands"`
}

// Only closed sets with a specific use case per choice belong here.
var valueNotes = map[string]map[string]string{
	"--setting": {
		"profile":      "Check this first when two terminals appear to use different configuration files.",
		"browser":      "Check for an environment override if config set browser seems to have no effect.",
		"browser_app":  "Inspect the app override if the right browser family opens the wrong edition.",
		"url_contains": "Check the tab selector when automation misses an already open player.",
		"api_base_url": "Check for a custom API destination before diagnosing a connection failure.",
		"api_headers":  "Check whether a profile supplies extra headers without printing header names.",
		"auth":         "Look for leftover session metadata even when an environment token wins.",
		"credential":   "Check the selected credential source before checking local availability with auth status.",
		"queue_cache":  "Check whether this shell requested display reuse before investigating stale listings.",
	},
	"--occurrence": {
		"unique":    "Exclude every copy of repeated IDs, even if a filter hides the other copies.",
		"duplicate": "Compare the original and later copies of repeated episodes together.",
		"first":     "Estimate the queue after keeping the earliest position of each ID, including singletons.",
		"repeat":    "Count extra copies with queue api ls --occurrence repeat --count before previewing deduplication.",
		"last":      "Inspect the final placement of each ID before deciding which copies to keep.",
	},
	"--publication": {
		"dated":   "Count entries with usable dates.",
		"missing": "Separate absent publication text from malformed dates when checking feed quality.",
		"invalid": "In queue api ls, pair with the published column to inspect dates the parser could not read.",
	},
	"--audio": {
		"present": "Estimate how many entries have audio links without testing playback.",
		"missing": "In queue api ls, locate gaps with the position column before trying to play a specific row.",
	},
}

func valueTerms() []string {
	var terms []string
	for flag, notes := range valueNotes {
		terms = append(terms, flag)
		terms = slices.AppendSeq(terms, maps.Keys(notes))
	}
	slices.Sort(terms)
	return slices.Compact(terms)
}

func valueMatches(words []string) []valueDescription {
	commands := map[string][]string{}
	walkCompletion(completionTreeFor(nil), "", func(node completionCommand, path string) {
		if commandSummaries[path] == "" {
			return
		}
		for _, opt := range node.options {
			flag := "--" + opt.name
			if valueNotes[flag] != nil {
				commands[flag] = append(commands[flag], path)
			}
		}
	})
	rows := []valueDescription{}
	for _, flag := range slices.Sorted(maps.Keys(commands)) {
		paths := commands[flag]
		slices.Sort(paths)
		for _, value := range slices.Sorted(maps.Keys(valueNotes[flag])) {
			note := valueNotes[flag][value]
			text := strings.Join(paths, " ") + " " + flag + " " + value + " " + note
			if matchesHelp(words, text, flag) {
				rows = append(rows, valueDescription{flag, value, note, paths})
			}
		}
	}
	return rows
}

func (cli commandHost) printValues(words []string, export bool) int {
	rows := valueMatches(words)
	if export {
		return cli.renderJSON("help", rows)
	}
	out := cli.checkedStdout()
	if len(rows) == 0 {
		fmt.Fprintln(out, "No choices matched. Try pocketcastsctl help --values or help --flags.")
	}
	last := ""
	for _, row := range rows {
		if last != row.Flag {
			fmt.Fprintf(out, "%s (%s)\n", row.Flag, strings.Join(row.Commands, ", "))
			last = row.Flag
		}
		if _, err := fmt.Fprintf(out, "  %-18s %s\n", row.Value, row.Guidance); err != nil {
			break
		}
	}
	return cli.outputStatus("help", out.err)
}
