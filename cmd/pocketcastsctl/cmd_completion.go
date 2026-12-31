package main

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"pocketcastsctl/internal/browsercontrol"
)

var shells = []string{"bash", "zsh", "fish"}

func (cli invocation) runCompletion(args []string) int {
	if len(args) == 0 || isHelpArg(args[0]) {
		return cli.runHelp([]string{"completion"})
	}
	if len(args) != 1 {
		fmt.Fprintln(cli.stderr, "usage: pocketcastsctl completion <bash|zsh|fish>")
		return 2
	}
	shell := strings.ToLower(strings.TrimSpace(args[0]))
	script, ok := cli.completionScript(shell)
	if !ok {
		fmt.Fprintf(cli.stderr, "unknown shell: %s (supported: bash, zsh, fish)\n", shell)
		if match := spellingHint(shell, slices.Values(shells)); match != "" {
			cli.errf("hint: Did you mean %s?\n", match)
		}
		return 2
	}
	_, err := cli.checkedStdout().WriteString(script)
	return cli.plainStatus("completion", err)
}

// completionCommand is deliberately private to shell completion. It does not
// dispatch commands or define their help; the parsers remain authoritative.
type completionCommand struct {
	name                string
	options             []completionOption
	children            []completionCommand
	values              []string
	flagsAfterArguments bool
}

type completionOption struct {
	name       string
	takesValue bool
	values     []string
}

// Help accepts topic words, not the command's flags or operands. Only
// branches need resolver entries. Leaves are final word suggestions.
func helpCompletion() completionCommand {
	children := helpChildren()
	var branch func(string, string) completionCommand
	branch = func(path, name string) completionCommand {
		node := completionCommand{name: name}
		words := children[path]
		slices.Sort(words)
		for _, word := range words {
			next := word
			if path != "" {
				next = path + " " + word
			}
			if len(children[next]) > 0 {
				node.children = append(node.children, branch(next, word))
			} else {
				node.values = append(node.values, word)
			}
		}
		return node
	}
	root := branch("", "help")
	// A directory query treats options as literal search terms.
	terms := slices.Clone(children[""])
	var scopes []string
	for name := range commandSummaries {
		hasFlags := false
		for _, token := range synopsisTokens(usageText[name]) {
			if strings.HasPrefix(token, "--") {
				terms = append(terms, token)
				hasFlags = true
			}
		}
		if hasFlags {
			scopes = append(scopes, commandSelector(name))
		}
	}
	slices.Sort(terms)
	terms = slices.Compact(terms)
	directory := directoryTerms(terms)
	flagTerms := slices.Concat(terms, scopes)
	slices.Sort(flagTerms)
	// Both output modes search the same catalog. Share the read-only terms.
	layouts, examples, fields := layoutTerms(), exampleTerms(), fieldTerms()
	contracts := contractTerms()
	for _, mode := range helpListModes {
		values := directory
		switch mode {
		case "--flags", "--json-flags":
			values = flagTerms
		case "--layout", "--json-layout":
			values = layouts
		case "--examples", "--json-examples":
			values = examples
		case "--fields", "--json-fields":
			values = fields
		default:
			if slices.Contains(contractModes, mode) {
				values = contracts
			}
		}
		root.children = append(root.children, completionCommand{name: mode, values: values})
	}
	return root
}

func (cli invocation) completionTree() completionCommand {
	return completionTreeFor(cli.doctorCodeCatalog(""))
}

func canonicalCommands(codes doctorCatalog, help completionCommand) completionCommand {
	browsers := browsercontrol.BrowserNames()
	imports := []string{"chrome", "dia", "safari"}
	flags := func(names ...string) []completionOption {
		out := make([]completionOption, len(names))
		for i, name := range names {
			out[i] = completionOption{name: name}
		}
		return out
	}
	value := func(name string, choices ...string) completionOption {
		return completionOption{name: name, takesValue: true, values: choices}
	}
	leaf := func(name string, options ...completionOption) completionCommand {
		return completionCommand{name: name, options: options}
	}
	withOperands := func(name string, options ...completionOption) completionCommand {
		return completionCommand{name: name, options: options, flagsAfterArguments: true}
	}
	output := flags("json", "plain")
	onboarding := flags("json", "plain", "no-input")
	browser := []completionOption{value("browser", browsers...), value("browser-app"), value("url-contains")}
	importOptions := append([]completionOption{value("browser", imports...), value("profile")}, flags("force", "no-input", "json", "plain")...)
	picker := []completionOption{value("search"), value("limit"), {name: "recent"}, {name: "unplayed"}, {name: "in-progress"}}
	doctorCodes := slices.Sorted(maps.Keys(codes))

	remove := flags("dry-run", "force")
	table := func(command string) []completionOption {
		return []completionOption{value("columns", plainTables[command].names()...), {name: "header"}, {name: "jsonl"}}
	}
	add := append([]completionOption{value("episode-json")}, flags("dry-run")...)
	filters := append(flags("unplayed", "in-progress"), value("search"), value("since"), value("before"))
	episodes := slices.Concat(filters, []completionOption{value("show-id")})
	shows := slices.Concat(output, filters, table("queue shows"), []completionOption{value("min-count"), value("top")})
	listing := slices.Concat(flags("json", "plain", "count"), episodes, []completionOption{value("limit"), value("offset")}, table("queue"))
	tree := completionCommand{children: []completionCommand{
		{name: "alias", values: shells},
		help, {name: "version"},
		{name: "completion", values: shells},
		leaf("continue", slices.Concat(flags("local", "dry-run"), browser, []completionOption{value("web-base")})...),
		leaf("now", append(flags("json", "plain", "watch", "interactive", "verify-auth"), value("interval"), value("max-updates"))...),
		{name: "doctor", options: flags("json", "plain", "quick", "fix"), children: []completionCommand{
			{name: "explain", options: flags("json", "plain", "list"), flagsAfterArguments: true, values: doctorCodes},
		}},
		leaf("setup", onboarding...),
		{name: "config", children: []completionCommand{
			leaf("sources", output...),
			leaf("path"), leaf("show", flags("json", "saved")...),
			{name: "set", children: []completionCommand{{name: "browser", values: browsers}}},
		}},
		{name: "auth", children: []completionCommand{
			leaf("login", append([]completionOption{value("email")}, flags("password-stdin", "force", "no-input", "json", "plain")...)...),
			leaf("import-browser", importOptions...), leaf("refresh", output...), leaf("status", output...), leaf("verify", output...), leaf("logout", output...),
		}},
		{name: "web", children: []completionCommand{
			leaf("login", value("browser", browsers...), value("browser-app"), value("url")),
			leaf("play", browser...), leaf("pause", browser...), leaf("toggle", browser...),
			leaf("status", slices.Concat(browser, flags("details", "json", "plain"))...),
		}},
		{name: "queue", options: listing, children: []completionCommand{
			leaf("shows", shows...), leaf("stats", slices.Concat(flags("json"), episodes)...),
			withOperands("add", add...), withOperands("rm", remove...),
		}},
		leaf("pick", slices.Concat(picker, flags("local", "from-start", "id-only"), browser, []completionOption{value("web-base")})...),
		{name: "play", options: slices.Concat([]completionOption{value("search"), value("web-base")}, flags("dry-run"), browser), flagsAfterArguments: true, children: []completionCommand{withOperands("--local", flags("from-start", "dry-run")...)}},
		{name: "local", children: []completionCommand{
			withOperands("play", flags("from-start", "dry-run")...), leaf("pause"), leaf("resume"), leaf("stop"), leaf("status", output...),
		}},
	}}
	return tree
}

func completionTreeFor(codes doctorCatalog) completionCommand {
	tree := canonicalCommands(codes, helpCompletion())
	// Reuse canonical flag scopes, including browser values and trailing flags.
	paths := make(map[string]completionCommand, len(playbackShortcuts)+3)
	for _, group := range tree.children {
		switch group.name {
		case "web", "local":
			walkCompletion(group, group.name, func(node completionCommand, path string) { paths[path] = node })
		}
	}
	for _, name := range slices.Sorted(maps.Keys(playbackShortcuts)) {
		node := paths[playbackShortcuts[name]]
		node.name = name
		if hasLocalVariant(name) {
			local := paths["local "+name]
			local.name = "--local"
			node.children = []completionCommand{local}
		}
		tree.children = append(tree.children, node)
	}
	return tree
}

func walkCompletion(node completionCommand, path string, visit func(completionCommand, string)) {
	visit(node, path)
	for _, child := range node.children {
		childPath := child.name
		if path != "" {
			childPath = path + " " + child.name
		}
		walkCompletion(child, childPath, visit)
	}
}

func (node completionCommand) completionTokens() (children, options, valueOptions []string) {
	children = make([]string, len(node.children))
	for i, child := range node.children {
		children[i] = child.name
	}
	options = make([]string, len(node.options))
	for i, option := range node.options {
		options[i] = "--" + option.name
		if option.takesValue {
			valueOptions = append(valueOptions, options[i])
		}
	}
	return children, options, valueOptions
}

func completionBool(value bool) int {
	if value {
		return 1
	}
	return 0
}

func completionQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'"
}

func completionFishQuote(value string) string {
	// Most command words need neither escape.
	value = strings.ReplaceAll(value, "\\", "\\\\")
	return "'" + strings.ReplaceAll(value, "'", "\\'") + "'"
}

func completionWords(words []string, quote func(string) string) string {
	if len(words) == 0 {
		return ""
	}
	if len(words) == 1 {
		return quote(words[0])
	}
	var b strings.Builder
	size := 3*len(words) - 1
	for _, word := range words {
		size += len(word)
	}
	b.Grow(size)
	for i, word := range words {
		if i > 0 {
			b.WriteByte(' ')
		}
		if strings.ContainsAny(word, "'\\") {
			b.WriteString(quote(word))
		} else {
			b.WriteByte('\'')
			b.WriteString(word)
			b.WriteByte('\'')
		}
	}
	return b.String()
}

// Local status accepts both formats with JSON taking precedence. Only
// parsed options activate a conflict, never a free-form option value.
type exclusion struct {
	option string
	hides  []string
}

func completionExclusions() []exclusion {
	return []exclusion{
		{"--from-start", []string{"--id-only", "--browser", "--browser-app", "--url-contains", "--web-base"}},
		{"--id-only", []string{"--local", "--from-start", "--browser", "--browser-app", "--url-contains", "--web-base"}},
		{"--local", []string{"--id-only", "--browser", "--browser-app", "--url-contains", "--web-base"}},
		{"--browser", []string{"--local", "--id-only", "--from-start"}},
		{"--browser-app", []string{"--local", "--id-only", "--from-start"}},
		{"--url-contains", []string{"--local", "--id-only", "--from-start"}},
		{"--web-base", []string{"--local", "--id-only", "--from-start"}},
		{"--unplayed", []string{"--in-progress"}},
		{"--in-progress", []string{"--unplayed"}},
		{"--watch", []string{"--interactive", "--json", "--plain"}},
		{"--interactive", []string{"--watch", "--json", "--plain"}},
		{"--header", []string{"--jsonl", "--json", "--count"}},
		{"--jsonl", []string{"--header", "--json", "--plain", "--count"}},
		{"--columns", []string{"--json", "--count"}},
		{"--json", []string{"--jsonl", "--header", "--columns", "--plain", "--count", "--watch", "--interactive"}},
		{"--plain", []string{"--jsonl", "--json", "--count", "--watch", "--interactive"}},
		{"--count", []string{"--jsonl", "--header", "--columns", "--json", "--plain"}},
	}
}

// Only group identical resolver data. Keep the actual command path for
// parsing, exclusions and descriptions, including shortcut-specific hints.
type completionCase struct {
	paths, children, options, valueOptions, values []string
	afterArguments                                 bool
}

func completionCases(tree completionCommand) (commands, choices []completionCase) {
	walkCompletion(tree, "", func(node completionCommand, path string) {
		children, options, valueOptions := node.completionTokens()
		i := slices.IndexFunc(commands, func(c completionCase) bool {
			return c.afterArguments == node.flagsAfterArguments &&
				slices.Equal(c.children, children) && slices.Equal(c.options, options) &&
				slices.Equal(c.valueOptions, valueOptions) && slices.Equal(c.values, node.values)
		})
		if i < 0 {
			commands = append(commands, completionCase{children: children, options: options, valueOptions: valueOptions, values: node.values, afterArguments: node.flagsAfterArguments})
			i = len(commands) - 1
		}
		commands[i].paths = append(commands[i].paths, path)
		for _, opt := range node.options {
			if len(opt.values) == 0 {
				continue
			}
			j := slices.IndexFunc(choices, func(c completionCase) bool { return slices.Equal(c.values, opt.values) })
			if j < 0 {
				choices = append(choices, completionCase{values: opt.values})
				j = len(choices) - 1
			}
			choices[j].paths = append(choices[j].paths, path+"|--"+opt.name)
		}
	})
	return commands, choices
}

func arrayPatterns(paths []string) string {
	quoted := make([]string, len(paths))
	for i, path := range paths {
		quoted[i] = completionQuote(path)
	}
	return strings.Join(quoted, "|")
}

// Both array-based shells use the same resolver. The small adapters below
// handle their different word indexing and candidate-registration APIs.
func renderArrayCompletion(tree completionCommand, header, emit, adapter string) string {
	var b, choices strings.Builder
	b.Grow(26<<10 + len(emit) + len(adapter))
	b.WriteString(header)
	b.WriteString(`_pocketcastsctl_unquote() {
  local part="$1" prefix='' quote
  if [[ "$part" == -?*=* ]]; then
    prefix="${part%%=*}="
    part="${part#*=}"
  fi
  quote="${part:0:1}"
  if [[ "$quote" == "'" || "$quote" == '"' ]]; then
    part="${part:1}"
    part="${part%"$quote"}"
  fi
  unquoted="$prefix$part"
}

_pocketcastsctl_has_word() {
  local needle="$1" item
  shift
  for item in "$@"; do
    if [[ "$item" == "$needle" ]]; then return 0; fi
  done
  return 1
}

_pocketcastsctl_candidates() {
  local cur="$1" command_path='' pending='' word option candidate prefix='' positional=0 flags_started=0 after_arguments=0 end_options=0
  shift
  local active=' ' import_browser='' import_profile=''
  local -a children option_names value_options values choices excluded
  for word in "$@" ''; do
    case "$command_path" in
`)
	commands, values := completionCases(tree)
	for _, group := range commands {
		fmt.Fprintf(&b, "      %s) children=(%s); option_names=(%s); value_options=(%s); values=(%s); after_arguments=%d ;;\n", arrayPatterns(group.paths), completionWords(group.children, completionQuote), completionWords(group.options, completionQuote), completionWords(group.valueOptions, completionQuote), completionWords(group.values, completionQuote), completionBool(group.afterArguments))
	}
	for _, group := range values {
		fmt.Fprintf(&choices, "      %s) choices=(%s) ;;\n", arrayPatterns(group.paths), completionWords(group.values, completionQuote))
	}
	b.WriteString(`      *) return ;;
    esac
    # Process one final iteration to load the current path's metadata.
    if [[ $# -eq 0 ]]; then break; fi
    shift
    if [[ -n "$pending" ]]; then
      case "$pending" in
        --browser) import_browser="$word" ;;
        --profile) import_profile="$word" ;;
      esac
      pending=''
      continue
    fi
    if [[ $end_options -eq 1 ]]; then return 0; fi
    if [[ "$word" == -- ]]; then
      if [[ $after_arguments -eq 0 || $positional -eq 1 ]]; then return 0; fi
      end_options=1
      continue
    fi
    if [[ $flags_started -eq 0 && $positional -eq 0 ]] && _pocketcastsctl_has_word "$word" "${children[@]}"; then
      command_path="${command_path:+$command_path }$word"
      continue
    fi
    if [[ "$word" == -?* ]]; then
      flags_started=1
      option="${word%%=*}"
      [[ "$option" == --* ]] || option="-$option"
      _pocketcastsctl_has_word "$option" "${option_names[@]}" || return 0
      # The last assignment wins when a boolean option is repeated.
      active="${active/ $option / }"
      if _pocketcastsctl_has_word "$option" "${value_options[@]}"; then
        if [[ "$word" != *=* ]]; then
          pending="$option"
        elif [[ "$option" == --browser ]]; then
          import_browser="${word#*=}"
        elif [[ "$option" == --profile ]]; then
          import_profile="${word#*=}"
        fi
      else
        case "$word" in
          *=0|*=false|*=False|*=FALSE|*=f|*=F) continue ;;
        esac
      fi
      active+="$option "
      continue
    fi
    if [[ $after_arguments -eq 0 ]]; then return 0; fi
    positional=1
  done
  if [[ $end_options -eq 0 && -z "$pending" && "$cur" == -?*=* ]]; then
    pending="${cur%%=*}"; prefix="$pending="; cur="${cur#*=}"
    [[ "$pending" == --* ]] || pending="-$pending"
  fi
  if [[ "$command_path" == 'auth import-browser' ]]; then
    [[ "$import_browser" =~ ^[[:space:]]*[sS][aA][fF][aA][rR][iI][[:space:]]*$ ]] && excluded+=(--profile)
    [[ "$import_profile" == *[![:space:]]* ]] && excluded+=(safari)
  fi
  if [[ "$command_path" == pick ]]; then
    if [[ "$active" == *' --local '* ]]; then
      excluded+=(--local)
    else
      excluded+=(--from-start)
    fi
  fi
  if [[ "$command_path" == 'local status' || "$command_path" == 'status --local' ]]; then active=' '; fi
`)
	for _, rule := range completionExclusions() {
		fmt.Fprintf(&b, "  if [[ \"$active\" == *' %s '* ]]; then excluded+=(%s); fi\n", rule.option, completionWords(rule.hides, completionQuote))
	}
	b.WriteString(`  if [[ -n "$pending" ]]; then
    if [[ -n "$prefix" ]] && _pocketcastsctl_has_word "$pending" "${option_names[@]}" && ! _pocketcastsctl_has_word "$pending" "${value_options[@]}"; then
      choices=(false)
      _pocketcastsctl_has_word "$pending" "${excluded[@]}" || choices+=(true)
    else
      _pocketcastsctl_has_word "$pending" "${excluded[@]}" && return 0
      choices=()
      case "$command_path|$pending" in
`)
	b.WriteString(choices.String())
	b.WriteString(`      esac
    fi
  elif [[ $end_options -eq 1 ]]; then
    choices=("${values[@]}")
  elif [[ $positional -eq 1 ]]; then
    choices=("${option_names[@]}")
  elif [[ $flags_started -eq 1 ]]; then
    choices=("${option_names[@]}" "${values[@]}")
  else
    choices=("${children[@]}" "${option_names[@]}" "${values[@]}")
  fi
  if [[ "$pending" == --columns ]]; then
    local field
    while [[ "$cur" == *,* ]]; do
      field="${cur%%,*}"
      _pocketcastsctl_has_word "$field" "${choices[@]}" || return 0
      _pocketcastsctl_has_word "$field" "${excluded[@]}" && return 0
      excluded+=("$field")
      prefix="$prefix$field,"
      cur="${cur#*,}"
    done
  fi
  for candidate in "${choices[@]}"; do
    [[ "$candidate" == "$cur"* ]] || continue
    _pocketcastsctl_has_word "$candidate" "${excluded[@]}" && continue
`)
	b.WriteString(emit)
	b.WriteString(`  done
  return 0
}
`)
	b.WriteString(adapter)
	return b.String()
}

func renderFishCompletion(tree completionCommand, codes doctorCatalog) string {
	var b, choices strings.Builder
	descriptions := fishDescriptions(tree, codes)
	b.Grow(31<<10 + len(descriptions))
	b.WriteString(`function __pocketcastsctl_candidates
    set -l tokens (commandline -opc)
    set -e tokens[1]
    set -l cur (commandline -ct)
    if string match -qr -- "[\"']" "$cur"
        set -l unquoted (string unescape -- "$cur")
        if set -q unquoted[1]
            set cur "$unquoted"
        end
    end
    set -l command_path ''
    set -l pending ''
    set -l prefix ''
    set -l positional 0
    set -l flags_started 0
    set -l after_arguments 0
    set -l end_options 0
    set -l children
    set -l option_names
    set -l value_options
    set -l values
    set -l active
    set -l import_browser ''
    set -l import_profile ''
    set -l remaining (count $tokens)
    for word in $tokens ''
        switch $command_path
`)
	commands, values := completionCases(tree)
	for _, group := range commands {
		fmt.Fprintf(&b, "            case %s\n                set children %s\n                set option_names %s\n                set value_options %s\n                set values %s\n                set after_arguments %d\n", completionWords(group.paths, completionFishQuote), completionWords(group.children, completionFishQuote), completionWords(group.options, completionFishQuote), completionWords(group.valueOptions, completionFishQuote), completionWords(group.values, completionFishQuote), completionBool(group.afterArguments))
	}
	for _, group := range values {
		fmt.Fprintf(&choices, "            case %s\n                set choices %s\n", completionWords(group.paths, completionFishQuote), completionWords(group.values, completionFishQuote))
	}
	b.WriteString(`            case '*'
                return
        end
        if test $remaining -eq 0
            break
        end
        set remaining (math $remaining - 1)
        if test -n "$pending"
            if test "$pending" = --browser
                set import_browser "$word"
            else if test "$pending" = --profile
                set import_profile "$word"
            end
            set pending ''
            continue
        end
        if test $end_options -eq 1
            return
        end
        if test "$word" = --
            if test $after_arguments -eq 0; or test $positional -eq 1
                return
            end
            set end_options 1
            continue
        end
        if test $flags_started -eq 0; and test $positional -eq 0; and contains -- "$word" $children
            set command_path (string trim -- "$command_path $word")
            continue
        end
        if string match -qr -- '^-.+' "$word"
            set flags_started 1
            set -l option (string split -m1 = -- "$word")[1]
            if not string match -q -- '--*' "$option"
                set option "-$option"
            end
            contains -- "$option" $option_names; or return
            if contains -- "$option" $value_options
                if not string match -q '*=*' -- "$word"
                    set pending "$option"
                else if test "$option" = --browser
                    set import_browser (string split -m1 = -- "$word")[2]
                else if test "$option" = --profile
                    set import_profile (string split -m1 = -- "$word")[2]
                end
            else if string match -qr -- '=(0|false|False|FALSE|f|F)$' "$word"
                if contains -- "$option" $active
                    set active (string match -v -- "$option" $active)
                end
                continue
            end
            contains -- "$option" $active; or set -a active "$option"
            continue
        end
        if test $after_arguments -eq 0
            return
        end
        set positional 1
    end
    if test $end_options -eq 0; and test -z "$pending"; and string match -qr -- '^-.+=' "$cur"
        set -l pair (string split -m1 = -- "$cur")
        set pending $pair[1]
        set prefix "$pending="
        set cur $pair[2]
        if not string match -q -- '--*' "$pending"
            set pending "-$pending"
        end
    end
    set -l excluded
    if test "$command_path" = 'auth import-browser'
        string match -qri -- '^[[:space:]]*safari[[:space:]]*$' "$import_browser"; and set -a excluded --profile
        string match -qr -- '[^[:space:]]' "$import_profile"; and set -a excluded safari
    end
    if test "$command_path" = pick
        if contains -- --local $active
            set -a excluded --local
        else
            set -a excluded --from-start
        end
    end
    if contains -- "$command_path" 'local status' 'status --local'
        set active
    end
`)
	for _, rule := range completionExclusions() {
		fmt.Fprintf(&b, "    contains -- %s $active; and set -a excluded %s\n", completionFishQuote(rule.option), completionWords(rule.hides, completionFishQuote))
	}
	b.WriteString(`    set -l choices
    if test -n "$pending"
        if test -n "$prefix"; and contains -- "$pending" $option_names; and not contains -- "$pending" $value_options
            set choices false
            contains -- "$pending" $excluded; or set -a choices true
        else
            contains -- "$pending" $excluded; and return
            switch "$command_path|$pending"
`)
	b.WriteString(choices.String())
	b.WriteString(`            end
        end
    else if test $end_options -eq 1
        set choices $values
    else if test $positional -eq 1
        set choices $option_names
    else if test $flags_started -eq 1
        set choices $option_names $values
    else
        set choices $children $option_names $values
    end
    if test "$pending" = --columns
        while string match -q '*,*' -- "$cur"
            set -l pair (string split -m1 , -- "$cur")
            contains -- "$pair[1]" $choices; or return
            contains -- "$pair[1]" $excluded; and return
            set -a excluded "$pair[1]"
            set prefix "$prefix$pair[1],"
            set cur "$pair[2]"
        end
    end
    # Filter static words in one call. Without arguments string match
    # can read stdin, so skip it when the choice list is empty.
    if test -n "$cur"; and set -q choices[1]
        set -l pattern (string escape --style=regex -- "$cur")
        set choices (string match -r -- "^$pattern.*" $choices)
    end
    set -l context "$command_path"
    test -n "$pending"; and set context "$command_path|$pending"
    for candidate in $choices
        contains -- "$candidate" $excluded; and continue
        set -l description ''
`)
	b.WriteString(descriptions)
	b.WriteString(`        if test -n "$description"
            printf '%s\t%s\n' "$prefix$candidate" "$description"
        else
            printf '%s\n' "$prefix$candidate"
        end
    end
end
complete -c pocketcastsctl -f -a '(__pocketcastsctl_candidates)'
`)
	return b.String()
}

func (cli invocation) completionScript(shell string) (string, bool) {
	switch shell {
	case "bash":
		return renderArrayCompletion(cli.completionTree(), "#!/usr/bin/env bash\n", `    printf '%s\n' "$prefix$candidate"
`, `_pocketcastsctl_completions() {
  # Bash through 4.2 reports COMP_POINT in bytes. Newer Bash reports
  # characters, so leave the active locale in place for its string offsets.
  if (( BASH_VERSINFO[0] < 4 || (BASH_VERSINFO[0] == 4 && BASH_VERSINFO[1] <= 2) )); then
    local LC_ALL=C
  fi
  local candidate cur raw_cur i word text="$COMP_LINE" prefix start end unquoted
  local -a prior starts ends
  COMPREPLY=()
  (( COMP_CWORD > 0 )) || return 0
  # Bash versions differ in whether COMP_WORDS splits on readline word breaks.
  # Locate fragments in the original line, then join only adjacent fragments.
  # Work backwards to keep repeated words and preceding commands unambiguous.
  for ((i=${#COMP_WORDS[@]}-1; i>=0; i--)); do
    word="${COMP_WORDS[i]}"
    starts[i]=-1
    ends[i]=-1
    if [[ -n "$word" && "$text" == *"$word"* ]]; then
      prefix="${text%"$word"*}"
      starts[i]=${#prefix}
      ends[i]=$((${#prefix}+${#word}))
      text="$prefix"
    fi
  done
  if [[ -z "${COMP_WORDS[COMP_CWORD]}" ]]; then
    starts[COMP_CWORD]=$COMP_POINT
    ends[COMP_CWORD]=$COMP_POINT
  fi
  for ((i=1; i<=COMP_CWORD; i++)); do
    word="${COMP_WORDS[i]}"
    start=${starts[i]}
    end=${ends[i]}
    if (( i == COMP_CWORD && start >= 0 && COMP_POINT >= start && COMP_POINT < end )); then
      word="${word:0:COMP_POINT-start}"
    fi
    if (( i > 1 && start >= 0 && start == ends[i-1] )); then
      prior[${#prior[@]}-1]+="$word"
    else
      prior+=("$word")
    fi
  done
  raw_cur="${prior[${#prior[@]}-1]}"
  for ((i=0; i<${#prior[@]}; i++)); do
    _pocketcastsctl_unquote "${prior[i]}"
    prior[i]="$unquoted"
  done
  cur="${prior[${#prior[@]}-1]}"
  unset 'prior[${#prior[@]}-1]'
  # Bash 3.2 treats empty arrays as unset under nounset. Relax the option
  # inside the resolver subprocess so the interactive shell keeps its setting.
  while IFS= read -r candidate; do
    # A quote around the whole assignment protects its equals sign.
    if [[ "$raw_cur" == -?*=* && "$COMP_WORDBREAKS" == *"="* ]]; then
      candidate="${candidate#*=}"
    fi
    if [[ "$raw_cur" == *,* && "$COMP_WORDBREAKS" == *","* && "$raw_cur" != *\"* && "$raw_cur" != *\'* ]]; then
      candidate="${candidate##*,}"
    fi
    COMPREPLY+=("$candidate")
  done < <(
    set +u
    _pocketcastsctl_candidates "$cur" "${prior[@]}"
  )
}
complete -F _pocketcastsctl_completions pocketcastsctl
`), true
	case "zsh":
		codes := cli.doctorCodeCatalog("")
		tree := completionTreeFor(codes)
		return renderArrayCompletion(tree, "#compdef pocketcastsctl\n", zshDescriptions(tree, codes), `_pocketcastsctl_completions() {
  local description unquoted cur="${(Q)words[CURRENT]}"
  local -a candidates displays prior
  if (( CURRENT > 2 )); then prior=("${(@Q)words[2,CURRENT-1]}"); fi
  # (Q) preserves incomplete quotes. Match the prefix inside them as well.
  if [[ "$cur" == "${words[CURRENT]}" ]]; then
    _pocketcastsctl_unquote "$cur"
    cur="$unquoted"
  fi
  _pocketcastsctl_candidates "$cur" "${prior[@]}"
  (( ${#candidates[@]} )) || return 0
  compadd -d displays -a candidates
}
_pocketcastsctl_completions "$@"
`), true
	case "fish":
		codes := cli.doctorCodeCatalog("")
		return renderFishCompletion(completionTreeFor(codes), codes), true
	default:
		return "", false
	}
}
