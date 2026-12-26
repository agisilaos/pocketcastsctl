# pocketcastsctl

Browse Up Next and play Pocket Casts episodes on your Mac or in the Web Player.

Sign in to the CLI to read your queue. To control playback in a browser, sign in to the Web Player separately.

[Install](#install) · [Quick start](#quick-start) · [Commands](#everyday-commands) · [Docs](#docs)

## Install

### Homebrew

```sh
brew install agisilaos/tap/pocketcastsctl
pocketcastsctl version
```

You can also download a macOS binary from [GitHub Releases](https://github.com/agisilaos/pocketcastsctl/releases).

<details>
<summary>Build from source with Go 1.27.5</summary>

Building from `main` includes [unreleased features](#coming-next). Check which binary your shell uses after installing.

```bash
git clone https://github.com/agisilaos/pocketcastsctl.git
cd pocketcastsctl
go install ./cmd/pocketcastsctl
```

Add the directory printed by `go env GOBIN` to your `PATH`. If it’s empty, use `$(go env GOPATH)/bin`. Run `command -v pocketcastsctl` to check the path.

</details>

## Usage

### Quick start

On first use, sign in with your Pocket Casts email and password or [import a signed-in session](docs/authentication.md#sign-in) from Chrome, Dia or Safari. The CLI saves session tokens in macOS Keychain. Importing leaves your Web Player browser setting unchanged. If you already signed in to the CLI, skip to the queue.

```sh
pocketcastsctl setup
```

You can leave the Web Player closed for Up Next and local playback. If v0.2.0 stops before sign-in because Chrome is missing, [see the Safari workaround](docs/troubleshooting.md#setup). For scripts, [check the API session](docs/automation.md#check-setup) without prompting.

List your Up Next queue without starting playback.

```sh
pocketcastsctl queue api ls
```

You’ll see a numbered list of episodes. If Up Next is empty, add an episode in Pocket Casts and run the command again. If sign-in fails, `pocketcastsctl doctor` checks the API and browser separately.

### Start listening

Choose one player. Both examples start the first episode in your current queue. Check the list again if you’ve changed it on another device.

**Play on your Mac**

Built-in playback starts from the beginning. To start at your saved position, [install `mpv`](docs/playback.md#local-playback) first.

```sh
pocketcastsctl local play 1
```

**Play in your browser**

Open your signed-in [Pocket Casts tab](https://play.pocketcasts.com/) first. If the result is unclear, check the player before retrying.

```sh
pocketcastsctl queue api play 1
```

<details>
<summary>Watch a local playback example</summary>

![List Up Next, play episode 2 locally, pause it and resume playback](docs/assets/terminal.gif)

</details>

### Everyday commands

Add `pocketcastsctl` before each command. For example, `pocketcastsctl local pause` pauses local playback.

| Action | Web Player | Local playback |
|---|---|---|
| Play episode 3 | `queue api play 3` | `local play 3` |
| Choose an episode | `queue api pick` | `local pick` |
| Pause | `web pause` | `local pause` |
| Resume | `web play` | `local resume` |
| Check status | `web status` | `local status` |
| Next episode | `web next` | — |
| Previous episode | `web prev` | — |
| Stop | — | `local stop` |

<a name="now-playing-cockpit"></a>

### Now playing

Run `pocketcastsctl now` for one update. To follow playback until you press Ctrl-C, use the watch mode.

```sh
pocketcastsctl now --watch
```

For an interactive dashboard, use `pocketcastsctl now --interactive`.

<a name="select-an-episode"></a>
<a name="queue-api-best-effort"></a>

### Find an episode

[Browse Up Next](docs/queue.md#browse-the-queue) or [choose an episode interactively](docs/queue.md#choose-an-episode-interactively).

```sh
pocketcastsctl queue api ls --search "Design"
pocketcastsctl queue api ls --limit 10
```

To choose an episode for Web Player playback, use `pocketcastsctl queue api pick --unplayed` or `pocketcastsctl queue api pick --in-progress`.

<a name="up-next-read-retries"></a>
<a name="optional-cache-for-repeated-reads"></a>

See how [read retries](docs/queue.md#up-next-read-retries) and [optional caching](docs/queue.md#optional-cache-for-repeated-reads) affect queue listings.

<a name="queue-safety"></a>

### Manage your queue

> [!IMPORTANT]
> [Reordering is preview-only](docs/queue.md#queue-safety). To protect Up Next from interrupted updates and concurrent edits, `move`, `bump` and `dedupe` exit with status 1 if you request a change without `--dry-run`.

```bash
# Replace EPISODE_UUID with the full ID to preview a removal
pocketcastsctl queue api rm EPISODE_UUID --dry-run

# Preview moving episode 5 to the front and identifying duplicates
pocketcastsctl queue api move 5 1 --dry-run
pocketcastsctl queue api dedupe --dry-run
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

[Choose a browser](docs/configuration.md#inspect-and-change-settings) or [read the queue from your browser tab](docs/queue.md#read-the-web-player-tab).

Safari, Google Chrome and Dia have dedicated adapters. Arc, Brave and Edge have best-effort support. macOS may ask for permission to control your browser.

To save Safari as the default browser, run `pocketcastsctl config set browser safari`. Check the open Web Player tab with this command.

```sh
pocketcastsctl web status --details
```

<a name="playback-local-no-browser"></a>

### Local playback

Choose an episode with `pocketcastsctl local pick` or play the third item with `pocketcastsctl local play 3`. To stop local playback, run `pocketcastsctl local stop`.

You can listen with built-in macOS audio tools. To start episodes at their saved Pocket Casts position, install `mpv` with `brew install mpv`. [More about local playback](docs/playback.md#local-playback)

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
  pocketcastsctl queue api ls --json |
    jq -r 'if type == "array" then .[].title
           else error("Unexpected queue response") end'
)
```

<a name="har-diagnostics"></a>

## Troubleshooting

[Diagnose a problem](docs/troubleshooting.md#doctor) or [inspect and redact a HAR capture](docs/troubleshooting.md#har-diagnostics).

Run `doctor` to check your API session and browser separately. Use `doctor explain` with a code from the report.

```bash
pocketcastsctl doctor
pocketcastsctl doctor explain doctor.auth.invalid
pocketcastsctl help
pocketcastsctl help queue
pocketcastsctl help local
```

<a name="everyday-shortcuts"></a>
<a name="continue-listening"></a>
<a name="optional-pc-alias"></a>

## Coming next

These features are available on `main`. They aren't included in [v0.2.0](https://github.com/agisilaos/pocketcastsctl/releases/tag/v0.2.0). Run `pocketcastsctl --version` to check your installation.

| Feature | Example |
|---|---|
| [Shorter commands](docs/playback.md#everyday-shortcuts) | `pocketcastsctl queue` |
| [Play by title](docs/queue.md#select-an-episode-by-title-or-id) | `pocketcastsctl play "Design Engineering"` |
| [Continue listening](docs/playback.md#continue-listening) | `pocketcastsctl continue` |
| Local playback shortcuts | `pocketcastsctl play --local 3` |
| [Optional shell alias](docs/shell-completion.md#optional-pc-alias) | `pc play 3` |

<a name="podcast-names-in-the-terminal"></a>

[Queue listings](docs/queue.md#podcast-names-in-the-terminal) also show podcast names and adapt to the width of your terminal.

**Changes for scripts.** On `main`, `queue --json` and `queue api ls --json` exit 1 with empty stdout if the queue cannot be parsed. Check the [queue output changes](docs/automation.md#queue-output) and [replacements for seven removed aliases](docs/automation.md#removed-aliases) before upgrading.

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
| Listen locally or control the Web Player | [Playback](docs/playback.md) |
| Search and manage Up Next | [Queue](docs/queue.md) |
| Choose an episode interactively | [Interactive picker](docs/queue.md#choose-an-episode-interactively) |
| Preview changes before editing Up Next | [Queue safety](docs/queue.md#queue-safety) |
| Write scripts using JSON or plain text | [Automation](docs/automation.md) |
| Configure my browser and preferences | [Configuration](docs/configuration.md) |
| Enable autocomplete in Zsh, Bash or Fish | [Shell completion](docs/shell-completion.md) |
| Diagnose problems | [Troubleshooting](docs/troubleshooting.md) |
| Inspect or redact a browser capture | [HAR diagnostics](docs/troubleshooting.md#har-diagnostics) |
| Build, test or contribute | [Development](docs/development.md) |

<a name="roadmap"></a>

## Project

[Changelog](CHANGELOG.md) · [Roadmap](ROADMAP.md) · [Releases](https://github.com/agisilaos/pocketcastsctl/releases) · [Report an issue](https://github.com/agisilaos/pocketcastsctl/issues) · [MIT license](LICENSE)

pocketcastsctl is an independent, unofficial project. Pocket Casts has no affiliation with it and does not endorse it.
