# Up Next

> [v0.7.0 guide](https://github.com/agisilaos/pocketcastsctl/blob/v0.7.0/docs/queue.md) · Upgrading from [v0.6.0](../README.md#upgrading-from-v060), [v0.5.0](../README.md#upgrading-from-v050), [v0.4.0](../README.md#upgrading-from-v040), [v0.3.0](../README.md#upgrading-from-v030) or [v0.2.0](../README.md#upgrading-from-v020)

Browse, search and manage your Pocket Casts queue.

[Browse](#browse-the-queue) · [Pick an episode](#choose-an-episode-interactively) · [Play](#play-by-position) · [Queue safety](#queue-safety) · [Remove](#remove-episodes) · [Add](#add-an-episode)

## Browse the queue

If you haven't signed in, `pocketcastsctl queue` suggests running `pocketcastsctl setup` on stderr and exits with status 1. It leaves stdout empty and makes no Up Next request.

Run `pocketcastsctl queue shows --top 5` to see which podcasts have the most entries. See [filters and paging](automation.md#filter-and-page-a-queue) and [queue statistics](automation.md#summarize-up-next).

This path calls Pocket Casts’ private API (`up_next/list`, `up_next/play_next`, and `up_next/remove`) with the active API session.

If Up Next is empty, add an episode in Pocket Casts and run `pocketcastsctl queue` again. Human listings distinguish an empty queue from a search with no matches. Both produce `[]` in JSON and zero rows in plain output. Once an episode is listed, use its number with `play` for this Mac or `web play` for a signed-in Web Player tab.

```bash
pocketcastsctl auth verify
pocketcastsctl queue
pocketcastsctl play 1 --dry-run
pc play --search Design
```

In v0.5.0, if a playback or `continue` preview fails to write
its full output, the CLI reports the error on stderr and exits 1. Discard
the partial preview. These dry runs never start playback or change Up Next.

Search results keep the original queue positions. If you see a match at position 7, preview it with `index:7`. In v0.2.0, filtered results were numbered from 1. See [how to migrate selectors](#select-an-episode-by-title-or-id).

```bash
pocketcastsctl queue --search "Design"
pocketcastsctl play index:7 --dry-run
```

## Choose an episode interactively

Use `pc play` for this Mac or `pc web play` for the browser. Both open a picker when you omit the episode in a terminal. Use `--search` to narrow titles. The picker keeps original queue numbers even after filtering. Selecting an episode starts playback. In the numbered picker, enter another number after a typo or press Enter to cancel silently. Cancellation exits 0.

For previews, supply an episode instead of a filter. For example, run `pc queue --search Design`, then `pc play 7 --dry-run` if the episode is at position 7. A failed menu write stops selection. Use `pc play --from-start` to ignore progress. For filters and episode IDs, use `pc queue --json`.

## Play by position

In a terminal, `web play 1 --dry-run` shows the Web Player target and position.
`play 1 --dry-run` shows the start time and any mpv requirement.
If an episode has no audio URL, the local preview exits 1 and suggests a
Web Player preview at the same queue position. For example, use
`pocketcastsctl web play 2 --dry-run` for episode 2. Neither preview starts audio.

```bash
pocketcastsctl queue
pocketcastsctl play 3
```

## Queue safety

In a terminal, run `pocketcastsctl queue rm` without IDs to pick one episode. Use `--dry-run` to preview. The CLI checks the selected ID against a fresh list before asking for confirmation. Press Enter at the confirmation to cancel. Scripts and forced removals require explicit IDs.

Pass each episode UUID as a separate argument to `queue rm`. A quoted list with embedded line breaks exits 2 before preview or confirmation. A removal preview checks every full UUID against a fresh Up Next list before printing any matches.

The [Up Next sync experiments](research/queue-sync.md) show how two successful requests can still lose an edit.

Previews require a complete, direct queue response. Custom API base URLs can include a path prefix. Up Next requests reject redirects and base URLs with queries or fragments because they can route a POST to the wrong endpoint.

For a recognized empty queue, `queue --json` prints `[]`, the plain listing prints no items, and `now` reports the queue as empty. Playback commands report a parse failure if they cannot read the queue.

[JSON listings](automation.md#queue-output) report a parse failure with exit status 1 and empty stdout. Human-readable and `--plain` listings can still display malformed JSON or an unknown response with no readable episodes for inspection.

Queue listings, playback, and pickers require one complete
Up Next list. Partial HTTP responses, malformed queue entries, competing queue
arrays, duplicate JSON keys and conflicting episode IDs cannot establish
reliable positions. If a response contains only episode metadata, the CLI
cannot infer queue order.
The CLI exits 1 in these cases before printing positions or starting playback.

### Saved playback positions

Queue filters reflect Pocket Casts progress only. [Mac bookmarks](playback.md#mac-bookmarks) can also appear in `pc continue`. Local playback and queue filters match episode IDs regardless of case and
ignore records with conflicting IDs. They distinguish three cases.

- With no positive saved position, the episode matches `--unplayed`.
- With one consistent positive position, it matches `--in-progress` and local playback can resume there.
- When positive positions disagree, neither filter includes the episode. A bound local session rejects inconsistent progress. Use `--from-start` to restart deliberately.

The CLI checks for conflicting positive positions both within a single
record and across records for the same episode. It compares fractional
positions before rounding down to whole seconds.

Automatic `continue` rejects conflicting IDs or saved positions, including a
zero position that disagrees with a positive one for the same episode.

## Remove episodes

A preview or confirmation checks a fresh list and shows the position and title
in the terminal. Use each full UUID once. Missing or ambiguous matches stop
the operation. After an interactive removal the CLI checks the list again.
Once every selected UUID is absent, the confirmation names the episode
or gives the number of episodes removed.
If verification fails, check Up Next before retrying. Forced removal skips
these checks.

> [!WARNING]
> Keep `--dry-run` for the preview. Check the episode before removing that flag.
> `--force` skips confirmation and is required for non-interactive removal.

```bash
pocketcastsctl queue rm --dry-run EPISODE_UUID
```

Replace `EPISODE_UUID` with a full UUID from `queue --json`. In an interactive terminal, the CLI asks for confirmation by default. Type `y` or `yes` and press Enter. If input ends before Enter, the CLI aborts without sending the removal request.

In v0.5.0, if the CLI cannot write the entire confirmation prompt to stderr,
it stops without reading your answer or sending a removal request.
If stderr accepts another write, the CLI explains why it stopped.

## Add an episode

> [!WARNING]
> Without `--dry-run` this command changes Up Next immediately. Check the episode details first.

Preview with `pocketcastsctl queue add --dry-run EPISODE_UUID`.
The preview checks for existing copies and shows any title you supplied.
An interactive add checks the resulting position without claiming a new copy.

Pass one full episode UUID or use `--episode-json` with a full UUID and optional metadata.

Supply the episode fields for “Play Next” with `--episode-json` using this template.

```bash
pocketcastsctl queue add --episode-json '{"uuid":"...","podcast":"...","published":"...","title":"...","url":"..."}'
```

## Up Next read retries

The table shows upper bounds for Up Next reads in v0.5.0.
Each read shares one deadline across any credential lookup it needs,
requests and backoff. An earlier caller deadline takes precedence.
A token refresh and its replay count as part of one list attempt.

| Up Next read | Time limit | Maximum list attempts | Initial backoff |
| --- | ---: | ---: | ---: |
| Queue listing, selection and `continue` | 15 s | 3 | 200 ms |
| `play` and `web play` | 20 s | 1 | — |
| `now` | 6 s | 1 | — |
| `auth verify`, setup verification and doctor verification | 8 s | 3 | 200 ms |

Full Doctor allows up to five seconds for its local credential check before
the eight-second API verification window starts. Verification reuses that
session. Individual HTTP requests can time out sooner.

Up Next reads in `queue` allow up to three attempts. A dropped connection gets one quick retry after 25 ms. If that fails, the final attempt retains the original recovery window. HTTP 408, 429, and 5xx responses use longer backoff. A valid `Retry-After` can extend the wait. If it is ambiguous or exceeds the remaining budget, the CLI returns the server error. A 401 with a `Retry-After` header stops without refreshing. Other permanent failures stop immediately, regardless of the diagnostic text. These retries never repeat a queue mutation or a playback action.

## Optional cache for repeated reads

By default each command fetches a fresh queue. On macOS and Linux, set `POCKETCASTS_UP_NEXT_CACHE=1` to let repeated listings and one-shot dashboards reuse a queue for up to five seconds from the start of the request.

```bash
POCKETCASTS_UP_NEXT_CACHE=1 pocketcastsctl queue
POCKETCASTS_UP_NEXT_CACHE=1 pocketcastsctl queue --search news
POCKETCASTS_UP_NEXT_CACHE=1 pocketcastsctl now
```

Listings and dashboards use separate snapshots. Edits on another device or a server-side session revocation can take up to five seconds to appear. Unset the variable for a live read. Watch mode, auth checks, pickers, playback and mutations always use live data. A displayed index may change before you play it.

Each read resolves credentials normally. Snapshots are encrypted and bound to the active credential, API endpoint, request headers and config profile. Two private files under `pocketcastsctl-upnext-v1` in the user cache directory can remain on disk after expiry. Hits never extend the deadline. The CLI invalidates snapshots on queue writes, session changes and rejected credentials. Missing, unsafe, corrupt or expired entries fall back to the API. Only complete, recognized lists up to 2 MiB with compatible HTTP caching directives are eligible.

## Select an episode by title or ID

```bash
pocketcastsctl queue --search "Design"
pocketcastsctl play "Design Engineering" --dry-run
pocketcastsctl play "Design Engineering"
pocketcastsctl play "title:1984"
```

Quote multiword titles. Both players prefer a case-insensitive exact title,
then a substring. For multiple matches, choose a displayed queue position
in the terminal or press Enter to cancel. Dry runs and redirected commands
report ambiguous matches without prompting or starting playback.

Filtered listings keep original queue positions. Use `pc play index:7` or `pc web play index:7` for the seventh queue item. Both require a complete Up Next response.

Queue positions can change between commands. For automation, pass
`id:<uuid>` using the full UUID from `queue --json` when possible. A UUID or
unique prefix selects the first occurrence of that episode. Prefixes must be
unique across the entire queue, even with `--search`. The API listing expands
ambiguous short IDs to full UUIDs, so allow variable-length IDs in `--plain`.

Eight or more digits never fall back to a position. Use `id:1234` for a short
numeric prefix. Hexadecimal input such as `cafe` is reserved for IDs even if
the episode leaves the queue. Use `title:cafe` or `title:1984` to search for
an ID-like or numeric title. Queue edits do not accept titles.

## Podcast names in the terminal

In a terminal, the `pc queue` heading shows the total number of episodes.
If filters or paging hide episodes, it shows the visible count out of the
full queue, for example `Up Next · 7 of 43 episodes`. An empty queue
displays `Up Next is empty.`

Each entry shows the original Up Next position and episode
title, followed by the podcast and publication date on a second line.
Long titles and names end in an ellipsis. Very narrow windows omit the date.
Set `NO_COLOR=1` to disable bold titles and dimmed details.

Dates use Today, Yesterday and 2–6 days ago, then month and day.
Dates outside the current year include the year. Timestamps use your local
time zone. A date without a time keeps its original calendar day.
Missing or unreadable dates are omitted.

Use `pc queue --json` for full episode IDs. Redirected output and
`--plain` keep their IDs and numeric dates.

After search and limit, the terminal listing makes at most one extra request to
`/user/episodes` for missing names. The lookup reuses the queue read’s credential
and never triggers a token refresh. It has a three-second timeout.
Unresolved shows display as `Unknown podcast`. Redirected output, `--plain` and
`--json` skip this lookup.

On macOS and Linux, the CLI caches podcast IDs and names for up to 24 hours
per entry in an encrypted `podcast-names` file under `pocketcastsctl-upnext-v1`
in the user cache directory. This is separate from the optional queue cache.
If HTTP headers require revalidation or allow less than 24 hours of reuse,
the CLI displays the returned names without saving them.
Switching profiles, endpoints or credentials (including token refresh) can
require a fresh lookup. Expired entries can remain on disk until replacement.

Both caches bind their location and profile when the operation starts. A client
with a cookie jar or custom transport bypasses both caches because its account
headers can change after lookup. Queue invalidation clears listing and dashboard
entries in the current cache directory, leaving podcast names intact.

[All guides](../README.md#docs) · [Quick start](../README.md#quick-start)
