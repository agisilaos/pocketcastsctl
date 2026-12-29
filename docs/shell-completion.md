# Shell completion

> [v0.6.0 guide](https://github.com/agisilaos/pocketcastsctl/blob/v0.6.0/docs/shell-completion.md) · Upgrading from [v0.5.0](../README.md#upgrading-from-v050), [v0.4.0](../README.md#upgrading-from-v040), [v0.3.0](../README.md#upgrading-from-v030) or [v0.2.0](../README.md#upgrading-from-v020)

Generate a script with `pocketcastsctl completion bash`, `zsh`, or `fish`.
Completions suggest flags for the current command, browser names where
supported, and diagnostic codes for `doctor explain`. Type `pocketcastsctl help `
and press Tab for help topics. Keep going after `help queue api ` to see the
operations for that group. Help completion stops at the last topic word.
Use the command itself to complete flags.

For offline searches, type `pocketcastsctl help --` and press Tab to see
the output modes. After `help --list `, complete a command name or start
typing a flag like `--brow` to search across commands. Completion offers
the first term. Add more terms by hand to narrow the results.
After `help --examples ` or `help --json-examples `, Tab offers only commands and flags used in the
examples. Try `help --examples --dr` for preview commands.

After `help --values ` or `help --json-values `, Tab suggests covered flags
and their literal choices. Try `help --values --occ`. For the config report,
complete `config sources --setting ` to select one setting by name.

After `help --layout ` or `help --json-layout `, Tab suggests command words,
formats, field names and layout options. Type `queue --columns ` and press
Tab for a first column name. Continue without spaces after each comma.
For example, Tab expands `queue --plain --columns title,uu` to
`queue --plain --columns title,uuid`. It also works with
`--columns=title,uu`. Already selected names disappear. If Tab offers
nothing, check for a duplicate, empty or unknown name before the comma.

After `help --fields ` or `help --json-fields `, Tab suggests covered command words, field names and
report modes. Try `help --fields token_sec` to find the expiry countdown.

Zsh and Fish show descriptions beside commands, help topics, diagnostic codes,
flags and column names. Compare `queue --columns ` with `queue ls --columns `
to see which title comes from the Web Player. Press Tab twice in Zsh if
the first press only completes the common prefix. A single match can be
inserted without showing its description. To compare what `--force` changes
in `config init` and `queue api rm`, run `pocketcastsctl help --flags --force`
in any shell. Descriptions are stored in the generated script.

For HAR reports, try `har hosts --status ` to compare response ranges
with `unknown`. Switch to `har hosts --columns ` to see what the
`unknown` count measures. `--method ` offers common methods with
descriptions. You can also type an exact status such as `429`.

To turn off a switch, type `pocketcastsctl now --watch=f` and press Tab.
An explicit `=` offers boolean values for switches. With `doctor --full`
already set, `--quick=` offers only `false`. A space starts the next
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

Try pressing Tab after `pocketcastsctl queue api rm <episode-uuid> --d` (replace
`<episode-uuid>` with a UUID), `pocketcastsctl config show --sa`, or
`pocketcastsctl web login --browser c`.

After `pocketcastsctl doctor --quick --f`, Tab should offer `--fix` and omit
`--full`. Completion also hides incompatible `now` modes and picker filters.

To check the two input forms for `queue api add`, type
`pocketcastsctl queue api add --uuid= --` and press Tab. The shell
should omit `--episode-json`. With `--episode-json` supplied, it should
omit the individual episode fields. Press Ctrl-C to discard the line.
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
uses the browser and `pc play --local 3` uses local audio.

[All guides](../README.md#docs) · [Quick start](../README.md#quick-start)
