# Roadmap

Keep playback reliable as browsers change and preserve the CLI’s scripting
contracts across releases.

<a name="shipped-v016-delivery-baseline"></a>
<a name="shipped-rich-now-playing-in-v017"></a>

See the [changelog](CHANGELOG.md) for shipped milestones and the
[README](README.md) for differences between the release and `main`.

<a name="remaining-live-browser-verification"></a>

## Live browser verification

Safari and Chrome passed the [August 2026 playback checks](docs/research/web-player-playback-snapshot-2026-08-22.md#follow-up-on-2026-08-24).
Repeat them with the current browser adapters before claiming the same
coverage today.

- Record the CLI revision, browser versions and [Apple Events permissions](docs/playback.md#permissions-and-browser-behavior).
- Check paused, loading and playing states, increasing progress, episode
  transitions, no episode and background tabs in Safari and Chrome.
- Confirm that missing metadata leaves a usable state-only snapshot and
  that toggling playback acts on the active episode.
- Check Dia status and scripted controls separately. The tested version
  returned rich snapshots but ignored playback actions.

<a name="ongoing-reliability-and-delivery"></a>

## Reliability and delivery

- Keep CLI help, [snapshots](docs/development.md#help-snapshots), completion
  and [structured output](docs/automation.md) in sync.
- Run [focused checks](docs/development.md#focused-checks) and `make verify`
  before landing changes. Follow the [session workflow](docs/agents/sessions.md).
- Keep macOS CI and portable release checks passing. Use the
  [versioned release gate](RELEASING.md) when preparing a release.
