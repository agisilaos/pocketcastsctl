# Web Player Playback Snapshot Evidence

## Question

Which Pocket Casts Web Player sources can provide trustworthy episode identity and playback timing for a playback snapshot?

## Verdict

- Pocket Casts sets Media Session `title` to the episode title.
- Pocket Casts sets Media Session `album` to the podcast title.
- Pocket Casts sets Media Session `artist` to the podcast author, so it must not be exposed as the podcast title.
- The Web Player renders one primary `<audio class="audio">` element and reads its `currentTime` and `duration` for Web Player playback.
- Missing Media Session or media-element values must produce a partial snapshot, not a command failure.

## Primary source

The public Web Player bundle fetched on 2026-08-22:

- `https://static.pocketcasts.com/webplayer/assets/root-Bi2irUDM.js`

The bundle constructs `MediaMetadata` from the active episode and podcast, and its audio player implementation exposes the standard media timing properties.

## Implementation constraints

- Prefer semantic Media Session identity over page text or queue-title matching.
- Read timing only from the validated primary audio element.
- Omit non-finite or invalid timing values.
- Preserve the existing state-only result when rich sources are unavailable.
- Do not infer `podcast_title` from Media Session `artist`.

## Live validation on 2026-08-24

- A signed-in Safari tab exposed the primary `audio.audio` element plus Media Session identity. Paused, loading, and playing snapshots returned coherent identity, timing, and progress, and the player-scoped Play/Pause control preserved the active episode.
- A signed-in Dia tab exposed the same identity and timing sources in a background tab. Dia returned JavaScript results with an extra JSON-string layer, which the controller now unwraps.
- The tested Dia version ignored both scripted player-button clicks and direct `HTMLMediaElement.play()` requests, even after focusing the tab. Playback actions therefore verify the observed state and fail with a Safari/Chrome recovery hint instead of reporting false success.
- The available Chrome tab blocked JavaScript from Apple Events during this run.
- Episode-transition and no-episode states had only synthetic coverage at this point.

## Follow-up on 2026-08-24

[Issue #6](https://github.com/agisilaos/pocketcastsctl/issues/6) and
[PR #1](https://github.com/agisilaos/pocketcastsctl/pull/1) record the completed
live checks after JavaScript from Apple Events was enabled in Chrome.

Safari and Chrome both passed paused, loading, playing with increasing
progress, episode-transition, no-episode and background-tab checks. Safari’s
player-scoped toggle preserved the active episode. Dia returned rich status
in the background but continued to ignore scripted playback actions.

The October [v0.1.8 release notes](../../CHANGELOG.md#v018---2026-10-11)
and roadmap still listed these checks as incomplete. The issue and PR
document the August results. See the [current roadmap](../../ROADMAP.md#live-browser-verification)
for checks to repeat with today’s browsers and adapters.
