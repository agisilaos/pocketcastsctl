# Documentation

## Core

- **Use the CLI** — [Quick start](../README.md#quick-start) and [user guides](../README.md#docs).
- **Change the CLI** — [Build and test](development.md), [trace a command](#cli-command-layout) or [find a design decision](#architecture-decisions).
- **Plan work** — [Roadmap](../ROADMAP.md), [release history](../CHANGELOG.md) and [research notes](#research-notes).
- **Work with an agent** — Start with [AGENTS.md](../AGENTS.md) and the [session workflow](agents/sessions.md). See [domain docs](agents/domain.md), [issue tracking](agents/issue-tracker.md) and [triage labels](agents/triage-labels.md).

## CLI Command Layout

[`main.go`](../cmd/pocketcastsctl/main.go) resolves shortcuts, loads config
when needed and dispatches to a command handler. Each
[invocation](../cmd/pocketcastsctl/invocation.go) carries its dependencies,
including the [terminal streams](../cmd/pocketcastsctl/terminal.go).
For command syntax, start with [help](../cmd/pocketcastsctl/help.go),
[flag parsing](../cmd/pocketcastsctl/flag_helpers.go), the
[optional `pc` alias](../cmd/pocketcastsctl/cmd_alias.go) and
[shell completion](../cmd/pocketcastsctl/cmd_completion.go).

### Setup and API sessions

- [Setup](../cmd/pocketcastsctl/cmd_setup.go) and [Doctor](../cmd/pocketcastsctl/cmd_doctor.go) check the environment. [Config commands](../cmd/pocketcastsctl/cmd_config.go) manage saved settings.
- Full Doctor uses [one session check](../internal/app/auth.go) for local credentials and immediate API verification. Setup checks again after prompts and configuration reloads so it can observe a replacement or logout.
- [Auth commands](../cmd/pocketcastsctl/cmd_auth.go) use the [session manager](../internal/authn/manager.go) to resolve and refresh credentials. [Source selection](../internal/authutil/source.go) checks the environment, Keychain and legacy config in that order.
- The [config writer](../internal/config/writer.go) coordinates writes across processes. Keychain and config changes can succeed separately. See [persistence errors](../internal/authn/persistence_error.go) and [what scripts receive](automation.md#partial-changes-to-a-saved-session).

### Up Next and episode selection

- [Queue dispatch](../cmd/pocketcastsctl/cmd_queue_dispatch.go) routes `queue api ls` to the [API listing](../cmd/pocketcastsctl/cmd_queue_api_ls.go). The shortcut `queue` uses this path. `queue ls` reads visible links in a [browser tab](../internal/browsercontrol/controller.go).
- An [Up Next snapshot](../internal/pocketcasts/upnext.go) distinguishes an empty queue from an unreadable response. Only listings and one-shot dashboards can [reuse a queue](../internal/upnextcache/policy.go). The [queue reader](../cmd/pocketcastsctl/cmd_queue_fetch.go) applies the [retry policy](../internal/upnextretry/policy.go) and [server delays](../internal/retryafter/retryafter.go) within the [read limits](queue.md#up-next-read-retries).
- [Play and pick](../cmd/pocketcastsctl/cmd_queue_api_play_pick.go) use [episode selectors](../cmd/pocketcastsctl/episode_selection.go). [`continue`](../cmd/pocketcastsctl/cmd_continue.go) checks [unfinished episodes](../internal/pocketcasts/continue.go) again after an interactive choice.
- [Add and remove](../cmd/pocketcastsctl/cmd_queue_api_mutations.go) change the queue. [Reordering](../cmd/pocketcastsctl/cmd_queue_api_reorder.go) only previews changes.

### Playback and diagnostics

- For the Web Player, start with [`web login`](../cmd/pocketcastsctl/cmd_web_login.go), [`web tabs`](../cmd/pocketcastsctl/cmd_web_tabs.go) or [starting an episode](../cmd/pocketcastsctl/cmd_picker_webplay.go). The [browser controller](../internal/browsercontrol/controller.go) checks the navigation target before clicking Play.
- For missing Web Player details, trace [browser read retries](../cmd/pocketcastsctl/cmd_retry.go) and [snapshot formatting](../cmd/pocketcastsctl/playback_output.go).
- [Local commands](../cmd/pocketcastsctl/cmd_local.go) use the [playback controller](../internal/localplayback/controller.go) to manage the player and its saved identity. The [native audio worker](../internal/playerentry/entry.go) runs in a separate process.
- [`now`](../cmd/pocketcastsctl/cmd_now.go) collects [Web Player, local and API results](../internal/app/now.go) concurrently. With `--verify-auth`, [one Up Next probe](../internal/app/upnext_probe.go) can verify the session even when the queue is unreadable. See [dashboard output](automation.md#session-and-dashboard-results).
- [HAR commands](../cmd/pocketcastsctl/cmd_web_har.go) inspect and [redact](../internal/har/redact.go) saved captures offline.

## Architecture decisions

Start with the [domain vocabulary](../CONTEXT.md) for the distinction between an API session, a Web Player tab and a managed local player.

1. [Separate API authentication from browser control](adr/0001-separate-api-authentication-from-browser-control.md)
2. [Protect environment credentials from replacement](adr/0002-environment-overrides-are-not-replaceable.md)
3. [Identify a local player by process birth](adr/0003-identify-managed-local-playback-by-process-birth.md)
4. [Keep runtime overrides out of saved settings](adr/0004-runtime-setting-overrides-are-not-persisted.md)
5. [Serialize saved API session writes](adr/0005-serialize-saved-api-session-writes.md)

[Queue reordering stays preview-only](queue.md#queue-safety) because
[concurrent writes can silently lose an edit](research/queue-sync.md).

## Testing Notes

Use [focused checks](development.md#focused-checks) for command, API and
concurrency changes. [Live session checks](development.md#live-session-checks)
and [audio fixtures](development.md#audio-fixtures) are opt-in.

## Help Snapshots

The [snapshot registry](../scripts/help-snapshots.txt) maps commands to
[root help](help/root.txt) and [setup help](help/setup.txt).
See [how to check and regenerate snapshots](development.md#help-snapshots).

## Research Notes

- [Up Next sync experiments](research/queue-sync.md) explain why two successful requests can still lose an edit.
- [Web Player snapshots](research/web-player-playback-snapshot-2026-08-22.md) record browser observations and the follow-up verification.
- [Browserless authentication](research/browserless-authentication-2026-08-24.md) explored several options, including device pairing. See [sign-in methods](authentication.md#sign-in) for what shipped.

## Release

Follow the [release runbook](../RELEASING.md) or [recover an interrupted release](release-recovery.md).
