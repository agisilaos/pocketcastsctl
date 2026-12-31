# pocketcastsctl

Browse your Pocket Casts queue, continue listening where you left off, and control playback on your Mac or in the Web Player.

Sign in to the CLI to read Up Next. To play episodes in the Web Player, sign in there separately.

[Install](#install) · [Quick start](#quick-start) · [Continue listening](#continue-listening) · [Commands](#everyday-commands) · [Upgrading](#upgrading-from-v060) · [Docs](#docs)

These examples use [v0.7.0](https://github.com/agisilaos/pocketcastsctl/tree/v0.7.0#readme). Earlier guides are available for [v0.6.0](https://github.com/agisilaos/pocketcastsctl/tree/v0.6.0#readme), [v0.5.0](https://github.com/agisilaos/pocketcastsctl/tree/v0.5.0#readme), [v0.4.0](https://github.com/agisilaos/pocketcastsctl/tree/v0.4.0#readme), [v0.3.0](https://github.com/agisilaos/pocketcastsctl/tree/v0.3.0#readme) and [v0.2.0](https://github.com/agisilaos/pocketcastsctl/tree/v0.2.0#readme).

> [!WARNING]
> Upgrading from v0.6.0? `pc play` now plays on this Mac. [Update browser and queue scripts before upgrading](#upgrading-from-v060).
>
> Automating v0.5.0? [Check exit codes and queue removal arguments](#upgrading-from-v050).
>
> Automating v0.4.0? [Check the new exit codes before upgrading](#upgrading-from-v040).
>
> Using `POCKETCASTS_CONFIG` with v0.3.0? [Read the upgrade instructions](#upgrading-from-v030) first.
> The old CLI can delete a file named `state.json` when you run `now`, `stop`, `resume` or a local playback command, including shortcuts with `--local`.

## Install

### Homebrew

Homebrew installs the published release. Follow the [v0.7.0 quick start](https://github.com/agisilaos/pocketcastsctl/tree/v0.7.0#quick-start) for that version.

```sh
brew install \
  agisilaos/tap/pocketcastsctl &&
  pocketcastsctl version
```

You can also download a macOS binary from [GitHub Releases](https://github.com/agisilaos/pocketcastsctl/releases).

<a name="build-from-source"></a>

<details>
<summary>Build from source with Go 1.27.5</summary>

The commands below install the current `main` branch. To build v0.7.0 instead, add `--branch v0.7.0` after `git clone`.

```bash
git clone https://github.com/agisilaos/pocketcastsctl.git &&
  cd ./pocketcastsctl &&
  go install ./cmd/pocketcastsctl
```

Add the directory printed by `go env GOBIN` to your `PATH`. If it’s empty, use `$(go env GOPATH)/bin`. Run `command -v pocketcastsctl` to check the path.

</details>

### Optional pc alias

In Zsh, load [completions](docs/shell-completion.md#zsh) first if you use them. Check for an existing command with `type pc`. If the name is free, load the generated function for this session.

```zsh
eval "$(pocketcastsctl alias zsh)"
type pc
```

Once you confirm that `pc` points to pocketcastsctl, run `pc setup` to sign in. Already signed in? Run `pc queue`. See [Bash, Fish and persistent setup](docs/shell-completion.md#optional-pc-alias).

## Usage

### Quick start

On first use, sign in with your Pocket Casts email and password or [import a signed-in session](docs/authentication.md#sign-in) from Chrome, Dia or Safari. The CLI saves session tokens in macOS Keychain. Importing leaves your Web Player browser setting unchanged. If you already signed in to the CLI, skip to the queue.

```sh
pocketcastsctl setup
```

You can leave the Web Player closed for Up Next and local playback. For scripts, [check the API session](docs/automation.md#check-setup) without prompting.

List Up Next without starting playback.

```sh
pocketcastsctl queue
```

<a name="podcast-names-in-the-terminal"></a>

You'll see a numbered list of episodes. In a terminal, [podcast names](docs/queue.md#podcast-names-in-the-terminal) and publication dates appear below each title. Use `pc queue --json` for full episode IDs. If the queue is empty, add an episode in Pocket Casts and try again. If sign-in fails, run `pocketcastsctl doctor` to check the API and browser separately.

### Start listening

Playback defaults to this Mac. Preview a queue position first, then start audio.

```sh
pocketcastsctl play 1 --dry-run
pocketcastsctl play 1
```

For browser playback, sign into the Web Player separately.

```sh
pocketcastsctl web login
pocketcastsctl web play 1 --dry-run
pocketcastsctl web play 1
```

### Continue listening

Use `resume` to unpause the current player. Use [continue](docs/playback.md#continue-listening) to find unfinished episodes in Up Next. Local seeking requires `mpv`.

```sh
pocketcastsctl continue --dry-run
pocketcastsctl continue
pocketcastsctl web continue
```

### Everyday commands

| Task | This Mac | Web Player |
| --- | --- | --- |
| Play a queue entry | `pc play 3` | `pc web play 3` |
| Choose by title | `pc play --search Design` | `pc web play --search Design` |
| Find unfinished episodes | `pc continue` | `pc web continue` |
| Pause | `pc pause` | `pc web pause` |
| Resume | `pc resume` | `pc web resume` |
| Check status | `pc now --offline` | `pc web status` |
| Stop | `pc stop` | Use the browser |

[Set up the optional pc alias](#optional-pc-alias) or replace `pc` with `pocketcastsctl`.

<a name="now-playing-cockpit"></a>

### Now playing

Run `pocketcastsctl now` for one update. [Watch mode](docs/playback.md#watch-intervals-and-retries) checks for session changes between updates. Press Ctrl-C to stop watching.

```sh
pocketcastsctl now --watch
```

Watch refreshes every five seconds. Press Ctrl-C to stop.

<a name="select-an-episode"></a>
<a name="queue-api-best-effort"></a>

### Find an episode

[Search Up Next](docs/queue.md#browse-the-queue) and preview a title match without playing it.

```sh
pocketcastsctl queue --search "Design"
pocketcastsctl queue shows --top 5
pocketcastsctl queue --in-progress --jsonl --columns position,title,uuid
pocketcastsctl play "Design Engineering" --dry-run
```

To play that episode on your Mac, run the following command.

```sh
pocketcastsctl play "Design Engineering"
```

Filtered results keep their original queue numbers. Use `index:7` for position 7 or [select by title or ID](docs/queue.md#select-an-episode-by-title-or-id). To [choose interactively](docs/queue.md#choose-an-episode-interactively), use `pc play` or `pc web play`.

<a name="up-next-read-retries"></a>
<a name="optional-cache-for-repeated-reads"></a>

See how [read retries](docs/queue.md#up-next-read-retries) and [optional caching](docs/queue.md#optional-cache-for-repeated-reads) affect queue listings.

<a name="queue-safety"></a>

### Manage your queue

See [queue safety](docs/queue.md#queue-safety) before making changes.

```bash
# Replace EPISODE_UUID with the full ID to preview a removal
pocketcastsctl queue rm EPISODE_UUID --dry-run
```

## Features

- [Playback](#playback) supports local audio and a signed-in browser tab.
- [Authentication](#authentication) supports terminal sign-in and browser import.
- [Automation](#scripting-and-automation) provides JSON and plain text for scripts.
- [Shell completion](docs/shell-completion.md) suggests commands and flags in Zsh, Bash and Fish.

## Playback

<a name="playback-web-player-tab"></a>
<a name="queue-best-effort-from-web-ui"></a>
<a name="config--environment"></a>

### Web Player

[Choose a browser](docs/configuration.md#inspect-and-change-settings).

Safari, Google Chrome and Dia have dedicated adapters. Arc, Brave and Edge have best-effort support. macOS may ask for permission to control your browser.

To save Safari as the default browser, run `pocketcastsctl config set browser safari`. Check the open Web Player tab with this command.

```sh
pocketcastsctl web status
```

<a name="playback-local-no-browser"></a>

### Local playback

Choose an episode with `pc play` or play the third item with `pc play 3`. Use `pc now --offline` to see which player is active and `pc stop` to stop it.

You can listen with built-in macOS audio tools. To start episodes at their saved Pocket Casts position, install `mpv` with `brew install mpv`. [More about local playback](docs/playback.md#local-playback)

With a matching saved session, mpv can [remember your position on this Mac](docs/playback.md#mac-bookmarks). If Pocket Casts has a different position, choose one in the terminal. Local progress stays on this Mac.

<a name="api-authentication"></a>

## Authentication

Sign in with `pocketcastsctl auth login` or import an existing session with `pocketcastsctl auth import-browser --browser safari`.

```bash
pocketcastsctl auth status
pocketcastsctl auth verify
```

The CLI saves tokens in macOS Keychain and never saves your password. Use `pocketcastsctl auth logout` to sign out of the CLI. This leaves your Web Player session open.

<a name="io-contract"></a>

## Scripting and automation

[Compare output formats](docs/automation.md#output-modes) and [check exit codes](docs/automation.md#arguments-and-exit-codes).

Read results from `stdout` and diagnostics from `stderr`. Check the [exit status](docs/automation.md#arguments-and-exit-codes) before using the result.

```bash
pocketcastsctl now --json
pocketcastsctl web status --json
pocketcastsctl doctor --plain
```

Extract episode titles with `jq` in a subshell so the pipeline setting stays local. On v0.2.0, [check the response shape](docs/automation.md#queue-output) before processing the list.

```bash
(
  set -o pipefail
  pocketcastsctl queue --json |
    jq -r 'if type == "array" then .[].title
           else error("Unexpected queue response") end'
)
```

## Troubleshooting

[Diagnose a problem](docs/troubleshooting.md#doctor) or [check Web Player permissions](docs/playback.md#permissions-and-browser-behavior).

Run `pc doctor` to check your local player, API session and browser. Repair suggestions appear beside each problem. Remove `--fix` from existing scripts. Use `doctor explain` with a code from the report.

```bash
pocketcastsctl doctor
pocketcastsctl doctor explain doctor.auth.invalid
pocketcastsctl help
pocketcastsctl help queue
pc help play
```

To find commands offline, try `pocketcastsctl help --list`
or narrow the list with `pocketcastsctl help --list queue --dry-run`.
Look up JSON paths and optional fields with `pocketcastsctl help --fields queue`.
Compare the effects of a flag with `pocketcastsctl help --flags --force`.
For commands you can adapt, use `pocketcastsctl help --examples queue`.
See [searchable command help](docs/automation.md#searchable-command-help)
for script output and flag matching.

<a name="har-diagnostics"></a>

## Upgrading from v0.6.0

**Upgrading from v0.6.0 to v0.7.0** · Before upgrading, check any scripts that start playback. In v0.6.0, `pc play 3` uses the Web Player. In v0.7.0 it plays on this Mac. To keep browser playback, use `pc web play 3` after upgrading. Preview the destination with `--dry-run` before starting audio.

Use `pc now` for the dashboard. Replace `pc status` with `pc now --offline` to check only this Mac without reading credentials or Up Next. The local JSON and plain formats stay the same. Choose just one output mode per invocation. Use `pc web status` for browser playback.

Replace `pc pick` with `pc play` and `pc web pick` with `pc web play`. In a terminal, omit the episode to choose interactively. Scripts and previews require an episode. Use `pc web resume` to unpause the browser.

Playback commands now target this Mac. Update browser scripts to use `pc web play 1`, `pc web pause`, `pc web resume` and `pc web status`. Remove the old local prefix and target flags. Use `pc queue --json` for IDs, `pc play --search` for interactive selection and `pc auth verify` for verification. The dashboard no longer reads browser state. Regenerate shell completions.

- The CLI no longer includes `har`, `queue inspect`, `queue compare`, `queue periods`, `queue repeats` or `web tabs`. Keep captures private.
- Use the Web Player directly to skip forward or back. The `next` and `prev` commands and their `web` forms are removed.
- Use `setup` for guided sign-in or `auth login` for direct sign-in. Standalone `setup auth` is removed.
- Use `doctor` for full checks. The `--full` and `--apply` flags are removed.
- Queue add and removal previews now read Up Next. Regenerate [shell completions](docs/shell-completion.md#update-an-installed-completion-safely) after updating.

## Configuration changes

Configuration is optional. `pc config set browser safari` saves a preference and creates the file if needed. `pc doctor` treats missing files as normal.

| Removed | What to use now |
| --- | --- |
| `pc config init` and its `--force` reset | Use defaults or [repair a damaged file](docs/configuration.md#recover-a-damaged-configuration). |
| `pc config show --reveal-secrets` | `pc config show` always redacts sensitive URL components and nonempty header values. |
| `--setting`, `--overrides`, `--columns`, `--header` and `--jsonl` on `pc config sources` | Use `--plain` for four columns or [filter the JSON report](docs/automation.md#trace-configuration-without-printing-values). |
| `pc help --values` and `pc help --json-values` | Their only entries described `--setting`. Use `pc config sources` for names and descriptions. |

## Setup command changes

Use `pc setup` for guided sign-in. Update scripts before switching builds. These changes take effect immediately.

| Previous command | Replacement | Script changes |
| --- | --- | --- |
| `pc setup run`, `pc start`, `pc getting-started` | `pc setup` | Keep existing setup flags and report fields. |
| `pc setup check` | `pc doctor --quick` | Drop `--no-input`. Read `checks` instead of `steps` in JSON. |
| `pc setup verify` | `pc auth verify` | Drop `--no-input`. Read `verified` instead of `api_verified` in JSON and plain output. |

[Quick checks](docs/troubleshooting.md#doctor) now exit 1 for inaccessible or conflicting credentials. A signed-out installation alone still produces a warning.

## Queue command changes

Update scripts before switching builds. The old routes have no compatibility aliases. Here `pc` is the optional alias for `pocketcastsctl`.

| Before | Now |
| --- | --- |
| `pc queue api ls` | `pc queue` |
| `pc queue api play 3` | `pc web play 3` |
| `pc queue api pick --no-play` | `pc queue --json` |
| `pc local pick` | `pc play` |
| `pc queue api add --uuid ID` | `pc queue add ID` or supply metadata with `--episode-json` |
| `pc queue api remove ID` | `pc queue rm ID` or choose interactively with `pc queue rm` |
| `pc queue api stats` and `pc queue api shows` | `pc queue stats` and `pc queue shows` |

Browser listing, reorder previews, duplicate reports and filters, `--audio`, `--publication` and raw queue output are gone. Drop `--no-input` from removal scripts. Summaries cover all matches. Use JSON for scripted statistics and filter by podcast with `queue stats --show-id ID`.

## Upgrading from v0.5.0

A command can exit 1 if it cannot print the full confirmation after changing your session, saving settings or starting local playback. Check stderr before retrying. For example, run `pc now --offline` before starting an episode again.

Pass each episode ID to `queue rm` as a separate argument. An ID containing a line break now exits 2 before removal. Preview the selection with `--dry-run`.

[Regenerate shell completions](docs/shell-completion.md) to get the new suggestions.

## Upgrading from v0.4.0

Check the [exit code](docs/automation.md#arguments-and-exit-codes) before using plain output, queue previews or generated shell scripts. In v0.5.0, incomplete output can cause exit 1 even after a command takes effect. Check the Web Player before repeating a command like `web pause`.

Use `--json` if you need tabs or line breaks inside fields from `auth`, `setup` or `doctor`. If your scripts set `POCKETCASTS_API_BASE_URL` to spaces or slashes, unset it to use the saved or default endpoint.

For [queue additions](docs/queue.md#add-an-episode), supply a full episode UUID or one object with `--episode-json`. Combining the two fails before sending a request.

## Upgrading from v0.3.0

**If you set `POCKETCASTS_CONFIG`**, v0.3.0 can mistake a file named `state.json` beside your config for old playback data. Even `local status` and `local stop` can delete it. This includes the config itself if it has that name.

1. Press Ctrl-C to end any v0.3.0 `now --watch` loop and pause scheduled dashboard checks.
2. Let playback finish or quit the player directly. Avoid the old CLI’s `now` and `local` commands, including `stop`, `resume` and shortcuts with `--local`.
3. After upgrading, check `pocketcastsctl version` before restarting those checks.

Since v0.4.0, [each custom profile has its own playback state](docs/playback.md#process-management-and-upgrades). A custom profile cannot control a player started with the old shared file. The default profile keeps its existing location.

| Change | What to do |
|---|---|
| Local playback respects saved positions | [Install `mpv`](docs/playback.md#local-playback) to resume or add `--from-start` to `play` to start over. |
| [JSON and raw queue writes](docs/automation.md#arguments-and-exit-codes) can fail after an action succeeds | Check the exit status and verify the result before retrying a change. |
| [Session reports](docs/automation.md#session-and-dashboard-results) distinguish missing credentials from failed lookups | Handle `unavailable` separately from `missing`. Check [`persistence_outcome`](docs/automation.md#partial-changes-to-a-saved-session) after a partial session update. |

See the [changelog](CHANGELOG.md) for stricter argument checks and [regenerate shell completions](docs/shell-completion.md) to pick up the new suggestions.

## Upgrading from v0.2.0

For a direct upgrade to v0.6.0, also follow the instructions for [v0.3.0](#upgrading-from-v030), [v0.4.0](#upgrading-from-v040) and [v0.5.0](#upgrading-from-v050).

| Change | What to do |
|---|---|
| Seven aliases were removed | [Replace old commands](docs/automation.md#removed-aliases) in scripts and shell aliases. |
| Filtered results keep their queue positions | Use `index:N` for a displayed position or `id:UUID` for a [specific episode](docs/queue.md#select-an-episode-by-title-or-id). Ambiguous selectors exit 2. |
| [Queue JSON](docs/automation.md#queue-output) is stricter | Check the exit status. An unreadable queue exits 1 with empty stdout. An empty queue returns `[]` and exits 0. |
| Setup can succeed with browser warnings | Check [`api_verified`](docs/automation.md#check-setup) for API access and [`doctor`](docs/troubleshooting.md#setup) for browser readiness. |

## Release

Follow the [release runbook](RELEASING.md). Start with `make changelog-context VERSION=vX.Y.Z`. Link each new bullet to the verified merged pull request or commit. Review and commit the top changelog section for use as release notes.

Check the exact candidate even if an earlier commit passed CI. The CI check, `make release-check-ci`, accepts an existing top tag. A release needs a new tag.

```sh
make release-check VERSION=vX.Y.Z
make release-dry-run VERSION=vX.Y.Z
```

Review both macOS archives, checksums, release notes and the Homebrew formula from the dry run. The dry run makes no remote changes.

Only after approval, publish from a clean `main` checkout with `make release VERSION=vX.Y.Z`. This pushes the tag, publishes the GitHub release and updates the tap.

The Makefile calls `scripts/changelog-context.sh`, `scripts/release-check.sh` and `scripts/release.sh`.

<a name="shell-completion"></a>

## Docs

| I want to… | Guide |
|---|---|
| Sign in or import my browser session | [Authentication](docs/authentication.md) |
| Resume an unfinished episode | [Continue listening](docs/playback.md#continue-listening) |
| Listen locally or control the Web Player | [Playback](docs/playback.md) |
| Search and manage Up Next | [Queue](docs/queue.md) |
| Choose an episode interactively | [Interactive picker](docs/queue.md#choose-an-episode-interactively) |
| Preview changes before editing Up Next | [Queue safety](docs/queue.md#queue-safety) |
| Write scripts using JSON or plain text | [Automation](docs/automation.md) |
| Configure my browser and preferences | [Configuration](docs/configuration.md) |
| Enable autocomplete in Zsh, Bash or Fish | [Shell completion](docs/shell-completion.md) |
| Diagnose problems | [Troubleshooting](docs/troubleshooting.md) |
| Find the code behind a command | [Architecture and decisions](docs/README.md) |
| Build, test or contribute | [Development](docs/development.md) |

<a name="roadmap"></a>

## Project

[Changelog](CHANGELOG.md) · [Roadmap](ROADMAP.md) · [Releases](https://github.com/agisilaos/pocketcastsctl/releases) · [Report an issue](https://github.com/agisilaos/pocketcastsctl/issues) · [MIT license](LICENSE)

pocketcastsctl is an independent, unofficial project. Pocket Casts has no affiliation with it and does not endorse it.
