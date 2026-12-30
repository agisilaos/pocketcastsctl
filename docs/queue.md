# Up Next

> [v0.6.0 guide](https://github.com/agisilaos/pocketcastsctl/blob/v0.6.0/docs/queue.md) · Upgrading from [v0.5.0](../README.md#upgrading-from-v050), [v0.4.0](../README.md#upgrading-from-v040), [v0.3.0](../README.md#upgrading-from-v030) or [v0.2.0](../README.md#upgrading-from-v020)

Browse, search and manage your Pocket Casts queue.

[Browse](#browse-the-queue) · [Pick an episode](#choose-an-episode-interactively) · [Play](#play-by-position) · [Queue safety](#queue-safety) · [Remove](#remove-episodes) · [Add](#add-an-episode)

## Browse the queue

Run `pocketcastsctl queue api shows --top 5` to see which podcasts have the most entries. Use `pocketcastsctl queue --occurrence repeat --columns position,title,uuid` to find repeated episodes. See [filters and paging](automation.md#filter-and-page-a-queue) and [queue statistics](automation.md#summarize-up-next).

This path calls Pocket Casts’ private API (`up_next/list`, `up_next/play_next`, and `up_next/remove`) with the active API session.

If Up Next is empty, add an episode in Pocket Casts and run `pocketcastsctl queue` again. Human listings distinguish an empty queue from a search with no matches. Both produce `[]` in JSON and zero rows in plain output. Once an episode is listed, use its number with `play --local` for this Mac or `play` for a signed-in Web Player tab.

```bash
pocketcastsctl auth verify
pocketcastsctl queue
pocketcastsctl play 1 --dry-run
pocketcastsctl queue api pick --in-progress --recent --no-play
pocketcastsctl queue api bump 5 --dry-run
pocketcastsctl queue api move 5 2 --dry-run
pocketcastsctl queue api dedupe --dry-run
```

In v0.5.0, if a playback, `continue` or queue reorder preview fails to write
its full output, the CLI reports the error on stderr and exits 1. Discard
the partial preview. These dry runs never start playback or change Up Next.

Search results keep the original queue positions. If you see a match at position 7, preview it with `index:7`. In v0.2.0, filtered results were numbered from 1. See [how to migrate selectors](#select-an-episode-by-title-or-id).

```bash
pocketcastsctl queue --search "Design"
pocketcastsctl play index:7 --search "Design" --dry-run
```

## Read the Web Player tab

`queue ls` reads visible episode links from the current Pocket Casts tab and prints them. Use numbers from `pocketcastsctl queue` for playback. Web Player link numbers refer only to the visible links.

```bash
pocketcastsctl queue ls
pocketcastsctl queue ls --search "Design" --limit 5
pocketcastsctl queue ls --json
```

Use `--search` for a title and choose at most one output format, `--json` or `--plain`. Extra positional arguments and conflicting formats now exit 2 before any browser checks. The CLI writes the diagnostic to stderr and leaves stdout empty. Earlier versions ignored extra arguments and preferred JSON when both formats were enabled.

## Choose an episode interactively

In the numbered picker, press Enter without a number to cancel. The prompt
identifies the player or asks for the episode ID selection. Local choices
show whether they start from the beginning or resume at a saved position.
Use `local pick --from-start` to ignore progress.

Use the arrow keys to select an episode in `fzf`. If `fzf` is unavailable or fails, the CLI falls back to a numbered prompt. Pressing Escape or Ctrl-C in `fzf` cancels the command without opening the fallback prompt.

With `queue api pick --no-play`, stdout contains only the selected UUID.
The fallback menu and prompt go to stderr. Both pickers keep
each episode on one line even when its title contains line breaks.

In v0.5.0, if the numbered menu or prompt cannot be written in full,
`queue api pick` and `local pick` stop before reading your choice.
They print no UUID and start no playback.

Time spent choosing an episode or confirming
removal does not count against the [next operation’s time limit](#up-next-read-retries).

Picker filters:

- `--recent`: sort episodes by publish time (newest first)
- `--unplayed`: only episodes without saved progress
- `--in-progress`: only episodes with saved progress

These are available on both `queue api pick` and `local pick`.

## Play by position

In a terminal, `play 1 --dry-run` shows the Web Player target and position.
`play --local 1 --dry-run` shows the start time and any mpv requirement.
A missing audio URL exits 1 for local previews. Neither preview starts audio.

```bash
pocketcastsctl queue api ls
pocketcastsctl queue api play 3
```

## Queue safety

In a terminal, run `pocketcastsctl queue api rm` without IDs to pick one episode. Use `--dry-run` to preview. The CLI checks the selected ID against a fresh list before asking for confirmation. Press Enter at the confirmation to cancel. Scripts and forced removals require explicit IDs.

Pass each episode UUID as a separate argument to `queue api rm`. A quoted list with embedded line breaks exits 2 before preview or confirmation. A removal preview checks every full UUID against a fresh Up Next list before printing any matches.

**Queue reordering is preview-only.** Clearing and rebuilding Up Next can lose entries if a request fails. Other reorder methods can overwrite edits from another device. When `bump`, `move`, or `dedupe` would change the queue, the command exits with status 1 before sending any changes. Use `--dry-run` to preview the change.

If the queue already matches the request, the CLI sends no changes and
prints `no changes needed` by default. In v0.5.0, a failed or partial write
of that message exits 1 with a diagnostic on stderr. In v0.4.0, the command
can exit 0 with missing or incomplete output.

The [Up Next sync experiments](research/queue-sync.md) show how two successful requests can still lose an edit.

For these three commands, use `--dry-run --json` for a machine-readable preview. The CLI accepts `--raw` for compatibility. It has no effect on the output and cannot be combined with `--json`. The separate `queue api ls --raw` command still prints the original list response.

Previews and no-op checks require a complete, direct queue response. Custom API base URLs can include a path prefix. Up Next requests reject redirects and base URLs with queries or fragments because they can route a POST to the wrong endpoint.

Numeric selectors address a specific queue occurrence. A UUID selector addresses
the first occurrence of that episode. The `dedupe` preview keeps the first
occurrence and lists later occurrences using their original capitalization.
The preview treats UUIDs that differ only by case as duplicates.

For a recognized empty queue, `queue api ls --json` prints `[]`, the plain listing prints no items, and `now` reports the queue as empty. Playback and reorder commands report a parse failure if they cannot read the queue.

[JSON listings](automation.md#queue-output) report a parse failure with exit status 1 and empty stdout. Human-readable and `--plain` listings can still display malformed JSON or an unknown response with no readable episodes for inspection. Use `queue api ls --raw` for the original response.

Queue listings, playback, pickers and reorder previews require one complete
Up Next list. Partial HTTP responses, malformed queue entries, competing queue
arrays, duplicate JSON keys and conflicting episode IDs cannot establish
reliable positions. If a response contains only episode metadata, the CLI
cannot infer queue order.
The CLI exits 1 in these cases before printing positions or starting playback.

### Saved playback positions

Local playback and picker filters match episode IDs regardless of case and
ignore records with conflicting IDs. They distinguish three cases.

- With no positive saved position, the episode matches `--unplayed`.
- With one consistent positive position, it matches `--in-progress` and local playback can resume there.
- When positive positions disagree, neither filter includes the episode. Local playback starts from the beginning.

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
or gives the number of episodes removed. Use `--raw` for the server response.
If verification fails, check Up Next before retrying. Forced removal skips
these checks.

> [!WARNING]
> Keep `--dry-run` for the preview. Check the episode before removing that flag.
> `--force` skips confirmation and is required for non-interactive removal.
> `--no-input` disables prompts. By itself it cannot authorize a removal.

```bash
pocketcastsctl queue api rm --dry-run EPISODE_UUID
```

Replace `EPISODE_UUID` with a full UUID from `queue api ls --json`. In an interactive terminal, the CLI asks for confirmation by default. Type `y` or `yes` and press Enter. If input ends before Enter, the CLI aborts without sending the removal request.

In v0.5.0, if the CLI cannot write the entire confirmation prompt to stderr,
it stops without reading your answer or sending a removal request.
If stderr accepts another write, the CLI explains why it stopped.

## Add an episode

> [!WARNING]
> Without `--dry-run` this command changes Up Next immediately. Check the episode details first.
> When using individual flags, quote multiword titles, for example
> `--title "First Episode"`. On v0.3.0 an unquoted title can be cut short and
> sent to the server. v0.4.0 rejects extra arguments before sending the request.

Preview with `pocketcastsctl queue api add --dry-run --uuid EPISODE_UUID`.
The preview checks for existing copies and shows any title you supplied.
An interactive add checks the resulting position without claiming a new copy.

Choose either individual episode flags or `--episode-json`. Both require a
nonblank UUID. You can use `--raw` with either input format.

Supply the episode fields for “Play Next” with `--episode-json` using this template.

```bash
pocketcastsctl queue api add --episode-json '{"uuid":"...","podcast":"...","published":"...","title":"...","url":"..."}'
```

## Up Next read retries

The table shows upper bounds for Up Next reads in v0.5.0.
Each read shares one deadline across any credential lookup it needs,
requests and backoff. An earlier caller deadline takes precedence.
A token refresh and its replay count as part of one list attempt.

| Up Next read | Time limit | Maximum list attempts | Initial backoff |
| --- | ---: | ---: | ---: |
| Queue listing, selection, reorder preview and `continue` | 15 s | 3 | 200 ms |
| `local play` and `local pick` | 20 s | 1 | — |
| `now` | 6 s | 1 | — |
| `now --verify-auth` | 6 s | 2 | 150 ms |
| `auth verify`, setup verification and doctor verification | 8 s | 3 | 200 ms |

Full Doctor allows up to five seconds for its local credential check before
the eight-second API verification window starts. Verification reuses that
session. Individual HTTP requests can time out sooner.

Up Next reads in `queue api` allow up to three attempts. A dropped connection gets one quick retry after 25 ms. If that fails, the final attempt retains the original recovery window. HTTP 408, 429, and 5xx responses use longer backoff. A valid `Retry-After` can extend the wait. If it is ambiguous or exceeds the remaining budget, the CLI returns the server error. A 401 with a `Retry-After` header stops without refreshing. Other permanent failures stop immediately, regardless of the diagnostic text. These retries never repeat a queue mutation or a playback action.

## Optional cache for repeated reads

By default each command fetches a fresh queue. On macOS and Linux, set `POCKETCASTS_UP_NEXT_CACHE=1` to let repeated listings and one-shot dashboards reuse a queue for up to five seconds from the start of the request.

```bash
POCKETCASTS_UP_NEXT_CACHE=1 pocketcastsctl queue api ls
POCKETCASTS_UP_NEXT_CACHE=1 pocketcastsctl queue api ls --search news
POCKETCASTS_UP_NEXT_CACHE=1 pocketcastsctl now
```

Listings and dashboards use separate snapshots. Edits on another device or a server-side session revocation can take up to five seconds to appear. Unset the variable for a live read. Raw output, watch and interactive modes, auth checks, pickers, playback, reorder previews and mutations always use live data. A displayed index may change before you play it.

Each read resolves credentials normally. Snapshots are encrypted and bound to the active credential, API endpoint, request headers and config profile. Two private files under `pocketcastsctl-upnext-v1` in the user cache directory can remain on disk after expiry. Hits never extend the deadline. The CLI invalidates snapshots on queue writes, session changes and rejected credentials. Missing, unsafe, corrupt or expired entries fall back to the API. Only complete, recognized lists up to 2 MiB with compatible HTTP caching directives are eligible.

## Select an episode by title or ID

```bash
pocketcastsctl queue --search "Design"
pocketcastsctl play "Design Engineering" --dry-run
pocketcastsctl play --local "Design Engineering"
pocketcastsctl play "title:1984"
```

Quote multiword titles. Both players prefer a case-insensitive exact title,
then a substring. For multiple matches, choose a displayed queue position
in the terminal or press Enter to cancel. Dry runs and redirected commands
report ambiguous matches without prompting or starting playback.

Filtered listings keep original queue positions. Use `play index:7 --search Design`
to require that queue position 7 matches, or `play --local index:7` for local
playback. Both players and their pickers require a complete Up Next response
with an explicit queue. Metadata alone cannot establish which episodes belong
to the queue.

**Migrating scripts from v0.2.0** — Filtered text and `--plain` listings now
print the original position in column one. With `play --search`, a bare number
still selects a search result unless it also labels a different matching queue
position. This applies even when the same episode appears twice.

For example, if the matches are at positions 2 and 3, `play 1 --search Design`
selects position 2. `play 2 --search Design` exits with status 2 because it could
mean either position. Use `index:2` or `index:3` to choose explicitly.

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

`queue api ls` shows the podcast beside the episode at 90 columns or more.
The podcast column grows with the longest visible show name, up to 40% of
the space shared with episode titles. In narrower windows the podcast,
short ID and date move to a second line, where show names can use the
space left by the ID and date.
Very narrow windows drop the date first, then the ID. Long names and titles
end in an ellipsis. Filtered listings retain original queue positions. When a short ID
could match another episode or a queue position, the listing uses the full ID
if space permits.

After search and limit, the terminal listing makes at most one extra request to
`/user/episodes` for missing names. The lookup reuses the queue read’s credential
and never triggers a token refresh. It has a three-second timeout.
Unresolved shows display as `Unknown podcast`. For `queue`, redirected output, `--plain`,
`--json` and `--raw` skip this lookup and keep their existing formats.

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
