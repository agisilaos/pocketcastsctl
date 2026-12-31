# Shell completion

> [v0.7.0 guide](https://github.com/agisilaos/pocketcastsctl/blob/v0.7.0/docs/shell-completion.md) · Upgrading from [v0.6.0](../README.md#upgrading-from-v060), [v0.5.0](../README.md#upgrading-from-v050), [v0.4.0](../README.md#upgrading-from-v040), [v0.3.0](../README.md#upgrading-from-v030) or [v0.2.0](../README.md#upgrading-from-v020)

Choose [Zsh](#zsh), [Bash](#bash) or [Fish](#fish) to install completions.
Load them before the [optional pc shortcut](#optional-pc-alias).
After upgrading, [refresh the installed script](#update-an-installed-completion-safely).

Generate a script with `pocketcastsctl completion bash`, `zsh`, or `fish`.
Completions suggest flags for the current command, browser names where
supported, and diagnostic codes for `doctor explain`. Type `pocketcastsctl help `
and press Tab for help topics. Keep going after `help queue ` to see the
operations for that group. Help completion stops at the last topic word.
Use the command itself to complete flags.

For offline searches, type `pocketcastsctl help --` and press Tab to see
the output modes. After `help --list `, complete a command name or start
typing a flag like `--brow` to search across commands. Completion offers
the first term. Add more terms by hand to narrow the results.
For `help --list`, `help --plain` and `help --json`, complete `plan.`
for [command guidance](automation.md#check-what-a-command-can-do) by
topic or `cmd.` for one exact command.
After `help --flags ` or `help --json-flags `, complete `cmd.` to check
one command’s [flag conflicts](automation.md#find-a-working-example).
For example, try `help --flags cmd.queue.shows --jsonl`.

After `help --examples ` or `help --json-examples `, Tab offers commands,
flags and exact selectors from the examples. Try `help --examples --dr` for
preview commands, `cmd.queue.` for queue subcommands or `column.` for
explicitly selected columns. Regenerate installed scripts to see new terms.

Zsh and Fish show command summaries beside `cmd.` and explain
`column.` choices in example searches. In `help --fields ` and
`help --json-fields `, `key.` hints name the reports containing each
field. Type `guard.` for [jq checks](automation.md#check-report-shapes-with-jq)
in field or layout searches. Only field searches offer `guard.required`
and `guard.optional`.

After `help --fixture ` or `help --invalid-fixtures `, complete `cmd.`
to [generate synthetic reports](automation.md#generate-synthetic-reports).
Use `key.` to narrow a JSON Lines row to selected columns.

Use `help --jq-pick ` or `help --jq-mask ` to
[keep nested fields or mask their values](automation.md#keep-nested-fields-or-mask-their-values).
Complete `cmd.now` with `--offline` for the local-only report.

Use `help --jq-rows ` or `help --sqlite ` for
[flat records](automation.md#turn-reports-into-rows-with-jq-or-sqlite).
Complete `cmd.` for a report or `key.` for a JSON Lines column.

After `help --jq-diff ` or `help --jq-profile `, complete `cmd.` to
[compare reports](automation.md#compare-reports-without-printing-values)
or [count missing keys](automation.md#count-types-and-missing-keys-across-a-stream).

After `help --python-errors `, `help --js-errors `, `help --schema `, `help --jq-errors `, `help --python `,
`help --typescript `, `help --swift ` or `help --go `, complete `cmd.` to
[validate a whole report](automation.md#validate-a-whole-report),
[mask a copy in Python or JavaScript](automation.md#mask-a-copy-in-python-or-javascript),
[decode Swift and Go reports](automation.md#decode-reports-in-swift-and-go)
or [generate types](automation.md#generate-python-and-typescript-types).
Suggestions cover all reports. Only queue listings and show groups
accept `--jsonl` and `key.` column selections.

After `help --layout ` or `help --json-layout `, Tab suggests command words,
formats, field names and layout options. Complete `cmd.` for exact commands,
`key.` for exact labels or `--json` to find jq filters. In Zsh and Fish, each
`key.` suggestion explains the label. For example, `key.id` can refer to
a Doctor check or a displayed episode ID. Add `cmd.queue` to the search
to narrow it to episodes. Regenerate your script to get these hints.

Type `queue --columns ` and press
Tab for a first column name. Continue without spaces after each comma.
For example, Tab expands `queue --plain --columns title,uu` to
`queue --plain --columns title,uuid`. It also works with
`--columns=title,uu`. Already selected names disappear. If Tab offers
nothing, check for a duplicate, empty or unknown name before the comma.

After `help --fields ` or `help --json-fields `, Tab suggests covered command words, field names and
report modes. In Zsh and Fish, field suggestions show jq paths and JSON
types. Complete `cmd.` for report scopes, `key.` for exact field names,
`value.` for documented values, `type.` for JSON field types, `jq.` for
recipe categories or `sample.` for example result types.
Use `value.all` for the full list of values,
including values with shell metacharacters omitted from suggestions.
A trailing `?` means the key may be absent. For example, completing
`token_sec` shows `.token_seconds_remaining (number?)`. Shared names
can have several paths or types. Add a command name to the search to
see which report each path belongs to. The shell inserts only the name.

In Zsh and Fish, type `pocketcastsctl help --fields sample.n` and press
Tab to compare filters that emit no row (`sample.none`), an explicit
null (`sample.null`) or a number (`sample.number`). The menu also
explains `type.` input fields, `jq.` operations, `value.` meanings and
report flags. Shared values such as `value.empty` depend on the report.
Use `pocketcastsctl help --fields value.empty` to read each definition.
After `help --list`, `help --plain` or `help --json`, complete `plan.`
to compare task groups. Bash offers the same words without descriptions.

Zsh and Fish show descriptions beside commands, help topics, diagnostic codes,
flags and column names. Press Tab twice in Zsh if
the first press only completes the common prefix. A single match can be
inserted without showing its description. To compare what `--force` changes
in `auth login` and `queue rm`, run `pocketcastsctl help --flags --force`
in any shell. Descriptions are stored in the generated script.

To turn off a switch, type `pocketcastsctl now --watch=f` and press Tab.
An explicit `=` offers boolean values for switches. A space starts the next
argument, so keep the value attached as in `--watch=false`.

For `auth import-browser`, selecting Safari hides `--profile`. Supplying a
nonempty profile limits browser suggestions to Chrome and Dia. Changing
the browser or clearing the profile with `--profile=` updates suggestions.

After upgrading, regenerate the script and reload your shell to pick up
the updated choices and descriptions.

**For automated setup**, write the script to a temporary file. Check that
`alias` or `completion` exited 0 before loading it or replacing a working
file. The interactive examples below use direct redirection, `eval` or
`| source`, which can overwrite a working script or hide a failure.
In v0.5.0, both commands report failed or short writes on stderr and exit 1.
In v0.4.0, they can exit 0 with a partial script.

## Update an installed completion safely

This Bash function checks the generated script with the target shell before
replacing the file. It uses a temporary file in the same directory. Run it
with `bash`, `zsh` or `fish`, then reload the shell as described below.

```bash
install_pocketcasts_completion() (
  case "$1" in
    bash) dest="$HOME/.local/share/pocketcastsctl/completion.bash" ;;
    zsh)  dest="$HOME/.zsh/completions/_pocketcastsctl" ;;
    fish) dest="$HOME/.config/fish/completions/pocketcastsctl.fish" ;;
    *) exit 2 ;;
  esac
  mkdir -p "$(dirname "$dest")" || exit 1
  test ! -d "$dest" || exit 1
  tmp=$(mktemp "$dest.XXXXXX") || exit 1
  trap 'rm -f "$tmp"' EXIT
  pocketcastsctl completion "$1" >"$tmp" &&
    test -s "$tmp" &&
    "$1" -n "$tmp" &&
    mv -f "$tmp" "$dest"
)
install_pocketcasts_completion bash
```

## Bash

This also works in the macOS system Bash.

```bash
mkdir -p ~/.local/share/pocketcastsctl
pocketcastsctl completion bash > ~/.local/share/pocketcastsctl/completion.bash
source ~/.local/share/pocketcastsctl/completion.bash
```

Add the source line to `~/.bash_profile` for login shells or `~/.bashrc` for
non-login interactive shells.

## Zsh

```zsh
mkdir -p ~/.zsh/completions
pocketcastsctl completion zsh > ~/.zsh/completions/_pocketcastsctl
fpath=(~/.zsh/completions $fpath)
autoload -Uz compinit && compinit
```

Add the `fpath` line to `~/.zshrc` before `compinit`. If your configuration
already runs `compinit`, keep that invocation.

## Fish

The generated file loads automatically in new shells.

```fish
mkdir -p ~/.config/fish/completions
pocketcastsctl completion fish > ~/.config/fish/completions/pocketcastsctl.fish
```

## Verify completion

Try pressing Tab after `pocketcastsctl queue rm <episode-uuid> --d` (replace
`<episode-uuid>` with a UUID), `pocketcastsctl config show --sa`, or
`pocketcastsctl web login --browser c`.

After `pocketcastsctl doctor --quick --j`, Tab should offer `--json`.
Completion also hides incompatible `now` modes and picker filters.

Type `pocketcastsctl queue add --ep` and press Tab to complete `--episode-json`. Press Ctrl-C to discard the line.
These checks require no sign-in.

## Optional pc alias

After loading completions, check for an existing command with `type pc`.
Run the line for your shell. Add the same line to
your shell startup file to keep it across sessions.

| Shell | Command |
| --- | --- |
| Zsh | `eval "$(pocketcastsctl alias zsh)"` |
| Bash | `eval "$(pocketcastsctl alias bash)"` |
| Fish | `pocketcastsctl alias fish \| source` |

The generated shell function leaves an existing `pc` command alone. Check
`type pc` before using it. It forwards arguments unchanged, so `pc play 3`
uses local audio and `pc web play 3` uses the browser.

[All guides](../README.md#docs) · [Quick start](../README.md#quick-start)
