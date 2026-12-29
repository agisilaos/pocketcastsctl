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
	"--metric": inspectionNotes(),
	"--area": {
		"episode":     "Locate repeated IDs and distinguish consecutive from separated copies.",
		"show":        "Find podcast runs, changes of show and missing podcast IDs.",
		"consistency": "Check metadata disagreements among copies and shared titles or links across IDs.",
		"title":       "Inspect title formatting without printing titles.",
		"publication": "Check date quality, UTC boundaries and ordering between neighbors.",
		"audio":       "Inspect address structure without fetching media or revealing link text.",
		"format":      "Estimate media formats from URL path suffixes without probing files.",
	},
	"--kind": {
		"all":          "See every occurrence, including retained rows with no changes.",
		"added":        "Inspect surplus copies as well as entirely new episodes.",
		"removed":      "Find occurrences missing from the current export.",
		"retained":     "Compare only entries that have a position on both sides.",
		"new-episode":  "See all occurrences of IDs absent from the baseline.",
		"lost-episode": "See all occurrences of IDs missing from the current export.",
		"extra-copy":   "Find additions beyond the first occurrence of an ID.",
		"lost-copy":    "Find removed copies beyond the first occurrence of an ID.",
		"earlier":      "Find retained entries closer to the front of the current list.",
		"later":        "Find retained entries pushed farther down the list.",
		"stationary":   "Check entries at the same position, including those with edited metadata.",
		"reordered":    "Ignore additions and removals when comparing ranks among retained occurrences.",
		"displaced":    "Find absolute position changes with no change in retained rank.",
		"changed":      "Include additions, removals, position shifts, rank shifts and metadata edits.",
		"unchanged":    "Find pairs with equal positions, retained ranks and metadata.",
		"metadata":     "Check paired entries for title, audio address, podcast or publication changes.",
		"title":        "Locate title edits without printing title text.",
		"audio-url":    "Check for changed audio addresses, including changes to signed query strings.",
		"show":         "Find corrected or missing podcast associations on paired entries.",
		"published":    "Find publication text changes, including equivalent dates formatted differently.",
		"audio-gained": "Find pairs where a previously blank audio address is now present.",
		"audio-lost":   "Find pairs where the current entry no longer has an audio address.",
		"date-fixed":   "Find pairs with a newly usable publication date.",
		"date-lost":    "Find pairs whose publication date became missing or invalid.",
	},
	"--sort-by": {
		"current":  "Walk the current export first, then removed occurrences in baseline order.",
		"baseline": "Walk the baseline first, then additions in current order.",
		"shift":    "Prioritize the largest absolute position shifts among retained occurrences.",
		"rank":     "Prioritize the largest absolute rank shifts after excluding unmatched entries.",
		"copies":   "Find the biggest changes in occurrence count per ID, including removals.",
	},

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
	"--period": {
		"month":   "Track monthly backlog changes while keeping January of different years separate.",
		"year":    "Find older release years that still account for much of the queue.",
		"quarter": "Compare three-month release windows when monthly counts are sparse.",
		"week":    "Review weekly batches using ISO week-years across New Year.",
		"day":     "Locate individual UTC release dates with unusually many entries.",
		"weekday": "Combine dates to compare Monday releases with other days of the week.",
		"hour":    "Find recurring UTC release hours across dates. Date-only entries have no hour.",
	},
	"--occurrence": {
		"unique":    "Exclude every copy of repeated IDs, even if a filter hides the other copies.",
		"duplicate": "Compare the original and later copies of repeated episodes together.",
		"first":     "Estimate the queue after keeping the earliest position of each ID, including singletons.",
		"repeat":    "Count extra copies with queue api ls --occurrence repeat --count before previewing deduplication.",
		"last":      "Inspect the final placement of each ID before deciding which copies to keep.",
	},
	"--publication": {
		"dated":   "Count entries with usable dates before grouping by publication period.",
		"missing": "Separate absent publication text from malformed dates when checking feed quality.",
		"invalid": "In queue api ls, pair with the published column to inspect dates the parser could not read.",
	},
	"--audio": {
		"present": "Estimate how many entries have audio links without testing playback.",
		"missing": "In queue api ls, locate gaps with the position column before trying to play a specific row.",
	},
	"--change": {
		"all":         "Include every indicator, even when both counts are zero.",
		"changed":     "Drop equal counts even when the matched totals differ.",
		"increased":   "Look for additional occurrences, including newly observed indicators.",
		"decreased":   "Find lower counts, including indicators that fell to zero.",
		"appeared":    "Isolate indicators absent from the baseline but present now.",
		"disappeared": "Find indicators seen only in the baseline. Check the current matched total first.",
		"unchanged":   "Pair with --order share to see where equal counts represent different proportions.",
	},
	"--order": {
		"magnitude": "Rank large count swings first in either direction.",
		"increase":  "Sort by signed count change from highest to lowest.",
		"decrease":  "Put the largest count drops first, followed by smaller drops and increases.",
		"share":     "Rank absolute percentage-point shifts across different sample sizes. Missing denominators leave catalog order.",
		"catalog":   "Align rows with the original har stats section order.",
	},
	"--section": {
		"url":      "Compare query text with HAR query lists to spot incomplete captures.",
		"method":   "Look for missing or noncanonical verbs before grouping requests by method.",
		"status":   "Check for partial responses, range errors and rate limiting in one pass.",
		"body":     "Distinguish a recorded postData object from one with usable request text.",
		"request":  "Inspect Range and conditional request header counts before diagnosing repeated downloads.",
		"response": "Compare range support headers with Content-Range counts after seeking.",
	},
	"--group": {
		"all":    "Establish a capture-wide baseline before splitting samples into smaller groups.",
		"host":   "Compare API and media servers. Hostnames appear in the report.",
		"method": "Compare reads with submissions across endpoints without printing paths.",
		"status": "Separate 206 partial transfers from 200 responses before comparing sizes.",
		"class":  "Pool individual status codes to compare success and error families.",
		"path":   "Narrow to a host first to avoid combining identical paths from different servers.",
	},
	"--window": {
		"1s":  "Locate bursts of requests in individual UTC seconds.",
		"5s":  "Compare short clusters of range requests during seeks.",
		"10s": "Separate successive playback attempts a few seconds apart.",
		"30s": "Compare half-minute intervals during startup and buffering.",
		"1m":  "Track minute-by-minute changes in request volume and latency.",
		"5m":  "Look for recurring retries across several minutes of playback.",
		"15m": "Compare quarter-hour samples across a long listening session.",
		"30m": "Review half-hour changes in media transfers.",
		"1h":  "Check hourly patterns without listing individual requests.",
		"6h":  "Split multi-day captures into four UTC periods per day.",
		"1d":  "Compare daily activity across UTC dates.",
	},
	"--rank": {
		"count":   "Start with groups that have the most usable samples, including zeros.",
		"missing": "Identify groups with the largest coverage gaps before trusting percentiles.",
		"zero":    "Find groups where recorded zeros may pull the median down.",
		"min":     "Find groups whose fastest or smallest sample is still expensive.",
		"mean":    "Spot groups where a few large samples may raise the average above the median.",
		"p50":     "Compare typical costs while limiting the influence of a single spike.",
		"p75":     "Compare the upper quartile when the median hides routine slowdowns.",
		"p90":     "Check the threshold for the slowest tenth of requests using a timing measure.",
		"p95":     "Check the upper five percent boundary. Use --min-count 20 to avoid tiny groups.",
		"p99":     "Use --min-count 100 to keep the nearest-rank percentile from always selecting the maximum in small groups.",
		"max":     "Surface a single worst recorded sample even when most requests were fast.",
	},
	"--measure": {
		"time":             "Start with recorded elapsed time to avoid adding overlapping phases.",
		"blocked":          "Check for connection slot delays before attributing slow requests to the server.",
		"dns":              "Look for slow name lookups and check missing sample counts.",
		"connect":          "Compare setup costs across hosts. Adding SSL again can double-count negotiation.",
		"ssl":              "Isolate TLS negotiation when connection setup looks slow.",
		"send":             "Compare upload duration with request_body sizes for large submissions.",
		"wait":             "Separate the delay before the response from time spent downloading it.",
		"receive":          "Compare download duration with response_body to investigate long transfers.",
		"request_headers":  "Check outbound header overhead on small requests without printing cookies.",
		"request_body":     "Compare submitted payload sizes independently of request headers.",
		"response_headers": "Check whether metadata dominates small or empty responses.",
		"response_body":    "Compare recorded transfer bodies before decoding, especially for partial responses.",
		"content":          "Compare reported content size against response_body when investigating compression.",
		"request":          "Estimate outbound bytes per entry when both header and body sizes are known.",
		"response":         "Compare total inbound message sizes including headers across status codes.",
		"bodies":           "Compare two-way payload volume while excluding header overhead.",
		"exchange":         "Estimate combined message sizes. Missing components can reduce the usable sample count.",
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
