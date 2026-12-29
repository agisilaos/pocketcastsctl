package main

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"pocketcastsctl/internal/browsercontrol"
	"pocketcastsctl/internal/har"
)

var completionTopics = map[string]string{
	"help --json-flags":    "Export flag meanings and value hints as JSON.",
	"help --values":        "Compare choices for queue, HAR and config flags.",
	"help --json-values":   "Export choices with use cases and commands.",
	"help --layout":        "Find plain output columns and keys.",
	"help --json-layout":   "Export plain output layouts as JSON.",
	"help --json-examples": "Export tasks and argument lists as JSON.",
	"help --json-fields":   "Export matching field definitions as JSON.",
	"help --fields":        "Find JSON paths, types and optional fields.",
	"auth":                 "Manage the API session.",
	"config":               "Inspect and change saved settings.",
	"har":                  "Analyze or redact a network capture.",
	"help":                 "Look up commands, flags and examples offline.",
	"local":                "Control local audio playback.",
	"queue":                "List Up Next or choose a queue command.",
	"queue api":            "Work with the account's Up Next queue.",
	"web":                  "Control the Web Player in a browser.",
	"version":              "Show build information.",
	"start":                "Deprecated shortcut for setup.",
	"help --list":          "Search commands and summaries.",
	"help --json":          "Export matching commands and syntax as JSON.",
	"help --plain":         "List matching command names only.",
	"help --examples":      "Find examples by task or flag.",
	"help --flags":         "Compare flag effects by command.",
}

func completionTopic(path string) string {
	if target := playbackShortcuts[path]; target != "" {
		return target
	}
	if name, ok := strings.CutSuffix(path, " --local"); ok && hasLocalVariant(name) {
		return "local " + name
	}
	for _, alias := range compatibilityAliases {
		if !alias.deprecated && strings.Join(alias.name, " ") == path {
			return strings.Join(alias.target, " ")
		}
	}
	return path
}

var harFilterNotes = map[string]string{
	"1xx":     "Informational responses (100–199).",
	"2xx":     "Successful responses (200–299).",
	"3xx":     "Redirection responses (300–399), including 304 Not Modified.",
	"4xx":     "Client errors (400–499), including 401 and 403.",
	"5xx":     "Server errors (500–599).",
	"unknown": "Missing response status or code outside 100–599.",
	"GET":     "Requests to retrieve a resource.",
	"POST":    "Requests to submit data for processing.",
	"PUT":     "Requests to create or replace a resource.",
	"PATCH":   "Requests to apply partial changes.",
	"DELETE":  "Requests to remove a resource.",
	"HEAD":    "Requests for response headers without the body.",
	"OPTIONS": "Requests for communication options, including CORS preflights.",
}

func browserNote(name string) string {
	return "Default macOS app: " + browsercontrol.ResolveBrowser(name, "").AppName + "."
}

// Embed static descriptions so pressing Tab never invokes pocketcastsctl.
// Group identical text across commands and their help topics.
func completionDescriptions(tree completionCommand, codes doctorCatalog) map[string][]string {
	groups := map[string][]string{}
	walkCompletion(tree, "", func(node completionCommand, path string) {
		add := func(word, note string) {
			if note != "" {
				groups[note] = append(groups[note], path+"|"+word)
			}
		}
		describe := func(word string) {
			topic := strings.TrimSpace(path + " " + word)
			if note := completionTopics[topic]; note != "" {
				add(word, note)
				return
			}
			topic = completionTopic(strings.TrimPrefix(topic, "help "))
			if note := commandSummaries[topic]; note != "" {
				add(word, note)
			} else {
				add(word, completionTopics[topic])
			}
		}
		for _, child := range node.children {
			describe(child.name)
		}
		switch path {
		case "config set browser":
			for _, name := range node.values {
				add(name, browserNote(name))
			}
		case "alias":
			add("bash", "Define pc with Bash completion if already loaded.")
			add("zsh", "Define pc with Zsh completion if registered.")
			add("fish", "Define pc as a Fish wrapper that inherits completions.")
		case "completion":
			add("bash", "Generate a script for Bash programmable completion.")
			add("zsh", "Generate an autoload file named _pocketcastsctl for fpath.")
			add("fish", "Generate pocketcastsctl.fish for the Fish completions directory.")
		}
		if path == "doctor explain" {
			for _, code := range node.values {
				add(code, codes[code].Title)
			}
		} else if path == "help" || (strings.HasPrefix(path, "help ") && !strings.HasPrefix(path, "help --")) {
			for _, word := range node.values {
				describe(word)
			}
		}
		command := completionTopic(path)
		if command == "queue" {
			command = "queue api ls"
		}
		for _, field := range plainTables[command].fields {
			add("--columns|"+field.name, field.note)
		}
		for _, opt := range node.options {
			flag := "--" + opt.name
			add(flag, flagNote(command, flag))
			for _, value := range opt.values {
				switch opt.name {
				case "measure":
					add(flag+"|"+value, har.MeasureNote(value))
				case "rank":
					for _, field := range plainTables[command].fields {
						if field.name == value {
							add(flag+"|"+value, field.note)
						}
					}
				case "method", "status":
					add(flag+"|"+value, harFilterNotes[value])
				case "browser":
					add(flag+"|"+value, browserNote(value))
				default:
					if note := valueNotes[flag][value]; note != "" {
						add(flag+"|"+value, note)
					}
				}
			}
		}
	})
	return groups
}

func zshDescriptions(tree completionCommand, codes doctorCatalog) string {
	groups := completionDescriptions(tree, codes)
	var b strings.Builder
	b.WriteString(`    description=''
    case "$command_path|${pending:+$pending|}$candidate" in
`)
	for _, note := range slices.Sorted(maps.Keys(groups)) {
		patterns := groups[note]
		for i, key := range patterns {
			patterns[i] = completionQuote(key)
		}
		fmt.Fprintf(&b, "      %s) description=%s ;;\n", strings.Join(patterns, "|"), completionQuote(note))
	}
	// The adapter owns both arrays. Keep display text out of inserted words.
	b.WriteString(`    esac
    candidates+=("$prefix$candidate")
    displays+=("$prefix$candidate${description:+  --  $description}")
`)
	return b.String()
}

func fishDescriptions(tree completionCommand, codes doctorCatalog) string {
	groups := completionDescriptions(tree, codes)
	var b strings.Builder
	for _, note := range slices.Sorted(maps.Keys(groups)) {
		fmt.Fprintf(&b, "                case %s\n                    set description %s\n", completionWords(groups[note], completionFishQuote), completionFishQuote(note))
	}
	return b.String()
}
