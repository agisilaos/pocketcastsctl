package main

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"pocketcastsctl/internal/browsercontrol"
	"pocketcastsctl/internal/har"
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
	for name := range commandSummaries {
		for _, token := range synopsisTokens(usageText[name]) {
			if strings.HasPrefix(token, "--") {
				terms = append(terms, token)
			}
		}
	}
	slices.Sort(terms)
	terms = slices.Compact(terms)
	for _, mode := range helpListModes {
		values := terms
		switch mode {
		case "--values", "--json-values":
			values = valueTerms()
		case "--layout", "--json-layout":
			values = layoutTerms()
		case "--examples", "--json-examples":
			values = exampleTerms()
		case "--fields", "--json-fields":
			values = fieldTerms()
		}
		root.children = append(root.children, completionCommand{name: mode, values: values})
	}
	return root
}

func (cli invocation) completionTree() completionCommand {
	return completionTreeFor(cli.doctorCodeCatalog(""))
}

func completionTreeFor(codes doctorCatalog) completionCommand {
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
	setupCommands := []completionCommand{
		leaf("run", onboarding...), leaf("check", onboarding...),
		leaf("auth", onboarding...), leaf("verify", onboarding...),
	}
	browser := []completionOption{value("browser", browsers...), value("browser-app"), value("url-contains")}
	importOptions := append([]completionOption{value("browser", imports...), value("profile")}, flags("force", "no-input", "json", "plain")...)
	tabs := []completionOption{value("browser", browsers...), value("browser-app"), {name: "json"}, {name: "plain"}}
	reorder := flags("dry-run", "json", "raw")
	picker := []completionOption{value("search"), value("limit"), {name: "recent"}, {name: "unplayed"}, {name: "in-progress"}}
	doctorCodes := slices.Sorted(maps.Keys(codes))

	remove := flags("dry-run", "force", "no-input", "raw")
	table := func(command string) []completionOption {
		return []completionOption{value("columns", plainTables[command].names()...), {name: "header"}, {name: "jsonl"}}
	}
	report := slices.Concat([]completionOption{value("host"), value("status", "1xx", "2xx", "3xx", "4xx", "5xx", "unknown"), value("method", "GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS"), value("path-prefix"), value("min-count"), value("top")}, flags("stdin"), output)
	harReport := func(name string, extra ...string) completionCommand {
		options := slices.Concat(report, table("har "+name), flags(extra...))
		if name == "timeline" {
			options = append(options, value("measure", har.MeasureNames()...), value("rank", har.MeasureRanks()...), value("window", har.TimelineWindows()...), value("from"), value("until"))
		}
		if name == "measures" {
			options = append(options, value("measure", har.MeasureNames()...), value("group", har.MeasureGroups()...), value("rank", har.MeasureRanks()...))
		}
		if name == "compare" {
			options = append(options, value("baseline"), value("change", har.ChangeNames()...), value("order", har.OrderNames()...), value("min-delta"))
		}
		if name == "stats" || name == "compare" {
			options = append(options, value("section", har.StatsSections()...))
		}
		return withOperands(name, options...)
	}
	add := []completionOption{value("episode-json")}
	for _, name := range episodeFieldFlags {
		add = append(add, value(name))
	}
	add = append(add, completionOption{name: "raw"})
	filters := append(flags("unplayed", "in-progress"), value("search"), value("limit"), value("offset"), value("show-id"), value("since"), value("before"), value("audio", audioChoices...), value("publication", publicationChoices...), value("occurrence", occurrenceChoices...))
	group := func(name string, extra ...completionOption) completionCommand {
		return leaf(name, slices.Concat(output, filters, table("queue api "+name), []completionOption{value("min-count"), value("top")}, extra)...)
	}
	listing := slices.Concat(flags("json", "raw", "plain", "count"), filters, table("queue api ls"))
	tree := completionCommand{children: []completionCommand{
		{name: "alias", values: shells},
		helpCompletion(), {name: "version"},
		{name: "completion", values: shells},
		leaf("continue", slices.Concat(flags("local", "dry-run"), browser, []completionOption{value("web-base")})...),
		leaf("now", append(flags("json", "plain", "watch", "interactive", "verify-auth"), value("interval"), value("max-updates"))...),
		{name: "doctor", options: flags("json", "plain", "quick", "full", "fix", "apply"), children: []completionCommand{
			{name: "explain", options: flags("json", "plain", "list"), flagsAfterArguments: true, values: doctorCodes},
		}},
		{name: "setup", options: onboarding, children: setupCommands},
		{name: "start", options: onboarding, children: setupCommands},
		{name: "config", children: []completionCommand{
			leaf("sources", slices.Concat(output, table("config sources"), flags("overrides"), []completionOption{value("setting", sourceSettings...)})...),
			leaf("init", flags("force")...), leaf("path"), leaf("show", flags("json", "reveal-secrets", "saved")...),
			{name: "set", children: []completionCommand{{name: "browser", values: browsers}}},
		}},
		{name: "auth", children: []completionCommand{
			leaf("login", append([]completionOption{value("email")}, flags("password-stdin", "force", "no-input", "json", "plain")...)...),
			leaf("import-browser", importOptions...), leaf("refresh", output...), leaf("status", output...), leaf("verify", output...), leaf("logout", output...),
		}},
		{name: "web", children: []completionCommand{
			leaf("login", value("browser", browsers...), value("browser-app"), value("url")), leaf("tabs", tabs...),
			leaf("play", browser...), leaf("pause", browser...), leaf("toggle", browser...), leaf("next", browser...), leaf("prev", browser...),
			leaf("status", slices.Concat(browser, flags("details", "json", "plain"))...),
		}},
		{name: "queue", options: listing, children: []completionCommand{
			withOperands("inspect", slices.Concat(output, flags("stdin"), table("queue inspect"), []completionOption{value("area", inspectionAreas...), value("metric", inspectionMetrics...), value("samples"), value("show-id"), value("min-count"), value("top")})...),
			withOperands("compare", slices.Concat(output, flags("stdin"), table("queue compare"), []completionOption{value("baseline"), value("kind", comparisonKinds...), value("sort-by", comparisonSorts...), value("min-shift"), value("show-id"), value("offset"), value("limit")})...),
			leaf("ls", slices.Concat(flags("json", "plain", "count"), table("queue ls"), []completionOption{value("search"), value("limit"), value("offset")}, browser)...),
			{name: "api", children: []completionCommand{
				leaf("ls", listing...), group("shows"), group("periods", value("period", periodChoices...)), group("repeats"), leaf("stats", slices.Concat(output, filters)...),
				leaf("add", add...),
				withOperands("rm", remove...), withOperands("remove", remove...),
				withOperands("play", slices.Concat([]completionOption{value("search"), value("web-base")}, flags("dry-run"), browser)...),
				leaf("pick", slices.Concat(picker, flags("no-play"), browser, []completionOption{value("web-base")})...),
				withOperands("bump", reorder...), withOperands("move", reorder...), leaf("dedupe", reorder...),
			}},
		}},
		{name: "local", children: []completionCommand{
			leaf("pick", slices.Concat(picker, flags("from-start"))...),
			withOperands("play", flags("from-start", "dry-run")...), leaf("pause"), leaf("resume"), leaf("stop"), leaf("status", output...),
		}},
		{name: "har", children: []completionCommand{harReport("summarize"), harReport("graphql"), harReport("hosts"), harReport("statuses", "by-host", "by-method"), harReport("stats"), harReport("compare"), harReport("measures"), harReport("timeline"), leaf("redact")}},
	}}
	// Reuse canonical flag scopes, including browser values and trailing flags.
	paths := make(map[string]completionCommand, len(playbackShortcuts)+3)
	for _, group := range tree.children {
		switch group.name {
		case "web", "local", "queue":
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
	fields := make([]string, len(episodeFieldFlags))
	for i, name := range episodeFieldFlags {
		fields[i] = "--" + name
	}
	rules := []exclusion{{"--episode-json", fields}}
	for _, flag := range fields {
		rules = append(rules, exclusion{flag, []string{"--episode-json"}})
	}
	return append(rules, []exclusion{
		{"--local", []string{"--browser", "--browser-app", "--url-contains", "--web-base"}},
		{"--browser", []string{"--local"}},
		{"--browser-app", []string{"--local"}},
		{"--url-contains", []string{"--local"}},
		{"--web-base", []string{"--local"}},
		{"--quick", []string{"--full"}},
		{"--full", []string{"--quick"}},
		{"--unplayed", []string{"--in-progress", "--raw"}},
		{"--in-progress", []string{"--unplayed", "--raw"}},
		{"--watch", []string{"--interactive", "--json", "--plain"}},
		{"--interactive", []string{"--watch", "--json", "--plain"}},
		{"--header", []string{"--jsonl", "--json", "--raw", "--count"}},
		{"--jsonl", []string{"--header", "--json", "--plain", "--raw", "--count"}},
		{"--columns", []string{"--json", "--raw", "--count"}},
		{"--json", []string{"--jsonl", "--header", "--columns", "--plain", "--raw", "--count", "--watch", "--interactive"}},
		{"--plain", []string{"--jsonl", "--json", "--raw", "--count", "--watch", "--interactive"}},
		{"--raw", []string{"--jsonl", "--header", "--columns", "--json", "--plain", "--count", "--offset", "--show-id", "--unplayed", "--in-progress", "--since", "--before", "--publication", "--occurrence", "--audio"}},
		{"--count", []string{"--jsonl", "--header", "--columns", "--json", "--plain", "--raw"}},
		{"--offset", []string{"--raw"}},
		{"--show-id", []string{"--raw"}},
		{"--since", []string{"--raw"}}, {"--before", []string{"--raw"}}, {"--publication", []string{"--raw"}}, {"--occurrence", []string{"--raw"}}, {"--audio", []string{"--raw"}},
	}...)
}

// Both array-based shells use the same resolver. The small adapters below
// handle their different word indexing and candidate-registration APIs.
func renderArrayCompletion(tree completionCommand, header, emit, adapter string) string {
	var b, choices strings.Builder
	b.Grow(18 << 10)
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
	walkCompletion(tree, "", func(node completionCommand, path string) {
		children, options, valueOptions := node.completionTokens()
		fmt.Fprintf(&b, "      %s) children=(%s); option_names=(%s); value_options=(%s); values=(%s); after_arguments=%d ;;\n", completionQuote(path), completionWords(children, completionQuote), completionWords(options, completionQuote), completionWords(valueOptions, completionQuote), completionWords(node.values, completionQuote), completionBool(node.flagsAfterArguments))
		for _, option := range node.options {
			if len(option.values) > 0 {
				fmt.Fprintf(&choices, "      %s) choices=(%s) ;;\n", completionQuote(path+"|--"+option.name), completionWords(option.values, completionQuote))
			}
		}
	})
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
  if [[ $positional -eq 1 && ( "$command_path" == 'har '* || "$command_path" == 'queue compare' || "$command_path" == 'queue inspect' ) ]]; then excluded+=(--stdin); fi
  if [[ "$command_path" == 'auth import-browser' ]]; then
    [[ "$import_browser" =~ ^[[:space:]]*[sS][aA][fF][aA][rR][iI][[:space:]]*$ ]] && excluded+=(--profile)
    [[ "$import_profile" == *[![:space:]]* ]] && excluded+=(safari)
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
	b.Grow(18<<10 + len(descriptions))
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
	walkCompletion(tree, "", func(node completionCommand, path string) {
		children, options, valueOptions := node.completionTokens()
		fmt.Fprintf(&b, "            case %s\n                set children %s\n                set option_names %s\n                set value_options %s\n                set values %s\n                set after_arguments %d\n", completionFishQuote(path), completionWords(children, completionFishQuote), completionWords(options, completionFishQuote), completionWords(valueOptions, completionFishQuote), completionWords(node.values, completionFishQuote), completionBool(node.flagsAfterArguments))
		for _, option := range node.options {
			if len(option.values) > 0 {
				fmt.Fprintf(&choices, "            case %s\n                set choices %s\n", completionFishQuote(path+"|--"+option.name), completionWords(option.values, completionFishQuote))
			}
		}
	})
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
    if test $positional -eq 1; and string match -qr -- '^(har |queue (compare|inspect)$)' "$command_path"
        set -a excluded --stdin
    end
    if test "$command_path" = 'auth import-browser'
        string match -qri -- '^[[:space:]]*safari[[:space:]]*$' "$import_browser"; and set -a excluded --profile
        string match -qr -- '[^[:space:]]' "$import_profile"; and set -a excluded safari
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
    set -l pattern (string escape --style=regex -- "$cur")
    set -l context "$command_path"
    test -n "$pending"; and set context "$command_path|$pending"
    for candidate in $choices
        if string match -qr -- "^$pattern" "$candidate"
            contains -- "$candidate" $excluded; and continue
            set -l description ''
            switch "$context|$candidate"
`)
	b.WriteString(descriptions)
	b.WriteString(`            end
            if test -n "$description"
                printf '%s\t%s\n' "$prefix$candidate" "$description"
            else
                printf '%s\n' "$prefix$candidate"
            end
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
