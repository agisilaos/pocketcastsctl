package main

import (
	"flag"
	"fmt"
	"iter"
	"pocketcastsctl/internal/har"
	"slices"
	"strings"
)

// Only compare short ASCII command words. Never correct or replay input.
func spellingHint(word string, candidates iter.Seq[string]) string {
	if len(word) < 3 || len(word) > 64 || strings.ContainsAny(word, " \t\r\n") || !printableASCII(word) {
		return ""
	}
	word = strings.ToLower(word)
	match := ""
	ambiguous := false
	for candidate := range candidates {
		if word == candidate {
			return candidate
		}
		if oneEdit(word, candidate) {
			if match != "" && match != candidate {
				ambiguous = true
			}
			match = candidate
		}
	}
	if ambiguous {
		return ""
	}
	return match
}

// One insertion, deletion, substitution or adjacent transposition.
func oneEdit(a, b string) bool {
	if len(a) > len(b) {
		a, b = b, a
	}
	if len(b)-len(a) > 1 {
		return false
	}
	for len(a) > 0 && a[0] == b[0] {
		a, b = a[1:], b[1:]
	}
	if len(a) != len(b) {
		return a == b[1:]
	}
	if len(a) == 0 {
		return false
	}
	return a[1:] == b[1:] || (len(a) > 1 && a[0] == b[1] && a[1] == b[0] && a[2:] == b[2:])
}

func (cli commandHost) suggestTopic(parent, word string) {
	prefix := ""
	if parent != "" {
		prefix = parent + " "
	}
	if suggestion := spellingHint(word, slices.Values(helpChildren()[parent])); suggestion != "" && suggestion != word {
		cli.errf("hint: See pocketcastsctl help %s%s\n", prefix, suggestion)
	}
}

func (cli commandHost) unknownSubcommand(parent, word string) int {
	cli.errf("unknown %s subcommand: %s\n", parent, word)
	cli.suggestTopic(parent, word)
	return 2
}

func suggestFlag(fs *flag.FlagSet, err error) {
	// Parse has already separated the option from any assigned value.
	word, ok := strings.CutPrefix(err.Error(), "flag provided but not defined: -")
	if !ok {
		suggestFlagValue(fs, err.Error())
		return
	}
	var names []string
	fs.VisitAll(func(f *flag.Flag) { names = append(names, f.Name) })
	if match := spellingHint(word, slices.Values(names)); match != "" {
		fmt.Fprintf(fs.Output(), "hint: Did you mean --%s?\n", match)
	}
}

func helpChildren() map[string][]string {
	children := make(map[string][]string)
	add := func(topic string) {
		parent, word := "", topic
		if split := strings.LastIndexByte(topic, ' '); split >= 0 {
			parent, word = topic[:split], topic[split+1:]
		}
		children[parent] = append(children[parent], word)
	}
	for topic := range usageText {
		add(topic)
	}
	for shortcut := range playbackShortcuts {
		add(shortcut)
	}
	for _, alias := range compatibilityAliases {
		if !alias.deprecated {
			add(strings.Join(alias.name, " "))
		}
	}
	return children
}

// flag exposes parse errors as text. Only use the final, registered flag
// name to choose a hint. Never interpolate a supplied value in a suggestion.
func suggestFlagValue(fs *flag.FlagSet, message string) {
	name, missing := strings.CutPrefix(message, "flag needs an argument: -")
	boolean := strings.HasPrefix(message, "invalid boolean value ")
	if !missing {
		marker := " for flag -"
		if boolean {
			marker = " for -"
		} else if !strings.HasPrefix(message, "invalid value ") {
			return
		}
		pos := strings.LastIndex(message, marker)
		if pos < 0 {
			return
		}
		name, _, _ = strings.Cut(message[pos+len(marker):], ":")
	}
	if fs.Lookup(name) == nil {
		return
	}
	if boolean {
		fmt.Fprintf(fs.Output(), "hint: Use --%s to enable the switch or --%s=false to disable it.\n", name, name)
		return
	}
	if hint := flagValueHint(fs.Name(), name); hint != "" {
		fmt.Fprintln(fs.Output(), "hint:", hint)
	}
}

func flagValueHint(command, name string) string {
	if name == "setting" {
		return "Choose one setting from " + strings.Join(sourceSettings, ", ") + "."
	}
	if command == "queue api repeats" && name == "min-count" {
		return "Use --min-count 3 to require at least three matching copies."
	}
	if (command == "har timeline" || command == "queue inspect" || command == "har compare" || command == "har measures") && (name == "min-count" || name == "top") {
		return flagNote(command, "--"+name)
	}
	if command == "auth import-browser" && name == "browser" {
		return "Choose an import source with --browser chrome, --browser dia or --browser safari."
	}
	if command == "web login" && name == "url" {
		return "Omit --url to open " + defaultWebPlayerURL + " or supply the page to open."
	}
	switch name {
	case "browser":
		return "Choose the Web Player browser, for example --browser chrome."
	case "browser-app":
		return "Quote application names with spaces, for example --browser-app 'Google Chrome'."
	case "url-contains":
		return "Use part of the target tab address, for example --url-contains pocketcasts.com."
	case "web-base":
		return "Supply the Web Player origin, for example --web-base https://play.pocketcasts.com."
	case "profile":
		return "Use the Chrome or Dia directory name, for example --profile 'Profile 1'. Omit this flag for Safari."
	case "email":
		return "Supply the sign-in address with --email person@example.com. Keep passwords out of command arguments."
	case "episode-json":
		return "Pass one quoted object like --episode-json '{\"uuid\":\"YOUR_EPISODE_UUID\"}' without individual fields."
	case "uuid":
		return "Copy the episode's uuid from pocketcastsctl queue api ls --json. A row number is not an episode ID."
	case "podcast":
		return "Use the show's podcast UUID from the episode data. Omit --podcast if unknown."
	case "title":
		return "Quote the full episode title, for example --title 'Morning Edition'."
	case "published":
		return "Include a time zone in the RFC3339 timestamp, for example --published 2026-01-02T15:04:05Z."
	case "url":
		return "Use a direct episode audio URL, for example --url https://example.com/episode.mp3."
	case "search":
		return "Quote a multiword title fragment, for example --search 'weekly news'."
	case "offset":
		return "Use a nonnegative number such as --offset 10 to skip the first ten matches."
	case "show-id":
		return "Copy the full podcast field from pocketcastsctl queue --json, not the episode UUID."
	case "limit":
		return "Use a whole number such as --limit 10. Zero removes the limit."
	case "interval":
		return "Include a time unit and a positive duration, for example --interval 5s."
	case "max-updates":
		return "Choose a snapshot count such as --max-updates 3. Zero keeps watching."
	case "columns":
		return "Choose comma-separated names from " + strings.Join(plainTables[command].names(), ", ") + "."
	case "since", "before":
		return "Use a UTC calendar date such as 2026-01-01."
	case "period":
		return "Choose " + strings.Join(periodChoices, ", ") + ". Weeks use ISO week-years."
	case "audio":
		return "Choose present or missing."
	case "publication":
		return "Choose dated, missing or invalid. Date bounds require dated entries."
	case "occurrence":
		return "Choose unique, duplicate, first, repeat or last. Duplicate includes the first copy."
	case "window":
		return "Choose from " + strings.Join(har.TimelineWindows(), ", ") + "."
	case "from", "until":
		return "Supply a timestamp with a zone, for example 2026-01-02T15:04:05Z."
	case "measure":
		return "Choose from " + strings.Join(har.MeasureNames(), ", ") + "."
	case "rank":
		return "Choose from " + strings.Join(har.MeasureRanks(), ", ") + "."
	case "group":
		return "Choose from " + strings.Join(har.MeasureGroups(), ", ") + "."
	case "area":
		return "Choose from " + strings.Join(inspectionAreas, ", ") + "."
	case "metric":
		return "Use --metric audio_missing or search help --values --metric."
	case "samples":
		return "Use --samples 3 for up to three example positions per indicator."
	case "kind":
		return "Choose from " + strings.Join(comparisonKinds, ", ") + "."
	case "sort-by":
		return "Choose from " + strings.Join(comparisonSorts, ", ") + "."
	case "min-shift":
		return "Use --min-shift 2 for shifts of two or more positions."
	case "baseline":
		if command == "queue compare" {
			return "Use --baseline before.json with a current queue export or --stdin."
		}
		return "Use --baseline before.har with a current capture file or --stdin."
	case "change":
		return "Choose from " + strings.Join(har.ChangeNames(), ", ") + "."
	case "order":
		return "Choose from " + strings.Join(har.OrderNames(), ", ") + "."
	case "min-delta":
		return "Use --min-delta 2 to ignore count changes smaller than two."
	case "section":
		return "Choose a section from " + statsSectionNames + ". For example, --section status."
	case "status":
		return "Choose an HTTP code such as 404, a class such as 4xx or unknown."
	case "method":
		return "Use an HTTP method such as --method POST."
	case "path-prefix":
		return "Start with a slash, for example --path-prefix /api/."
	case "min-count":
		return "Use --min-count 2 to hide groups seen only once."
	case "top":
		return "Use --top 10 for the ten most frequent groups. Zero keeps the default order."
	case "host":
		return "Use a hostname without a scheme, for example --host pocketcasts.com. Use --host= for all hosts."
	}
	return ""
}
