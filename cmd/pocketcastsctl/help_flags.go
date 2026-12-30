package main

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	"pocketcastsctl/internal/har"
)

var statsSectionNames = strings.Join(har.StatsSections(), ", ")

// The command synopsis determines where a flag is available. These notes
// describe its effect, including exceptions to the common meaning.
var flagNotes = map[string]string{
	"--setting":     "Limit the source report to one setting. Run config sources to list names.",
	"--overrides":   "Show only settings selected by the environment, even without saved values.",
	"--period":      "Group publication times in UTC by year, quarter, month (default), week, day, weekday or hour.",
	"--since":       "Include episodes published on or after the given UTC date.",
	"--before":      "Exclude episodes published on or after the given UTC date. Undated entries are omitted.",
	"--audio":       "Match a present or missing audio URL without checking reachability.",
	"--publication": "Select dated, missing or invalid publication values.",
	"--occurrence":  "Match episode IDs across the full queue before filtering or paging.",
	"--measure":     "Choose elapsed time (default), a timing phase or a byte measurement.",
	"--group":       "Split measurements by host, method, status, class or path. The default all hides captured labels.",
	"--rank":        "Rank groups descending by a statistic. Defaults to usable sample count.",
	"--baseline":    "Read the earlier HAR from this required file. The current capture can use --stdin.",
	"--change":      "Filter by count change, independently of percentages. The default is all.",
	"--order":       "Rank by absolute count change by default. Ties keep catalog order.",
	"--min-delta":   "Keep absolute count differences at or above this nonnegative threshold.",
	"--section":     "Limit traffic metrics to one section: " + statsSectionNames + ".",
	"--by-host":     "Split status groups by hostname. This includes hostnames in the output.",
	"--by-method":   "Split status groups by normalized HTTP method.",
	"--jsonl":       "Write one JSON object per row. Use --columns to select keys and omit --header.",
	"--header":      "Start plain output with column names. Omit JSON, JSON Lines, raw and count modes.",

	"--count":          "Print only the number of matches on this page, including zero.",
	"--offset":         "Skip N matches before applying the limit. Numbered rows retain original positions.",
	"--show-id":        "Match an exact podcast UUID, ignoring case. Read the podcast field from queue --json.",
	"--apply":          "Make supported Doctor repairs. Requires --fix.",
	"--browser":        "Choose the browser for Web Player automation.",
	"--browser-app":    "Specify the macOS application name, quoting any spaces.",
	"--details":        "Include episode and position details in text output.",
	"--dry-run":        "Resolve the episode without starting playback.",
	"--email":          "Set the sign-in address without prompting for it.",
	"--episode-json":   "Pass one quoted episode object instead of individual fields.",
	"--fix":            "Preview suggested repairs. Add --apply to make supported changes.",
	"--force":          "Skip account replacement confirmation. Unset POCKETCASTS_ACCESS_TOKEN first.",
	"--from-start":     "Play from the beginning even when a saved position exists.",
	"--full":           "Run default checks including API validation, which can refresh credentials.",
	"--host":           "Include a hostname and its subdomains. Use --host= for all hosts.",
	"--in-progress":    "Show episodes with a saved position, excluding conflicting progress.",
	"--interactive":    "Prompt to run a suggested dashboard action.",
	"--interval":       "Set the delay between watch updates with a positive duration such as 5s.",
	"--json":           "Write structured JSON for scripts.",
	"--limit":          "Cap results after filtering. Zero removes the cap.",
	"--list":           "Browse diagnostic codes or filter by code, title and description.",
	"--local":          "Resume with mpv instead of the Web Player. Omit browser flags.",
	"--max-updates":    "Stop watch mode after N snapshots. Zero keeps watching.",
	"--status":         "Match an HTTP code (404), class (4xx) or unknown for missing or out-of-range responses.",
	"--method":         "Match an HTTP method such as POST without regard to case.",
	"--min-count":      "Hide groups below a request count.",
	"--no-input":       "Disable interactive prompts.",
	"--no-play":        "Print the chosen episode UUID without opening the Web Player.",
	"--password-stdin": "Read the password from standard input so it stays out of command arguments.",
	"--path-prefix":    "Match the start of the escaped URL path, including the leading slash.",
	"--plain":          "Write line-oriented output for shell pipelines.",
	"--podcast":        "Supply the parent podcast UUID alongside the episode UUID.",
	"--profile":        "Choose a Chrome or Dia profile directory. Omit for Safari.",
	"--published":      "Set the publication time as an RFC3339 timestamp with a time zone.",
	"--quick":          "Skip API validation during Doctor checks.",
	"--raw":            "Print the original API response for the queue change.",
	"--recent":         "Sort newest first, keeping queue order for ties and undated episodes last.",
	"--reveal-secrets": "Expose the API base URL and header values. Keep this output private.",
	"--saved":          "Read stored settings without defaults or environment overrides.",
	"--search":         "Filter episodes by a title substring.",
	"--stdin":          "Read one complete HAR capture from standard input instead of a file.",
	"--title":          "Set the episode title. Quote titles containing spaces.",
	"--top":            "Rank counted groups by frequency and keep the first N. Zero restores default order.",
	"--unplayed":       "Show episodes without saved progress, excluding conflicting positions.",
	"--url":            "Provide the direct episode audio URL.",
	"--url-contains":   "Target a browser tab by a substring of its URL.",
	"--uuid":           "Supply an episode UUID. The CLI does not resolve queue positions.",
	"--verify-auth":    "Check the active session against the API when loading the dashboard.",
	"--watch":          "Refresh the dashboard repeatedly until interrupted or the snapshot limit is reached.",
	"--web-base":       "Set the Web Player base URL used to build episode links.",
}

func flagNote(command, flag string) string {
	if flag == "--columns" {
		return "Choose columns for plain or JSON Lines output from " + strings.Join(plainTables[command].names(), ", ") + "."
	}
	switch command + " " + flag {
	case "queue inspect --stdin":
		return "Read a saved queue --json array from standard input."
	case "queue inspect --area":
		return "Limit inspection to one indicator family."
	case "queue inspect --metric":
		return "Show a single indicator. Search help --values --metric for names."
	case "queue inspect --samples":
		return "Include the first N matching export positions per indicator. Zero omits samples."
	case "queue inspect --min-count":
		return "Keep indicators matching at least this many occurrences."
	case "queue inspect --top":
		return "Rank by count, keeping the first N indicators. Zero preserves catalog order."
	case "queue inspect --show-id":
		return "Count one podcast ID, retaining full-export context for neighboring entries and copies."
	case "queue compare --baseline":
		return "Use an earlier queue --json file as the comparison baseline."
	case "queue compare --stdin":
		return "Read the current queue --json array from standard input."
	case "queue compare --show-id":
		return "Match a podcast ID on either side, ignoring case."
	case "queue compare --kind":
		return "Select changes by occurrence, relative order or metadata. Defaults to all."
	case "queue compare --sort-by":
		return "Order comparison rows before paging. Defaults to current order with removals last."
	case "queue compare --min-shift":
		return "Keep retained entries with at least this absolute position change. Zero disables."
	case "har graphql --min-count":
		return flagNotes[flag] + " Positive thresholds exclude unnamed paths."
	case "har timeline --window":
		return "Group request starts in fixed UTC windows. Default 1m. Empty windows are omitted."
	case "har timeline --from":
		return "Include starts at or after this RFC3339 instant with a time zone."
	case "har timeline --until":
		return "Exclude starts at or after this RFC3339 instant with a time zone."
	case "har timeline --rank":
		return "Sort windows descending by statistic with earlier windows first on ties. Omit for chronological order."
	case "har timeline --min-count":
		return "Require this many usable measurement samples per window."
	case "har timeline --top":
		return "Keep the first N qualifying windows in chronological or ranked order. Zero keeps all."
	case "har measures --min-count":
		return "Require this many usable samples per group, ignoring missing measurements."
	case "har measures --top":
		return "Keep the first N groups after ranking. Zero includes all qualifying groups."
	case "har compare --min-count":
		return "Require this many occurrences in at least one capture."
	case "har compare --top":
		return "Limit compared metrics after filtering and ordering. Zero keeps all."
	case "har stats --min-count":
		return "Hide indicators below this count. Use 1 to omit zeros."
	case "har stats --top":
		return "Keep the N most frequent indicators. Ties follow catalog order."
	case "queue api periods --min-count":
		return "Hide periods below this entry count after paging."
	case "queue api repeats --min-count":
		return "Require at least this many matching copies. The minimum is always two."
	case "queue api shows --min-count":
		return "Hide podcast groups below this entry count after filtering and paging."
	case "auth import-browser --browser":
		return "Select Chrome, Dia or Safari as the API session source."
	case "config init --force":
		return "Replace an existing configuration file."
	case "queue api rm --force":
		return "Remove without confirmation. Required for noninteractive removal."
	case "queue api add --dry-run":
		return "Check Up Next without adding the episode."
	case "queue api rm --dry-run":
		return "Check full episode UUIDs against Up Next without removing anything."
	case "continue --dry-run":
		return "List unfinished episodes and positions without choosing a target."
	case "queue api bump --dry-run", "queue api move --dry-run", "queue api dedupe --dry-run":
		return "Preview the proposed changes. Reorder writes are blocked."
	case "queue api ls --raw":
		return "Fetch the full live response, ignoring search and limit."
	case "queue api bump --raw", "queue api move --raw", "queue api dedupe --raw":
		return "Accepted for compatibility only. Preview output stays unchanged."
	case "web login --browser":
		return "Open the Web Player and save the selected browser preference."
	case "web login --browser-app":
		return "Open the named macOS application and save the app preference."
	case "web login --url":
		return "Open this page instead of the default Web Player sign-in page."
	case "queue api play --search":
		return "Filter titles before resolving a selector. Use index:N for an original position."
	case "doctor explain --plain":
		return "Print codes only with --list or one tab-separated explanation."
	case "queue api ls --plain":
		return "Print position, title, disambiguated ID and date as tab-separated fields."
	}
	return flagNotes[flag]
}

type flagTopic struct{ flag, note string }

type flagDescription struct {
	Flag        string   `json:"flag"`
	Description string   `json:"description"`
	Commands    []string `json:"commands"`
	TakesValue  bool     `json:"takes_value"`
	ValueHint   string   `json:"value_hint,omitempty"`
}

func (cli commandHost) printFlagGuide(words []string, export bool) int {
	// Match before grouping so a command term narrows the displayed scope.
	topics := make(map[flagTopic][]string)
	for _, command := range slices.Sorted(maps.Keys(commandSummaries)) {
		for _, flag := range synopsisTokens(usageText[command]) {
			if !strings.HasPrefix(flag, "--") {
				continue
			}
			note := flagNote(command, flag)
			if matchesHelp(words, command+" "+flag+" "+note, flag) {
				topic := flagTopic{flag, note}
				topics[topic] = append(topics[topic], command)
			}
		}
	}
	// Use the same option metadata as shell completion for argument requirements.
	// The wording or availability of a value hint is independent.
	valueOptions := map[string]bool{}
	if export {
		walkCompletion(completionTreeFor(nil), "", func(node completionCommand, path string) {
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
		if export {
			commands := topics[topic]
			hint := flagValueHint(commands[0], strings.TrimPrefix(topic.flag, "--"))
			rows = append(rows, flagDescription{Flag: topic.flag, Description: topic.note, Commands: commands, TakesValue: valueOptions[commands[0]+" "+topic.flag], ValueHint: hint})
			continue
		}
		if _, err := fmt.Fprintf(out, "%s  %s\n  %s\n", topic.flag, topic.note, strings.Join(topics[topic], ", ")); err != nil {
			break
		}
	}
	if export {
		return cli.renderJSON("help", rows)
	}
	return cli.outputStatus("help", out.err)
}
