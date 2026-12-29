# Playback

> [v0.6.0 guide](https://github.com/agisilaos/pocketcastsctl/blob/v0.6.0/docs/playback.md) · Upgrading from [v0.5.0](../README.md#upgrading-from-v050), [v0.4.0](../README.md#upgrading-from-v040), [v0.3.0](../README.md#upgrading-from-v030) or [v0.2.0](../README.md#upgrading-from-v020)

Use `local` to play audio on your Mac and `web` to control a browser tab. Both can play at once. [See the combined dashboard](#now-playing) to check each source.

[Local playback](#local-playback) · [Web Player](#web-player) · [Now playing](#now-playing) · [Shortcuts](#everyday-shortcuts) · [Continue listening](#continue-listening)

## Local playback

Install `mpv` to start at a saved Pocket Casts position (`playedUpTo`).

```bash
brew install mpv
```

If `local play` or `local pick` finds [one consistent saved position](queue.md#saved-playback-positions)
and `mpv` is missing, the command exits 1 and leaves playback unchanged.
Add `--from-start` to start over deliberately. In v0.3.0 a fallback player
could start from the beginning even when `--dry-run` showed a saved position.

With `mpv`, the displayed time is the requested position. The CLI cannot
confirm where audio actually started. Use `local resume` to unpause an
existing player. [`continue --local`](#continue-listening) requires `mpv`.

```bash
pocketcastsctl local pick
pocketcastsctl local pick --from-start
pocketcastsctl local play 3
pocketcastsctl local play --from-start 3
pocketcastsctl local pause
pocketcastsctl local resume
pocketcastsctl local stop
pocketcastsctl local status --json
```

### Players and streaming

Without `mpv`, the CLI can play from the beginning using the native player or `afplay`. When the system `afplay` is available, the native player can stream MP3, compatible M4A with AAC audio, and AAC-LC in ADTS frames through macOS Audio Queue Services. Fast-start files put playback metadata near the beginning. [`local status`](automation.md#output-modes) identifies the native player as `audioqueue` while playing or paused.

The player checks the opening bytes for generic or missing media types and primes the native decoder before replacing playback. Streaming uses a bounded buffer and needs a working connection during playback. A broken connection can end playback early.

For MP3 files with a large leading ID3 tag (128 KiB or more), the native player can skip artwork and other metadata. It makes one additional request only when the server advertises byte ranges and provides a known length and a strong ETag. The player checks the returned range, file identity and MP3 frames on both sides of the claimed tag boundary before switching streams. If the check or decoder preparation fails, it continues with the original response.

For M4A files with metadata at the end, the player can fetch the metadata in one extra request while keeping the original audio stream open. This requires a known length, a strong ETag and byte ranges. It supports a single AAC track in one contiguous chunk, with a trailing `moov` box up to 1 MiB and a file size of at least 64 KiB. The player checks the sample sizes, timing and offset before moving a copy of the metadata in memory. Fast-start files need no extra request.

If the layout or format is unsupported, or the decoder cannot prepare the stream, the CLI downloads the original file for `afplay`. A custom `afplay` on PATH also keeps that behavior.

### Process management and upgrades

> [!WARNING]
> **Upgrading from v0.3.0 with [`POCKETCASTS_CONFIG`](configuration.md#environment-overrides)**
>
> End any v0.3.0 `now --watch` loop with Ctrl-C and pause scheduled dashboard checks.
> Let playback finish or quit the player directly. Avoid the old CLI’s `now`
> and `local` commands, including `stop`, `resume` and shortcuts with `--local`.
> Even `local status` and `local stop` can delete a file named `state.json`
> beside your config, including the config itself if it has that name.
> Check `pocketcastsctl version` before restarting scheduled checks.

Since v0.4.0 each custom profile stores its playback record and lock under
`.pocketcastsctl-state/<profile filename>/` beside the config file. Use the
same profile to control that player. The CLI ignores the old shared
`state.json` for custom profiles, so it cannot control a player started
from that file. The default profile keeps its original `state.json`.

If a custom profile occupies the default playback file, move that profile
and update `POCKETCASTS_CONFIG` before using default playback.

The player runs independently of the command that starts it. Local lifecycle commands are serialized across concurrent CLI processes, verify that a PID still refers to the player originally launched by pocketcastsctl, and observe the live process rather than trusting a saved paused flag. `local stop` is idempotent and confirms termination before returning.

`local play` allows up to two minutes for audio preparation. Within that time, the `afplay` fallback has up to one minute to download media. Once preparation finishes, `local play` limits pre-launch lock acquisition and replacement work to five seconds.

Ctrl-C can cancel playback before the player launches. If the player has already launched, the CLI finishes saving its state or stops it before returning. Use `local status` to check and `local stop` to end playback.

Existing version 1 records for `mpv` and `afplay` still work in the default profile. Native streams use version 2 so older CLIs will refuse to manage them. Stop a native stream before downgrading.

If the CLI finds a legacy PID-only record at the active state path, it discards the record and prints a warning. It cannot verify the process identity, so it leaves the player running. Downloaded `afplay` media is removed after stop or when a later lifecycle command reconciles naturally completed playback.

## Web Player

Open and sign into the Web Player, then control it independently from API authentication:

```bash
pocketcastsctl web login --browser dia
pocketcastsctl web tabs --browser chrome
pocketcastsctl web status
pocketcastsctl web status --details
pocketcastsctl web status --json
pocketcastsctl web toggle
pocketcastsctl web next
```

In v0.5.0, `web status` and `web tabs` exit 1 if they cannot write the full
result. A playback control can also exit 1 after the browser clicks it.
If stderr says the confirmation failed, check the Web Player before retrying.
Repeating `web toggle` can undo the first click, and repeating `web next`
can advance playback twice.

In v0.5.0, `play`, `queue api play`, `queue api pick` and non-interactive
`continue` can also fail after clicking Play in the Web Player. If the
`playing:` line is missing or incomplete, check the player before retrying.
The CLI never clicks Play again to recover from an output failure.

### Status and browser selection

`web status --json` adds available `episode_title`, `podcast_title`, `position_seconds`, `duration_seconds`, and `progress_percent` fields alongside the existing `state`. The CLI reads the primary Web Player audio element. The state can be `playing`, `paused`, `loading`, `transition`, `no_episode`, or `unknown`. Missing metadata is omitted from JSON and shown as `unknown` in detailed human/plain output; a snapshot with state only remains successful.

Web Player flags:

- `--browser safari|chrome|dia|arc|brave|edge` (default: `chrome`)
- `--browser-app <app>` selects an explicit browser application.
- `--url-contains <substring>` (default: `pocketcasts.com`) selects the tab for playback actions and status; `web login` uses `--url` instead.

Safari, Chrome and Dia have dedicated adapters. Arc, Brave, Edge and [custom app names](configuration.md#web-player-browser-names) are best effort. [Browser session import](authentication.md#sign-in) supports only Chrome, Dia and Safari.

### Permissions and browser behavior

On macOS, the CLI sends Apple Events directly to Google Chrome. Other browsers use `osascript`, which also handles Chrome when native tab discovery is unavailable. macOS may ask for Automation permission to control your browser.

When a Chrome read finds no matching tab, the CLI checks again briefly. Two identical, fully loaded tab lists confirm the miss. Loading tabs, `about:blank` documents, and changing tab lists keep the longer retry window. The CLI can miss a tab that opens or starts navigating after the second check.

After navigating to an episode, `queue api play` and `queue api pick` wait up to ten seconds for Play on the requested page. The CLI checks the destination URL before clicking Play. Native Chrome control also checks the tab ID. A redirect to a different URL can prevent playback. If a click may already have happened, the CLI stops and reports the error. Check the player before retrying.

Rich Web Player playback details also require the browser to allow JavaScript from Apple Events. Safari exposes this in Settings > Developer. Dia must be launched with `--enable-applescript-javascript`; `web login --browser dia` adds the flag automatically when Dia is not already running. If Dia is already running without it, quit Dia and rerun the login command. Dia supports rich status inspection, but some versions refuse scripted playback actions; the CLI verifies those actions and recommends Safari or Chrome instead of reporting false success. Dia must expose the current navigation entry ID for playback verification. The CLI reads Dia’s player state before clicking and checks the same document again after the click handler returns. If the change is unclear, the CLI rechecks status for half a second without repeating the click. Other browser applications are best effort and may not expose a compatible AppleScript interface.

## Now playing

Use `now` as the main dashboard command:

```bash
pocketcastsctl now
pocketcastsctl now --interactive
pocketcastsctl now --watch --interval 3s
pocketcastsctl now --watch --max-updates 10
pocketcastsctl now --verify-auth
pocketcastsctl now --json
```

`now` merges a Web Player playback snapshot, local status, queue health, auth state, and next-action suggestions in one view. Web Player and local playback collection run concurrently with the API check. With `--verify-auth`, queue health and auth verification share one Up Next request and credential manager; successful authentication does not require a readable queue response. Watch mode reports positions observed from the player at each interval; it does not estimate progress between observations.

In v0.5.0, if stdout reports an error or a short write, `now` prints a
diagnostic on stderr and exits 1. Watch mode stops before the next refresh.
Interactive mode stops before prompting for a choice or running an action.
In v0.4.0, `now` can exit 0 with incomplete output, and `--interactive` can
still act on a choice supplied through stdin.

Sample output:

```text
POCKETCASTS NOW
========================================================================
Updated: 2026-02-13 22:39:30
Web    : PAUSED
Episode : Ep. 5 – A Deep Module
Podcast : Software Design Notes
Progress: 18:42 / 52:10 (35.9%)
Local  : STOPPED
Queue  : READY (4 items, 1 in progress) | next: Ep. 6 – On Being God
Auth   : CONFIGURED | source environment
------------------------------------------------------------------------
Recommended next actions:
  1. pocketcastsctl web toggle
  2. pocketcastsctl local pick --in-progress --recent
  3. pocketcastsctl queue api pick --recent
```

### Watch intervals and retries

Watch mode starts immediately and fetches fresh data on every update. The interval (default 5 seconds) includes collection and rendering time. Slow updates skip missed intervals without overlapping or catching up. Watch leaves at least half an interval idle and waits at least one interval from the latest request, including a retry or authenticated replay. A shorter interval increases API traffic. After a queue failure, watch waits a full interval after rendering and honors longer `Retry-After` delays. An invalid or ambiguous delay, or one over 20 seconds, stops watch with an error before another request. Press Ctrl-C to cancel.

`now --watch` checks the saved API session before each update. After `auth logout`, the next update shows `MISSING` and skips the queue request unless an environment token is still active. Watch stops if it cannot read the profile or the API base URL changes. Restart it to use the new endpoint.

Use `--max-updates N` to stop watch mode after N snapshots; `0` (the default) is unlimited.

`now` and `now --verify-auth` each have six seconds for the combined API check, including credential lookup and retries. See [Up Next read retries](queue.md#up-next-read-retries) for attempt limits. Verification retries HTTP 408, 429, and 5xx responses and recognized transient network errors, stopping when its deadline expires or the caller cancels. A 401 can trigger one token refresh and one authenticated replay. A failed refresh or replay ends the read, even for a transient error.

## Everyday shortcuts

Run `pocketcastsctl queue` to list Up Next. It accepts the same flags as
`queue api ls`, including `--search`, `--limit`, `--json`, `--plain` and `--raw`.
For group help use `queue --help` or `help queue`. The existing `queue ls`
still reads the Web Player tab.

| Task | Web Player | Local audio |
| --- | --- | --- |
| Play queue item 3 | `pocketcastsctl play 3` | `pocketcastsctl play --local 3` |
| Pause | `pocketcastsctl pause` | `pocketcastsctl pause --local` |
| Resume | `pocketcastsctl web play` | `pocketcastsctl resume` |
| Check status | `pocketcastsctl status` | `pocketcastsctl status --local` |
| Stop | — | `pocketcastsctl stop` |

`play`, `pause` and `status` default to the Web Player even when local audio is active.
Put `--local` immediately after the command to select local playback.
`next`, `prev` and `toggle` always target the Web Player.
Preview either route with `play 3 --dry-run` or `play --local 3 --dry-run`.
[Check the exit status](queue.md#browse-the-queue) before relying on a preview.
The longer `local`, `web` and `queue api` commands remain available.

## Continue listening

Preview unfinished episodes with `pocketcastsctl continue --dry-run`.
Choose one player. Run `pocketcastsctl continue` for the Web Player or
`pocketcastsctl continue --local` for local playback with `mpv`.

With the optional alias, use `pc continue`. The command checks live Up Next
for unfinished episodes with saved progress. One match starts immediately.
With several matches, enter the original queue number or press Enter to
cancel silently (exit 0). Invalid input lets you try again.

```text
Continue listening · Web Player

 2. Building Better Developer Tools
    Swift by Sundell · 38% played · 1h 13m left

 7. Designing for Everyone
    Design Details · Just started · 1h 12m left

Enter queue number (Enter to cancel) ›
```

Remaining time measures audio at normal speed, rounded to the nearest
minute. “Just started” means less than a minute played. If duration is
unknown, the picker shows elapsed time instead. Narrow terminals shorten
titles and podcast names first. Set `NO_COLOR=1` to disable styling.

The picker and interactive preview allow up to 500 ms for a batch lookup
of missing podcast names. Immediate playback uses cached names only.
Missing names never block playback.

Repeated entries share one choice. After selection the CLI checks the
episode and offset again, following the UUID if the episode moved. If it
left the queue, finished or lost its saved position, choose again from
the refreshed list, even if only one episode remains. Partial responses
and conflicting progress records prevent launch.

If the duration, playback status or saved position is invalid or conflicts
with another record, `continue` stops before starting a player and exits 1.
When it can identify the episode, the error gives its original Up Next
position. Run `pocketcastsctl queue` to find the episode, check its progress
in Pocket Casts, then retry with `pocketcastsctl continue --dry-run`.

`--dry-run` shows the destination and exact saved positions without
starting a player. Piped or redirected previews keep the compact format.
Without an interactive terminal, multiple matches print choices to stderr
and exit 2 unless previewing. No matches exit 1.

Up Next doesn't report when you last listened, so the
picker keeps queue order. Publication dates and time elapsed don't establish
listening order. [Listening History](https://support.pocketcasts.com/knowledge-base/view-and-manage-listening-history-features-limitations-and-faqs/)
is separate and limited on the web.

The Web Player handles its own synced position. For local listening,
`continue --local` requires `mpv` (`brew install mpv`) to start at the saved
offset. This uses Pocket Casts progress, which can differ from your last
local position. To unpause the existing local player, use `resume`.
Use `web play` to resume the current Web Player episode.

[All guides](../README.md#docs) · [Quick start](../README.md#quick-start)
