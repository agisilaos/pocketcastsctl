<div align="center">

# pocketcastsctl

**Control Pocket Casts from your terminal.**

Browse Up Next, control the Web Player, or listen directly on your Mac.

[![Latest release](https://img.shields.io/github/v/release/agisilaos/pocketcastsctl?display_name=tag&sort=semver)](https://github.com/agisilaos/pocketcastsctl/releases)
![macOS](https://img.shields.io/badge/macOS-000000?logo=apple&logoColor=white)
![Go 1.27.5](https://img.shields.io/badge/Go-1.27.5-00ADD8?logo=go&logoColor=white)

[Installation](#install) · [Quick start](#quick-start) · [Commands](#everyday-commands) · [Documentation](#docs) · [Coming next](#coming-next)

</div>

![List Up Next, play episode 2 locally, pause it and resume playback](docs/assets/terminal.gif)

## Features

- **Playback** — Control a signed-in browser tab or play audio directly on your Mac.
- **Up Next** — Search your queue and choose an unfinished or unplayed episode.
- **Now playing** — Follow playback with a live terminal dashboard.
- **Authentication** — Sign in from the terminal and keep tokens in macOS Keychain.
- **Automation** — Use JSON or plain text in scripts.
- **Shell completion** — Get command and flag suggestions in Zsh, Bash and Fish.

## Install

### Homebrew

```bash
brew tap agisilaos/tap
brew install pocketcastsctl
```

You can also download a macOS binary from [GitHub Releases](https://github.com/agisilaos/pocketcastsctl/releases).

<details>
<summary>Build from source with Go 1.27.5</summary>

Building from `main` includes [unreleased features](#coming-next).

```bash
git clone https://github.com/agisilaos/pocketcastsctl.git
cd pocketcastsctl
go install ./cmd/pocketcastsctl
```

Add `GOBIN` to your `PATH`, or `$(go env GOPATH)/bin` if `GOBIN` is unset.

</details>

## Quick start

**1. Set up your account.** Follow the prompts to sign in and configure your browser.

```bash
pocketcastsctl setup
```

**2. Browse Up Next.** Choose a number from the list.

```bash
pocketcastsctl queue api ls
```

**3. Start listening.** Play the first episode directly on your Mac.

```bash
pocketcastsctl local play 1
```

Prefer the Web Player? Open your signed-in [Pocket Casts tab](https://play.pocketcasts.com/) and run this instead.

```bash
pocketcastsctl queue api play 1
```

## Usage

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

### Now playing

```bash
pocketcastsctl now                # Show current playback
pocketcastsctl now --watch        # Refresh until you press Ctrl-C
pocketcastsctl now --interactive  # Open the interactive dashboard
```

### Find an episode

```bash
pocketcastsctl queue api ls --search "Design"
pocketcastsctl queue api ls --limit 10
pocketcastsctl queue api pick --unplayed
pocketcastsctl queue api pick --in-progress
```

### Manage your queue

> [!IMPORTANT]
> Reordering is preview-only. To protect Up Next from interrupted updates and concurrent edits, `move`, `bump` and `dedupe` exit with status 1 if you request a change without `--dry-run`.

```bash
# Replace EPISODE_UUID with the full ID to preview a removal
pocketcastsctl queue api rm EPISODE_UUID --dry-run

# Preview moving episode 5 to the front and identifying duplicates
pocketcastsctl queue api move 5 1 --dry-run
pocketcastsctl queue api dedupe --dry-run
```

## Coming next

These features are available on `main`. They aren't included in [v0.2.0](https://github.com/agisilaos/pocketcastsctl/releases/tag/v0.2.0). Run `pocketcastsctl --version` to check your installation.

| Feature | Example |
|---|---|
| Shorter commands | `pocketcastsctl queue` |
| Play by title | `pocketcastsctl play "Design Engineering"` |
| Continue listening | `pocketcastsctl continue` |
| Local playback shortcuts | `pocketcastsctl play --local 3` |
| [Optional shell alias](docs/shell-completion.md#optional-pc-alias) | `pc play 3` |

[Queue listings](docs/queue.md#podcast-names-in-the-terminal) also show podcast names and adapt to the width of your terminal.

**Breaking change for scripts.** On `main`, `queue --json` and `queue api ls --json` exit 1 with empty stdout if the queue cannot be parsed. [See the migration guide](docs/automation.md#queue-output).

## Playback

### Web Player

Safari, Google Chrome and Dia have dedicated adapters. Arc, Brave and Edge have best-effort support. macOS may ask for permission to control your browser.

```bash
pocketcastsctl config set browser safari
pocketcastsctl web status --details
```

### Local playback

```bash
pocketcastsctl local pick
pocketcastsctl local play 3
pocketcastsctl local stop
```

You can listen with built-in macOS audio tools. To start episodes at their saved Pocket Casts position, install `mpv` with `brew install mpv`. [More about local playback](docs/playback.md#local-playback)

## Authentication

Sign in with `pocketcastsctl auth login` or import an existing session with `pocketcastsctl auth import-browser --browser safari`.

```bash
pocketcastsctl auth status   # Check your saved session
pocketcastsctl auth verify   # Verify it with Pocket Casts
```

The CLI saves tokens in macOS Keychain and never saves your password. Use `pocketcastsctl auth logout` to sign out of the CLI. This leaves your Web Player session open.

## Scripting and automation

```bash
pocketcastsctl now --json
pocketcastsctl web status --json
pocketcastsctl doctor --plain
```

Extract episode titles with `jq`. On v0.2.0, [check the response shape](docs/automation.md#queue-output) before processing the list.

```bash
set -o pipefail
pocketcastsctl queue api ls --json |
  jq -r 'if type == "array" then .[].title else error("Unexpected queue response") end'
```

## Troubleshooting

Run `doctor` to check your API session and browser separately. Use `doctor explain` with a code from the report.

```bash
pocketcastsctl doctor
pocketcastsctl doctor explain doctor.auth.invalid
pocketcastsctl help
pocketcastsctl help queue
pocketcastsctl help local
```

<details>
<summary>For maintainers · release commands</summary>

## Release

Follow the [release runbook](RELEASING.md). The final command publishes the release.

```bash
make changelog-context VERSION=vX.Y.Z
make release-check VERSION=vX.Y.Z
make release-dry-run VERSION=vX.Y.Z
```

After reviewing the dry run, publish with `make release VERSION=vX.Y.Z`.

The Makefile calls `scripts/changelog-context.sh`, `scripts/release-check.sh` and `scripts/release.sh`.

</details>

## Docs

| Guide | What you'll find |
|---|---|
| [Authentication](docs/authentication.md) | Login, browser import and Keychain storage |
| [Playback](docs/playback.md) | Web Player, local playback and browser permissions |
| [Queue](docs/queue.md) | Search, selection and queue changes |
| [Automation](docs/automation.md) | JSON, plain text, exit codes and scripting |
| [Configuration](docs/configuration.md) | Settings and environment variables |
| [Shell completion](docs/shell-completion.md) | Zsh, Bash and Fish setup |
| [Troubleshooting](docs/troubleshooting.md) | Diagnostics, common problems and HAR files |
| [Development](docs/development.md) | Building, testing and contributing |

## Project

[Changelog](CHANGELOG.md) · [Roadmap](ROADMAP.md) · [Releases](https://github.com/agisilaos/pocketcastsctl/releases) · [Report an issue](https://github.com/agisilaos/pocketcastsctl/issues) · [MIT license](LICENSE)

pocketcastsctl is an independent, unofficial project. It is not affiliated with or endorsed by Pocket Casts.
