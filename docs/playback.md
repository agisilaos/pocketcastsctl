# Playback

> [v0.7.0 guide](https://github.com/agisilaos/pocketcastsctl/blob/v0.7.0/docs/playback.md) · Upgrading from [v0.6.0](../README.md#upgrading-from-v060), [v0.5.0](../README.md#upgrading-from-v050), [v0.4.0](../README.md#upgrading-from-v040), [v0.3.0](../README.md#upgrading-from-v030) or [v0.2.0](../README.md#upgrading-from-v020)

Use `pc play` on this Mac and `pc web play` in a browser. Each player operates independently. Examples use the [optional pc alias](../README.md#optional-pc-alias).

[Local playback](#local-playback) · [Web Player](#web-player) · [Now playing](#now-playing) · [Shortcuts](#everyday-shortcuts) · [Continue listening](#continue-listening)

## Local playback

Install `mpv` to start at a saved Pocket Casts position (`playedUpTo`).

```bash
brew install mpv
```

If `play` finds [one consistent saved position](queue.md#saved-playback-positions)
and `mpv` is missing, the command exits 1 and leaves playback unchanged.
Add `--from-start` to start over deliberately. In v0.3.0 a fallback player
could start from the beginning even when `--dry-run` showed a saved position.

With `mpv`, the displayed time is the requested position. The CLI cannot
confirm where audio actually started. Use `resume` to unpause an
existing player. [`continue`](#continue-listening) requires `mpv`.

```bash
pocketcastsctl play
pocketcastsctl play --from-start
pocketcastsctl play 3
pocketcastsctl play --from-start 3
pocketcastsctl pause
pocketcastsctl resume
pocketcastsctl stop
pocketcastsctl now --offline --json
```

### Mac bookmarks

With `mpv`, `pc play` and `pc continue` can use a position saved on this Mac. The CLI still reads Up Next to select an episode. **Local listening never updates Pocket Casts progress or changes Up Next.** The Web Player handles its own sync.

The CLI checks the account ID in the credential accepted for the queue request against the saved Keychain session and API endpoint. Without a match, or without full podcast and episode IDs, it skips Mac bookmarks. This includes environment tokens, opaque tokens and legacy headers. Local playback can still use a valid Pocket Casts position.

| Saved positions | Local playback |
| --- | --- |
| Neither source | Start at zero with `play`. Omit from `continue`. |
| One valid source | Use its position. |
| Same whole second | Resume without prompting. |
| Different whole seconds | Choose in a terminal. Enter cancels. Scripts exit 2 with both positions on stderr. |
| Explicit zero, unplayed or completed | Ignore the Mac bookmark. |
| `--from-start` | Ignore saved positions for this start. |

```text
Playback positions differ.
[1] This Mac      16:15
[2] Pocket Casts  5:25

Progress saves on this Mac only. Choose [1/2] or Enter to cancel:
```

If a Mac bookmark is damaged, the picker marks that episode unavailable. Other episodes remain selectable. Use `pc play 3 --from-start` to restart episode 3 without reading its bookmark.

A choice is checked again before launch. If the positions changed or a player is active, playback stays unchanged. Use `pc stop` before choosing a different position. Preview with `pc play 3 --dry-run` or `pc continue --dry-run`. Previews never start a player or write a bookmark.

The CLI loads a Lua script in mpv. It samples the observed position about once a second when duration is known. A sudden stop may lose the last interval. Reaching the end removes the bookmark. The native player and `afplay` cannot save progress. The bookmark holds only position and duration in milliseconds, inside a private `progress-*` directory beside the profile’s playback record. It persists across logout. Stop playback before deleting a bookmark.

### Players and streaming

Without `mpv`, the CLI can play from the beginning using the native player or `afplay`. When the system `afplay` is available, the native player can stream MP3, compatible M4A with AAC audio, and AAC-LC in ADTS frames through macOS Audio Queue Services. Fast-start files put playback metadata near the beginning. [`now --offline`](automation.md#output-modes) identifies the native player as `audioqueue` while playing or paused.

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

The player runs independently of the command that starts it. Local lifecycle commands are serialized across concurrent CLI processes, verify that a PID still refers to the player originally launched by pocketcastsctl, and observe the live process rather than trusting a saved paused flag. `stop` is idempotent and confirms termination before returning.

`play` allows up to two minutes for audio preparation. Within that time, the `afplay` fallback has up to one minute to download media. Once preparation finishes, `play` limits pre-launch lock acquisition and replacement work to five seconds.

Ctrl-C can cancel playback before the player launches. If the player has already launched, the CLI finishes saving its state or stops it before returning. Use `now --offline` to check and `stop` to end playback.

Existing version 1 records for `mpv` and `afplay` still work in the default profile. Native streams use version 2 so older CLIs will refuse to manage them. Stop a native stream before downgrading.

If the CLI finds a legacy PID-only record at the active state path, it discards the record and prints a warning. It cannot verify the process identity, so it leaves the player running. Downloaded `afplay` media is removed after stop or when a later lifecycle command reconciles naturally completed playback.

## Web Player

Sign in to the Web Player separately from the CLI.

```sh
pc web login --browser dia
pc web play 1 --dry-run
pc web play 1
pc web pause
pc web resume
pc web status
```

Use `pc web play --search Design` to choose interactively. If output fails after a click, check the player before retrying.

In a terminal, `pc web pause` prints `pause requested (web)` and `pc web resume` prints `resume requested (web)`. Use `pc web status` to check the result. Piped output keeps the browser’s control label.

### Status and browser selection

`pc web status` shows available title, podcast, position and duration. Use `--plain` for a single state line or `--json` for the full snapshot. Browser commands accept `--browser`. Only an explicit selection on `web login` saves a preference. Safari, Chrome and Dia have dedicated adapters.

If the player reports `No episode selected.`, choose an episode with `pc web play`. The plain and JSON state remains `no_episode`. If Chrome has no Pocket Casts tab, run `pc web login --browser chrome` to open one. Replace `pc` with `pocketcastsctl` if you use the full command name.

### Permissions and browser behavior

On macOS, the CLI sends Apple Events directly to Google Chrome. Other browsers use `osascript`, which also handles Chrome when native tab discovery is unavailable. macOS may ask for Automation permission to control your browser.

When a Chrome read finds no matching tab, the CLI checks again briefly. Two identical, fully loaded tab lists confirm the miss. Loading tabs, `about:blank` documents, and changing tab lists keep the longer retry window. The CLI can miss a tab that opens or starts navigating after the second check.

Before opening an episode, `pc web play` and `pc web continue` send its ID to `pca.st` in an anonymous HEAD request. The CLI checks the returned Pocket Casts page against the episode ID and any known podcast ID before navigating. If the link is missing or cannot be verified, the tab stays unchanged. Episodes marked private skip the lookup and cannot start this way. Use `--dry-run` to preview without looking up the link or controlling the browser.

After navigation, the CLI allows up to ten seconds to start and confirm playback. On the current Web Player page it matches the main heading to the selected title and checks the episode and podcast IDs in a direct link or transcript link. It uses the “Play episode” button beside the title and checks that the player is playing that episode. It never opens the transcript or uses the global Play button to start a selection. Native Chrome checks the tab ID and reuses the selected tab without reloading when its URL already matches the episode.

If the CLI cannot confirm playback, check `pc web status` before retrying. The click may have succeeded. To resume the episode already loaded in the player, use `pc web resume`.

Rich Web Player playback details also require the browser to allow JavaScript from Apple Events. Safari exposes this in Settings > Developer. Dia must be launched with `--enable-applescript-javascript`; `web login --browser dia` adds the flag automatically when Dia is not already running. If Dia is already running without it, quit Dia and rerun the login command. Dia supports rich status inspection, but some versions refuse scripted playback actions; the CLI verifies those actions and recommends Safari or Chrome instead of reporting false success. Dia must expose the current navigation entry ID for playback verification. For pause and resume, the CLI reads Dia’s player state before clicking and checks the same document again after the click handler returns. If the change is unclear, the CLI rechecks status for half a second without repeating the click. Other browser applications are best effort and may not expose a compatible AppleScript interface.

## Now playing

Use `now` as the main dashboard command:

```bash
pocketcastsctl now
pc now --watch
pc now --json
```

`now` shows local playback, queue health and session configuration. It never inspects browser tabs.
Use `pc web status` for the Web Player and `pc auth verify` for explicit verification.
If output fails, watch stops and exits 1.

### Watch intervals and retries

Watch mode starts immediately and fetches fresh data on every update. The interval (5 seconds) includes collection and rendering time. Slow updates skip missed intervals without overlapping or catching up. Watch leaves at least half an interval idle and waits at least one interval from the latest request, including a retry or authenticated replay. After a queue failure, watch waits a full interval after rendering and honors longer `Retry-After` delays. An invalid or ambiguous delay, or one over 20 seconds, stops watch with an error before another request. Press Ctrl-C to cancel.

`now --watch` checks the saved API session before each update. After `auth logout`, the next update shows sign-in guidance and skips the queue request unless an environment token is still active. Watch stops if it cannot read the profile or the API base URL changes. Restart it to use the new endpoint.


`now` has six seconds for the combined API check, including credential lookup and retries. See [Up Next read retries](queue.md#up-next-read-retries) for attempt limits. The queue read retries HTTP 408, 429, and 5xx responses and recognized transient network errors, stopping when its deadline expires or the caller cancels. A 401 can trigger one token refresh and one authenticated replay. A failed refresh or replay ends the read, even for a transient error.

## Everyday shortcuts

See the [command comparison](../README.md#everyday-commands). Use `pc now --offline` for offline local state, `pc now` for local state plus Up Next and `pc web status` for a browser.

## Continue listening

Preview unfinished episodes with `pc continue --dry-run` or `pc web continue --dry-run`.

With the optional alias, use `pc continue`. The command checks live Up Next
for unfinished episodes with saved progress. A single match starts immediately unless a position choice is needed.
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
`continue` requires `mpv` (`brew install mpv`) to start at the saved
offset. See [Mac bookmarks](#mac-bookmarks). To unpause the existing local player, use `resume`.
Use `web resume` to resume the current Web Player episode.

[All guides](../README.md#docs) · [Quick start](../README.md#quick-start)
