package main

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"pocketcastsctl/internal/browsercontrol"
)

var completionTopics = map[string]string{
	"help --fixture":          "Generate a synthetic JSON report with all documented fields.",
	"help --invalid-fixtures": "Generate one mistyped input and expected diagnostic per field.",

	"help --python-errors": "Generate Python functions to check and mask parsed JSON reports.",
	"help --js-errors":     "Generate a JavaScript module to check and mask parsed JSON reports.",
	"help --jq-pick":       "Generate a jq filter keeping documented fields and their values.",
	"help --jq-mask":       "Generate a jq filter replacing values with placeholders.",
	"help --jq-rows":       "Generate a jq filter for flat records with dotted keys.",
	"help --sqlite":        "Generate a read-only SQLite query for a bound JSON report.",
	"help --jq-diff":       "Generate a jq filter listing changed report paths without values.",
	"help --jq-profile":    "Generate a jq filter counting types and missing keys across reports.",
	"help --swift":         "Generate Swift Decodable types for a JSON report or row.",
	"help --go":            "Generate Go structs for a JSON report or row.",
	"help --python":        "Generate Python 3.11+ types for a JSON report or row.",
	"help --typescript":    "Generate TypeScript types for a JSON report or row.",
	"help --schema":        "Export a JSON Schema for one report or JSON Lines row.",
	"help --jq-errors":     "Generate a jq filter listing missing and mistyped fields.",
	"help --json-flags":    "Export flag meanings and value hints as JSON.",
	"help --layout":        "Find plain output columns and keys.",
	"help --json-layout":   "Export plain output layouts as JSON.",
	"help --json-examples": "Export tasks and argument lists as JSON.",
	"help --json-fields":   "Export matching field definitions as JSON.",
	"help --fields":        "Find JSON paths, types and optional fields.",
	"auth":                 "Manage the API session.",
	"config":               "Inspect and change saved settings.",
	"help":                 "Look up commands, flags and examples offline.",
	"queue":                "List Up Next or choose a queue command.",
	"web":                  "Control the Web Player in a browser.",
	"version":              "Show build information.",
	"help --list":          "Search commands and summaries.",
	"help --json":          "Export matching commands and syntax as JSON.",
	"help --plain":         "List matching command names only.",
	"help --examples":      "Find examples by task or flag.",
	"help --flags":         "Compare flag effects by command.",
}

func browserNote(name string) string {
	return "Default macOS app: " + browsercontrol.ResolveBrowser(name, "").AppName + "."
}

// A key search spans commands. Give shared labels a neutral description
// instead of letting the last layout overwrite the first one.
func layoutKeyNotes() map[string]string {
	notes := map[string]string{
		"browser":             "Browser used for import or configured for the Web Player.",
		"code":                "Diagnostic identifier or authentication failure code.",
		"command":             "Command name in help, authentication or setup output.",
		"error":               "Failure details when a command reports an error.",
		"id":                  "Doctor check ID or displayed queue episode ID.",
		"method":              "Sign-in method for the session.",
		"persistence_outcome": "Partial result when saving session changes fails.",
		"podcast":             "Podcast ID for an episode or a group of queue entries.",
		"scope":               "Access scope of the API session.",
		"source":              "Credential origin or the layer supplying a setting.",
		"state":               "Web Player state as a single line.",
		"status":              "Operation result, diagnostic outcome or local player state.",
		"title":               "Episode title or diagnostic label.",
	}
	for _, section := range plainLayouts() {
		for _, field := range section.fields {
			if _, exists := notes[field.name]; !exists {
				notes[field.name] = field.note
			}
		}
	}
	return notes
}

// A field name can occur in multiple shapes. Keep the type beside its
// path so an optional value in one report does not imply it in another.
func fieldPathNotes() map[string]string {
	paths := make(map[string][]string)
	for _, section := range fieldGuide {
		for _, field := range section.fields {
			name := field.leaf()
			entry := field.path + " (" + field.kind + ")"
			if !slices.Contains(paths[name], entry) {
				paths[name] = append(paths[name], entry)
			}
		}
	}
	notes := make(map[string]string, len(paths))
	for name, entries := range paths {
		notes[name] = strings.Join(entries, ", ")
	}
	return notes
}

// The paired text and JSON modes offer the same selectors. Dispatch by
// help mode first so each lookup scans only its own candidate names.
type helpDescriptionTable struct {
	paths []string
	notes map[string]string
}

// Exact key searches can match several paths. List the reports that
// supply the key, leaving the full jq paths on the bare-name suggestions.
func fieldKeyReports() map[string]string {
	reports := map[string][]string{}
	for _, section := range fieldGuide {
		for _, name := range section.commands {
			if section.modifier != "" {
				name += " " + section.modifier
			}
			for _, field := range section.fields {
				key := "key." + field.leaf()
				if !slices.Contains(reports[key], name) {
					reports[key] = append(reports[key], name)
				}
			}
		}
	}
	notes := make(map[string]string, len(reports))
	for key, names := range reports {
		slices.Sort(names)
		notes[key] = "In " + strings.Join(names, ", ") + "."
	}
	return notes
}

func columnSelectorNotes() map[string]string {
	notes := map[string]string{"column.podcast": "Podcast ID for a queue entry or show group."}
	for _, layout := range plainTables {
		for _, field := range layout.fields {
			key := "column." + field.name
			if notes[key] == "" {
				notes[key] = field.note
			}
		}
	}
	return notes
}

func commandSelectorNotes() map[string]string {
	notes := map[string]string{"cmd.help": completionTopics["help"]}
	for name, summary := range commandSummaries {
		notes[commandSelector(name)] = summary
	}
	return notes
}

func helpDescriptionTables() []helpDescriptionTable {
	fields := fieldPathNotes()
	maps.Copy(fields, fieldSelectorNotes)
	layout := map[string]string{"guard.all": "Check selected JSON Lines columns one row at a time."}
	for key, note := range layoutKeyNotes() {
		layout["key."+key] = note
	}
	return []helpDescriptionTable{
		{[]string{"command selector"}, commandSelectorNotes()},
		{[]string{"field key"}, fieldKeyReports()},
		{[]string{"help --examples", "help --json-examples"}, columnSelectorNotes()},
		{[]string{"help --fields", "help --json-fields"}, fields},
		{[]string{"help --layout", "help --json-layout"}, layout},
		{[]string{"help --list", "help --plain", "help --json"}, planSelectorNotes},
	}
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
			topic = strings.TrimPrefix(topic, "help ")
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
		command := path
		for _, field := range plainTables[command].fields {
			add("--columns|"+field.name, field.note)
		}
		for _, opt := range node.options {
			flag := "--" + opt.name
			add(flag, flagNote(command, flag))
			if opt.name == "browser" {
				for _, value := range opt.values {
					add(flag+"|"+value, browserNote(value))
				}
			}
		}
	})
	return groups
}

// Reserve the text and pattern bytes plus shell syntax per case.
func descriptionSize(groups map[string][]string, overhead int) int {
	size := 0
	for note, patterns := range groups {
		size += len(note) + overhead
		for _, key := range patterns {
			size += len(key) + 3
		}
	}
	return size
}

func zshDescriptions(tree completionCommand, codes doctorCatalog) string {
	groups := completionDescriptions(tree, codes)
	tables := helpDescriptionTables()
	var b strings.Builder
	b.Grow(descriptionSize(groups, 32) + helpDescriptionSize(tables))
	b.WriteString(`    description=''
    local description_path="$command_path"
    case "$command_path|$candidate" in
      'help --'*'|cmd.'*) description_path='command selector' ;;
      'help --fields|key.'*|'help --json-fields|key.'*) description_path='field key' ;;
    esac
    case "$description_path" in
`)
	for _, table := range tables {
		fmt.Fprintf(&b, "      %s) case \"$candidate\" in\n", arrayPatterns(table.paths))
		for _, word := range slices.Sorted(maps.Keys(table.notes)) {
			fmt.Fprintf(&b, "        %s) description=%s ;;\n", completionQuote(word), completionQuote(table.notes[word]))
		}
		b.WriteString("      esac ;;\n")
	}
	b.WriteString(`      *) case "$command_path|${pending:+$pending|}$candidate" in
`)
	for _, note := range slices.Sorted(maps.Keys(groups)) {
		fmt.Fprintf(&b, "        %s) description=%s ;;\n", arrayPatterns(groups[note]), completionQuote(note))
	}
	// The adapter owns both arrays. Keep display text out of inserted words.
	b.WriteString(`      esac ;;
    esac
    candidates+=("$prefix$candidate")
    displays+=("$prefix$candidate${description:+  --  $description}")
`)
	return b.String()
}

func helpDescriptionSize(tables []helpDescriptionTable) int {
	size := 512
	for _, table := range tables {
		for word, note := range table.notes {
			size += len(word) + len(note) + 44
		}
	}
	return size
}

func fishDescriptions(tree completionCommand, codes doctorCatalog) string {
	groups := completionDescriptions(tree, codes)
	tables := helpDescriptionTables()
	var b strings.Builder
	b.Grow(descriptionSize(groups, 48) + helpDescriptionSize(tables))
	b.WriteString(`        set -l description_path "$command_path"
        switch "$command_path|$candidate"
          case 'help --*|cmd.*'
            set description_path 'command selector'
          case 'help --fields|key.*' 'help --json-fields|key.*'
            set description_path 'field key'
        end
        switch "$description_path"
`)
	for _, table := range tables {
		fmt.Fprintf(&b, "          case %s\n            switch \"$candidate\"\n", completionWords(table.paths, completionFishQuote))
		for _, word := range slices.Sorted(maps.Keys(table.notes)) {
			fmt.Fprintf(&b, "            case %s; set description %s\n", completionFishQuote(word), completionFishQuote(table.notes[word]))
		}
		b.WriteString("            end\n")
	}
	b.WriteString("          case '*'\n            switch \"$context|$candidate\"\n")
	for _, note := range slices.Sorted(maps.Keys(groups)) {
		fmt.Fprintf(&b, "            case %s; set description %s\n", completionWords(groups[note], completionFishQuote), completionFishQuote(note))
	}
	b.WriteString("            end\n        end\n")
	return b.String()
}
