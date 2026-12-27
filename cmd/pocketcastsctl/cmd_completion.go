package main

import (
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"

	"pocketcastsctl/internal/browsercontrol"
)

func (cli invocation) runCompletion(args []string) int {
	if len(args) == 0 || isHelpArg(args[0]) {
		cli.printCompletionHelp()
		return 0
	}
	if len(args) != 1 {
		fmt.Fprintln(cli.stderr, "usage: pocketcastsctl completion <bash|zsh|fish>")
		return 2
	}
	shell := strings.ToLower(strings.TrimSpace(args[0]))
	script, ok := cli.completionScripts()[shell]
	if !ok {
		fmt.Fprintf(cli.stderr, "unknown shell: %s (supported: bash, zsh, fish)\n", shell)
		return 2
	}
	_, err := fmt.Fprint(cli.checkedStdout(), script)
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

func (cli invocation) completionTree() completionCommand {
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
	combine := func(groups ...[]completionOption) []completionOption {
		var options []completionOption
		for _, group := range groups {
			options = append(options, group...)
		}
		return options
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
	var doctorCodes []string
	for code := range cli.doctorCodeCatalog("") {
		doctorCodes = append(doctorCodes, code)
	}
	sort.Strings(doctorCodes)
	listing := append(flags("json", "raw", "plain"), value("search"), value("limit"))
	tree := completionCommand{children: []completionCommand{
		{name: "alias", values: []string{"bash", "zsh", "fish"}},
		{name: "help"}, {name: "version"},
		{name: "completion", values: []string{"bash", "zsh", "fish"}},
		leaf("continue", combine(flags("local", "dry-run"), browser, []completionOption{value("web-base")})...),
		leaf("now", append(flags("json", "plain", "watch", "interactive", "verify-auth"), value("interval"), value("max-updates"))...),
		{name: "doctor", options: flags("json", "plain", "quick", "full", "fix", "apply"), children: []completionCommand{
			{name: "explain", options: flags("json"), flagsAfterArguments: true, values: doctorCodes},
		}},
		{name: "setup", options: onboarding, children: setupCommands},
		{name: "start", options: onboarding, children: setupCommands},
		{name: "config", children: []completionCommand{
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
			leaf("status", combine(browser, flags("details", "json", "plain"))...),
		}},
		{name: "queue", options: listing, children: []completionCommand{
			leaf("ls", combine(flags("json", "plain"), []completionOption{value("search"), value("limit")}, browser)...),
			{name: "api", children: []completionCommand{
				leaf("ls", listing...),
				leaf("add", value("episode-json"), value("uuid"), value("podcast"), value("title"), value("published"), value("url"), completionOption{name: "raw"}),
				withOperands("rm", flags("dry-run", "force", "no-input", "raw")...), withOperands("remove", flags("dry-run", "force", "no-input", "raw")...),
				withOperands("play", combine([]completionOption{value("search"), value("web-base")}, flags("dry-run"), browser)...),
				leaf("pick", combine(picker, flags("no-play"), browser, []completionOption{value("web-base")})...),
				withOperands("bump", reorder...), withOperands("move", reorder...), leaf("dedupe", reorder...),
			}},
		}},
		{name: "local", children: []completionCommand{
			leaf("pick", combine(picker, flags("from-start"))...),
			withOperands("play", flags("from-start", "dry-run")...), leaf("pause"), leaf("resume"), leaf("stop"), leaf("status", output...),
		}},
		{name: "har", children: []completionCommand{withOperands("summarize", value("host"), completionOption{name: "json"}), withOperands("graphql", value("host"), completionOption{name: "json"}), leaf("redact")}},
	}}
	// Reuse canonical flag scopes, including browser values and trailing flags.
	paths := map[string]completionCommand{}
	walkCompletion(tree, "", func(node completionCommand, path string) { paths[path] = node })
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
		childPath := strings.TrimSpace(path + " " + child.name)
		walkCompletion(child, childPath, visit)
	}
}

func (node completionCommand) completionTokens() (children, options, valueOptions []string) {
	for _, child := range node.children {
		children = append(children, child.name)
	}
	for _, option := range node.options {
		options = append(options, "--"+option.name)
		if option.takesValue {
			valueOptions = append(valueOptions, "--"+option.name)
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
	return "'" + strings.NewReplacer("\\", "\\\\", "'", "\\'").Replace(value) + "'"
}

func completionWords(words []string, quote func(string) string) string {
	quoted := make([]string, len(words))
	for i, word := range words {
		quoted[i] = quote(word)
	}
	return strings.Join(quoted, " ")
}

// Local status accepts both formats with JSON taking precedence. Only
// parsed options activate a conflict, never a free-form option value.
var completionExclusions = []struct {
	option string
	hides  []string
}{
	{"--local", []string{"--browser", "--browser-app", "--url-contains", "--web-base"}},
	{"--browser", []string{"--local"}},
	{"--browser-app", []string{"--local"}},
	{"--url-contains", []string{"--local"}},
	{"--web-base", []string{"--local"}},
	{"--quick", []string{"--full"}},
	{"--full", []string{"--quick"}},
	{"--unplayed", []string{"--in-progress"}},
	{"--in-progress", []string{"--unplayed"}},
	{"--watch", []string{"--interactive", "--json", "--plain"}},
	{"--interactive", []string{"--watch", "--json", "--plain"}},
	{"--json", []string{"--plain", "--raw", "--watch", "--interactive"}},
	{"--plain", []string{"--json", "--raw", "--watch", "--interactive"}},
	{"--raw", []string{"--json", "--plain"}},
}

// Both array-based shells use the same resolver. The small adapters below
// handle their different word indexing and candidate-registration APIs.
func renderArrayCompletion(tree completionCommand) string {
	var b strings.Builder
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
  local active=' '
  local -a children option_names value_options values choices excluded
  for word in "$@" ''; do
    children=() option_names=() value_options=() values=()
    case "$command_path" in
`)
	walkCompletion(tree, "", func(node completionCommand, path string) {
		children, options, valueOptions := node.completionTokens()
		fmt.Fprintf(&b, "      %s) children=(%s); option_names=(%s); value_options=(%s); values=(%s); after_arguments=%d ;;\n", completionQuote(path), completionWords(children, completionQuote), completionWords(options, completionQuote), completionWords(valueOptions, completionQuote), completionWords(node.values, completionQuote), completionBool(node.flagsAfterArguments))
	})
	b.WriteString(`      *) return ;;
    esac
    # Process one final iteration to load the current path's metadata.
    if [[ $# -eq 0 ]]; then break; fi
    shift
    if [[ -n "$pending" ]]; then pending=''; continue; fi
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
        [[ "$word" == *=* ]] || pending="$option"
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
  if [[ "$command_path" == 'local status' || "$command_path" == 'status --local' ]]; then active=' '; fi
`)
	for _, rule := range completionExclusions {
		fmt.Fprintf(&b, "  if [[ \"$active\" == *' %s '* ]]; then excluded+=(%s); fi\n", rule.option, completionWords(rule.hides, completionQuote))
	}
	b.WriteString(`  choices=("${children[@]}" "${option_names[@]}" "${values[@]}")
  if [[ -n "$pending" ]]; then
    _pocketcastsctl_has_word "$pending" "${excluded[@]}" && return 0
    choices=()
    case "$command_path|$pending" in
`)
	walkCompletion(tree, "", func(node completionCommand, path string) {
		for _, option := range node.options {
			if option.takesValue {
				fmt.Fprintf(&b, "      %s) choices=(%s) ;;\n", completionQuote(path+"|--"+option.name), completionWords(option.values, completionQuote))
			}
		}
	})
	b.WriteString(`    esac
  elif [[ $end_options -eq 1 ]]; then
    choices=("${values[@]}")
  elif [[ $positional -eq 1 ]]; then
    choices=("${option_names[@]}")
  elif [[ $flags_started -eq 1 ]]; then
    choices=("${option_names[@]}" "${values[@]}")
  fi
  for candidate in "${choices[@]}"; do
    _pocketcastsctl_has_word "$candidate" "${excluded[@]}" && continue
    [[ "$candidate" == "$cur"* ]] && printf '%s\n' "$prefix$candidate"
  done
  return 0
}
`)
	return b.String()
}

func renderFishCompletion(tree completionCommand) string {
	var b strings.Builder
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
    set -l remaining (count $tokens)
    for word in $tokens ''
        set children
        set option_names
        set value_options
        set values
        switch $command_path
`)
	walkCompletion(tree, "", func(node completionCommand, path string) {
		children, options, valueOptions := node.completionTokens()
		fmt.Fprintf(&b, "            case %s\n                set children %s\n                set option_names %s\n                set value_options %s\n                set values %s\n                set after_arguments %d\n", completionFishQuote(path), completionWords(children, completionFishQuote), completionWords(options, completionFishQuote), completionWords(valueOptions, completionFishQuote), completionWords(node.values, completionFishQuote), completionBool(node.flagsAfterArguments))
	})
	b.WriteString(`            case '*'
                return
        end
        if test $remaining -eq 0
            break
        end
        set remaining (math $remaining - 1)
        if test -n "$pending"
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
                end
            else if string match -qr -- '=(0|false|False|FALSE|f|F)$' "$word"
                if contains -- "$option" $active
                    set active (string match -v -- "$option" $active)
                end
                continue
            end
            set -a active "$option"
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
    if contains -- "$command_path" 'local status' 'status --local'
        set active
    end
`)
	for _, rule := range completionExclusions {
		fmt.Fprintf(&b, "    contains -- %s $active; and set -a excluded %s\n", completionFishQuote(rule.option), completionWords(rule.hides, completionFishQuote))
	}
	b.WriteString(`    set -l choices $children $option_names $values
    if test -n "$pending"
        contains -- "$pending" $excluded; and return
        set choices
        switch "$command_path|$pending"
`)
	walkCompletion(tree, "", func(node completionCommand, path string) {
		for _, option := range node.options {
			if option.takesValue {
				fmt.Fprintf(&b, "            case %s\n                set choices %s\n", completionFishQuote(path+"|--"+option.name), completionWords(option.values, completionFishQuote))
			}
		}
	})
	b.WriteString(`        end
    else if test $end_options -eq 1
        set choices $values
    else if test $positional -eq 1
        set choices $option_names
    else if test $flags_started -eq 1
        set choices $option_names $values
    end
    set -l pattern (string escape --style=regex -- "$cur")
    for candidate in $choices
        contains -- "$candidate" $excluded; and continue
        if string match -qr -- "^$pattern" "$candidate"
            printf '%s\n' "$prefix$candidate"
        end
    end
end
complete -c pocketcastsctl -f -a '(__pocketcastsctl_candidates)'
`)
	return b.String()
}

func (cli invocation) completionScripts() map[string]string {
	tree := cli.completionTree()
	resolver := renderArrayCompletion(tree)
	return map[string]string{
		"bash": "#!/usr/bin/env bash\n" + resolver + `_pocketcastsctl_completions() {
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
    COMPREPLY+=("$candidate")
  done < <(
    set +u
    _pocketcastsctl_candidates "$cur" "${prior[@]}"
  )
}
complete -F _pocketcastsctl_completions pocketcastsctl
`,
		"zsh": "#compdef pocketcastsctl\n" + resolver + `_pocketcastsctl_completions() {
  local output unquoted cur="${(Q)words[CURRENT]}"
  local -a candidates prior
  if (( CURRENT > 2 )); then prior=("${(@Q)words[2,CURRENT-1]}"); fi
  # (Q) preserves incomplete quotes. Match the prefix inside them as well.
  if [[ "$cur" == "${words[CURRENT]}" ]]; then
    _pocketcastsctl_unquote "$cur"
    cur="$unquoted"
  fi
  output="$(_pocketcastsctl_candidates "$cur" "${prior[@]}")"
  [[ -n "$output" ]] || return 0
  candidates=("${(@f)output}")
  compadd -a candidates
}
_pocketcastsctl_completions "$@"
`,
		"fish": renderFishCompletion(tree),
	}
}
