package main

import (
	"fmt"
	"os"
)

// These are shell-local definitions. Check for collisions in the user's
// shell, where aliases and functions are visible, before defining pc.
func runAlias(args []string) int {
	if len(args) == 0 || isHelpArg(args[0]) {
		printAliasHelp()
		return 0
	}
	if len(args) == 1 {
		switch args[0] {
		case "bash":
			fmt.Println(`if ! alias pc >/dev/null 2>&1 && ! command -v pc >/dev/null 2>&1; then
  function pc { command pocketcastsctl "$@"; }
  if declare -F _pocketcastsctl_completions >/dev/null; then
    complete -F _pocketcastsctl_completions pc
  fi
fi`)
			return 0
		case "zsh":
			fmt.Println(`if ! alias 'pc' >/dev/null 2>&1 && ! command -v 'pc' >/dev/null 2>&1; then
  function 'pc' { command 'pocketcastsctl' "$@"; }
  if (( $+functions[compdef] )) && (( $+parameters[_comps] )) && (( ${+_comps[pocketcastsctl]} )); then
    compdef 'pc=pocketcastsctl'
  fi
fi`)
			return 0
		case "fish":
			fmt.Println(`if not type -q pc
    function pc --wraps pocketcastsctl
        command pocketcastsctl $argv
    end
end`)
			return 0
		}
	}
	fmt.Fprintln(os.Stderr, "usage: "+usageText["alias"])
	return 2
}

func printAliasHelp() {
	printUsage("alias")
	fmt.Println(`
Print an optional pc shortcut for the current shell. Existing pc commands
are left alone. Load completions first, then run one of these commands:

  Bash   eval "$(pocketcastsctl alias bash)"
  Zsh    eval "$(pocketcastsctl alias zsh)"
  Fish   pocketcastsctl alias fish | source

pc passes arguments unchanged. Try pc help play.`)
}
