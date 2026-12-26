## Agent skills

### Playback verification

For playback regressions, lifecycle races or snapshot performance, use
[pocketcasts-playback-verification](.agents/skills/pocketcasts-playback-verification/SKILL.md)
to choose isolated checks and distinguish fixture results from live behavior.

### Sessions and landing

Read [the session workflow](docs/agents/sessions.md) when briefing a new chat,
starting a worktree, landing on `main`, or closing a session. Keep one task per
worktree and run focused checks during development.

### Linux and Codex Cloud

Use the isolated task checkout. Follow [cloud setup](docs/development.md#linux-and-codex-cloud)
and run `make verify-cloud` before handoff. Use fixtures and keep live credentials
out of the environment. Report any macOS-only checks still needed for the change.
Run the release and landing workflow on macOS.

### Code navigation

For code navigation and focused checks, see `docs/README.md`.

### Issue tracker

Issues and specs are tracked in GitHub Issues for `agisilaos/pocketcastsctl`. See `docs/agents/issue-tracker.md`.

### Triage labels

Use the canonical triage labels defined for this repository. See `docs/agents/triage-labels.md`.

### Domain docs

This is a single-context repository. See `docs/agents/domain.md`.
