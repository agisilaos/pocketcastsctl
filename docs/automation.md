# Automation

> [v0.6.0 guide](https://github.com/agisilaos/pocketcastsctl/blob/v0.6.0/docs/automation.md) · Upgrading from [v0.5.0](../README.md#upgrading-from-v050), [v0.4.0](../README.md#upgrading-from-v040), [v0.3.0](../README.md#upgrading-from-v030) or [v0.2.0](../README.md#upgrading-from-v020)

[Output modes](#output-modes) · [Check setup](#check-setup) · [Queue output](#queue-output) · [Select one episode](#select-one-episode-for-a-preview) · [Queue previews](#interpret-queue-previews) · [Exit codes](#arguments-and-exit-codes) · [Compatibility aliases](#compatibility-aliases) · [Removed aliases](#removed-aliases)

## Searchable command help

Search command names, shortcuts and task descriptions without
loading your configuration or contacting Pocket Casts. All terms must
match. Words are case insensitive and can match part of a word. Terms
starting with `--` match a complete option from the synopsis or a leading
`--local` shortcut. The first argument after `help` selects the output
format. Later arguments are always search terms.

```bash
pocketcastsctl help --list "saved progress"
pocketcastsctl help --plain queue --dry-run
pocketcastsctl help --json --json
```

The last example returns commands whose synopsis includes `--json`.
Omit all terms for all runnable task topics. The directory excludes
`help`, `version` and groups that only show usage. Results use canonical command names
in alphabetical order. Plain output writes one name per line. JSON
returns an array with `command`, `summary`, `usage` and optional `aliases`.
No matches means exit 0 with no plain rows or an empty JSON array.
Use `pocketcastsctl help queue api play` for one command's syntax.

### Find a working example

Use `pocketcastsctl help --flags` to compare flag meanings across canonical
commands. Search by description, command words or one exact flag name.
For example, `pocketcastsctl help --flags queue --raw` distinguishes live
listings, change responses and compatibility flags. Each result groups
commands where the flag has the same effect. For combinations of flags
on one command, use `help --list`.

Run `pocketcastsctl help --examples` for annotated commands. Narrow the
results with `pocketcastsctl help --examples queue --dry-run` or
`pocketcastsctl help --examples --host`. Words match the task and example
text, and flags must appear in the example itself. Help never executes
the commands. Replace example titles, queue positions and file paths with
your own before running one.

For scripts, `help --json-flags` and `help --json-examples` accept the
same searches as their text versions. Both return arrays and use `[]`
for no matches. Each flag row includes `flag`, `description`, matching
`commands` and `takes_value`. Value options also include `value_hint`.
The hint is prose. Use the boolean to decide whether to prompt for a value.

Each example has a `task` and an `args` array of literal arguments,
excluding the executable. Values like `capture.har` are examples.
Inspect and adapt the arguments before running a command.

```bash
pocketcastsctl help --json-flags queue |
  jq -r '.[] | select(.takes_value) | [.flag, .value_hint] | @tsv'
pocketcastsctl help --json-examples --dry-run |
  jq -r '.[] | [.task, (.args | @sh)] | @tsv'
```

### Look up JSON fields offline

Look up help exports using the exact mode as a search term. To check
the stored configuration shape, include `--saved`. Session metadata
can include account identifiers and email even with headers masked.
The login, import, refresh and logout entries describe success output.
On failure check the exit code before relying on any fields.

```bash
pocketcastsctl help --fields help --json-flags
pocketcastsctl help --fields --json-examples
pocketcastsctl help --fields --saved
pocketcastsctl help --fields logout warning
```

`pocketcastsctl help --fields` lists jq paths for account and browser queues,
reorder previews, queue statistics, Web Player and local status, API session
status and verification, the dashboard, setup, Doctor and HAR reports. Search by command, field name, type or description. A question mark
after a type means the key can be absent. A question mark in a jq path
makes that step optional. A missing value differs from zero or false.

```bash
pocketcastsctl help --fields queue uuid
pocketcastsctl help --fields --dry-run removed
pocketcastsctl help --fields auth seconds
pocketcastsctl help --fields har variableKeys
pocketcastsctl help --fields now queue.status
pocketcastsctl help --fields doctor --list
pocketcastsctl help --fields setup api_verified
```

Check `.queue.status` before using `.queue.total` from `now --json`.
A failed lookup can also give zero. In a Doctor report, `.status` summarizes
the checks before repairs. Inspect `.applied_fixes[]?.status` separately
and check the exit code. For diagnosis, `doctor explain --list --json`
returns an array, while `doctor explain CODE --json` returns one object.

Quote a path when passing it to jq so the shell leaves brackets intact.
For example, `pocketcastsctl queue --json | jq -r '.[].podcast'` prints
podcast IDs. The guide reads no account data. Check actual output for
optional fields before using their values.

For scripts, `help --json-fields` takes the same terms and returns an
array of definitions, or `[]` on no match. Each definition lists the
`commands` sharing the field, the `options` identifying the report shape,
a jq `path`, a JSON `type` and a `description`. The boolean `optional`
means the key may be absent. `nullable` means an explicit JSON null
is possible. Options describe the output format only. Commands can
also require operands. The guide covers the reports above and never
executes a command. Search words match substrings in descriptions too.
For exact command selection, filter the `commands` array.

```bash
pocketcastsctl help --json-fields now |
  jq -r '.[] | select(.optional and (.commands | index("now"))) | .path'
pocketcastsctl help --json-fields --dry-run removed_uuids
```

## Trace configuration without printing values

`pocketcastsctl config sources` reads the selected file once. It does not create
a missing file, open Keychain, verify credentials or contact the API. A broken
file stops the report with exit 1. Check `config path` locally before sharing logs.

`source` shows the layer selected before command-specific flags. For the four
string settings, a nonempty environment variable wins over a nonempty saved
string, then defaults apply. Whitespace counts. `environment` names the variable
even when inactive. `--overrides` includes active variables even when there
is no saved setting, including a custom profile path. With no matches,
`--json` returns `[]` and `--jsonl` writes no lines.

`saved` reports file presence for `profile`. For stored settings, `absent`
includes null, `empty` marks an empty string or object with no populated
known fields, and `set` indicates a populated field. An empty headers map
still comes from the file. Derived settings use `n/a`. A `keychain` source
means a session key was selected. Use `auth status` to check availability.
A `queue_cache` environment source indicates opt-in, independent of cache hits.

```sh
pocketcastsctl config sources --overrides --columns setting,environment --header
pocketcastsctl config sources --setting credential --json
pocketcastsctl config sources --setting browser --columns source,saved --jsonl
```

## Output modes

Human queue listings, playback previews and dashboard rows collapse embedded
control characters and line separators in titles. Human configuration and
account summaries also keep individual fields on one line. For episode titles with
embedded whitespace, use `pocketcastsctl queue api ls --json`. Dashboard
and local status titles may have surrounding whitespace trimmed.

- Primary command output is written to `stdout`. Check the exit code before using redirected output. If output stops while you’re changing settings, check `pocketcastsctl config show --saved` before retrying a change.
- Diagnostics, warnings, prompts, and errors are written to `stderr`.
- For scripting:
  - Prefer `--json` where available for structured output.
  - Prefer `--plain` for stable tab/line-oriented output. In `auth`, `setup` and `doctor`, embedded tabs and line breaks in a field collapse to a space. Use `--json` to preserve them.
- Choose one output mode. API authentication commands reject `--json` and `--plain` together. For `local status`, `--json` takes precedence.
- Destructive safety checks (for example `queue api rm` without `--force` in non-interactive mode) fail with a non-zero exit code and error text on `stderr`.

When redirecting `alias` or `completion` output to a file, check the exit code
before loading the script. In v0.5.0, both commands exit 1 on a failed or
short write. In v0.4.0, they can exit 0 with a partial script.

| Command | Human | `--plain` | `--json` |
| --- | --- | --- | --- |
| `queue api periods` | publication groups | [period counts](#publication-periods-and-repeated-episodes) | array of periods |
| `queue api repeats` | repeated IDs and positions | [copy details](#publication-periods-and-repeated-episodes) | array of repeated episodes |
| `queue api shows` | podcast groups | [selectable counts](#compare-shows-in-up-next) | array of groups |
| `queue api stats` | labeled counts | metric and integer per line | [queue statistics](#summarize-up-next) |
| `queue api ls` | numbered episodes | tab-separated rows | [episode array](#queue-output) |
| `queue inspect` | offline metadata indicators | [counts and positions](#inspect-a-saved-queue) | total, matched and rows |
| `queue compare` | offline occurrence changes | [positions and metadata](#compare-saved-queues) | complete totals and a page of changes |
| `queue ls` | numbered Web Player episodes | tab-separated rows | Web Player queue items |
| `now` | dashboard with Web Player playback details | key/value lines | full snapshot object |
| `setup` | guided onboarding | key/value step report | structured step report |
| `doctor` | checklist | tab-separated checks | structured checks + counts |
| `doctor explain` | one explanation | code, title, description and fix | explanation object |
| `doctor explain --list` | matching codes and titles | one code per line | diagnostic array |
| `config sources` | setting origins without values | setting, source, saved, environment | array with descriptions |
| `har timeline` | occupied UTC windows | [traffic and sample statistics](troubleshooting.md#traffic-over-time) | time coverage, units and rows |
| `har measures` | timings and byte distributions | [measurement rows](troubleshooting.md#har-diagnostics) | measure, unit, grouping, totals and rows |
| `har compare` | two-capture differences | [counts and percentage points](troubleshooting.md#comparing-two-captures) | totals, matched counts and rows with follow-up checks |
| `har stats` | traffic indicators | [section, metric, count](troubleshooting.md#har-diagnostics) | metrics with definitions and totals |
| `har statuses` | exact response codes | [status rows](troubleshooting.md#har-diagnostics) | report with grouping flags and totals |
| `har hosts` | host response classes | [host rows](troubleshooting.md#har-diagnostics) | report with totals |
| `har summarize` | endpoints and counts | [endpoint rows](troubleshooting.md#har-diagnostics) | report with totals |
| `har graphql` | names and variable keys | [operation rows](troubleshooting.md#har-diagnostics) | report with totals |
| `web tabs` | URL list | one URL per row, embedded tabs and line breaks collapsed | JSON array preserving the original URLs |
| `auth login` | guided terminal login | status fields | structured result/error |
| `auth import-browser` | explicit session import | status fields | structured result/error |
| `auth refresh` | refresh result | status fields | structured result/error |
| `auth status` | checklist | key/value lines | status object |
| `auth verify` | checklist | key/value lines | verification object |
| `auth logout` | logout result/warning | status fields | structured result/warning |
| `web status` | single state line; `--details` adds snapshot rows | single state line; `--details` adds key/value rows | playback snapshot object |
| `local status` | human status line | key/value lines | `status`, plus `title` and `player` while playing or paused |

All three formats identify the player while playing or paused. Scripts that support v0.3.0 should treat `player` as optional.

## Check setup

`setup`, `setup run` and `setup verify` include `api_verified` in JSON and plain reports. It is true only when this invocation verified the API session. Skipped sign-in, a blocked check or failed verification gives false. Inspect `steps` for the reason. The `check` and `auth` subcommands omit this field.

In Bash, use `pipefail` so command failures stop the check. A malformed config file exits 1 before setup can write a report. Both skipped sign-in and a verified session with warnings can return `warn` and exit 0.

```bash
set -o pipefail
pocketcastsctl setup --json | jq -e '.api_verified == true' >/dev/null || exit 1
```

For scripts that also support v0.2.0, use the following check. It verifies the session once, then checks the response shape before printing the episode count. Stop before choosing an episode if the count is zero.

```bash
set -o pipefail
pocketcastsctl auth verify --json | jq -e '.verified == true' >/dev/null || exit 1
rows=$(pocketcastsctl queue api ls --json) || exit 1
printf '%s\n' "$rows" | jq -se '
  if length == 1 and (.[0] | type) == "array"
  then .[0] | length
  else error("Unexpected queue response") end'
```

Full setup can succeed when only Web Player automation is unavailable. Use `setup check` or `doctor` for strict [browser diagnostics](troubleshooting.md#setup). After verification, the full report suggests only `pocketcastsctl queue api ls`. Treat `next` as guidance and avoid executing its strings automatically.

If a configured Keychain session is unavailable, setup exits 1. A fresh setup with no saved session can still skip sign-in and exit 0. For `auth import-browser`, `auth.browser.verify_failed` means verification could not complete. Check connectivity before retrying the import.

## Session and dashboard results

For `now --json`, read `queue.status` before using the counts. Only `ready` and
`empty` establish a queue size. The numeric fields stay zero for `unauthorized`
and `unavailable`. With `--verify-auth`, the same response can verify the API
session and still contain an unreadable queue.

To print a verified queue count from a dashboard snapshot, check both states.
This Bash example with `jq` prints `0` for an empty queue and fails if either
check is inconclusive. Use a single snapshot because `--watch` requires human
output.

```bash
snapshot=$(pocketcastsctl now --verify-auth --json) || exit 1
printf '%s\n' "$snapshot" | jq -e '
  if .auth.status == "verified" and
     (.queue.status == "ready" or .queue.status == "empty")
  then .queue.total
  else error("Cannot confirm queue size") end'
```

A loaded session has `auth.status` set to `configured` until verification
reports `verified`, `unauthorized` or `unverified` (inconclusive).

- On v0.3.0, `missing` can also mean a lookup failed. Check `auth.error` before asking someone to sign in again.
- Since v0.4.0, `missing` means no credential is configured. A failed or interrupted lookup returns `unavailable`.

`auth status --json` can exit 0 even if a credential lookup fails. Check
`authorization_present`, `source` and any `error`. If `POCKETCASTS_ACCESS_TOKEN`
is set, the report describes that override.

If Doctor reports `doctor.auth.conflicting_headers`, remove the
conflicting Authorization entries in `api_headers`. Header names are
case-insensitive.

### Partial changes to a saved session

An auth command can exit 1 after changing saved credentials. Check `auth status`
before retrying. Since v0.4.0, JSON and plain `auth` error reports include
`persistence_outcome` for the cases below. v0.3.0 omits this field.

| Outcome | What happened |
| --- | --- |
| `install_credentials_incomplete`, `refresh_credentials_incomplete` | The refresh item was written or cleared on the active key. The access item write failed, so the pair may be inconsistent. Sign in again before relying on this session. |
| `install_metadata_failed`, `refresh_metadata_failed` | Credentials changed but the metadata update failed. |
| `install_durability_uncertain`, `refresh_durability_uncertain`, `logout_durability_uncertain` | The config was replaced but the final directory sync failed. |
| `install_cleanup_failed`, `logout_cleanup_failed` | The active session changed or was cleared but the previous Keychain item could not be removed. |

## Look up plain output

`help --values` compares choices for queue filters, periods, inspection and comparisons, HAR window widths, measures,
groups, ranks, comparison filters, ordering and statistics sections, and `config sources --setting`.
It runs offline. Search by command word, exact flag, value fragment or use
case. Words must all match the same row. The guide covers selected fixed
lists. For free-form arguments and other options, use `help --flags`.

```sh
pocketcastsctl help --values queue --occurrence
pocketcastsctl help --values --measure download
pocketcastsctl help --json-values --rank p9
```

`--json-values` returns an array ordered by flag then value. Each item
includes `flag`, `value`, `guidance` and the canonical `commands` that
accept the choice. No matches produce `[]`.

`help --layout` describes `--plain` output offline. Search by
command, field, description or format. Options match whole tokens.
Use `--columns` as a search term to find only selectable tables.

```bash
pocketcastsctl help --layout queue --columns
pocketcastsctl help --layout --details
pocketcastsctl help --layout setup step_N
pocketcastsctl help --json-layout --columns |
  jq -r '.[] | select(.command == "queue api ls") | .name'
```

The JSON export uses `[]` for no matches. Each entry has a canonical
`command`, output `options`, `format`, `name` and `description`.
Options identify a layout and can omit required operands. Reports
can include more than one layout. For instance, `doctor --fix --apply`
can append repair rows to the check rows. Check the second column
for `doctor_fix` before interpreting the third.

| Format | How to parse it |
| --- | --- |
| `table` | Split on tabs. `position` is one-based in the default order. Fields without a position require `--columns`. |
| `row` | Split on tabs using the fixed one-based `position`. These labels cannot be passed to `--columns`. |
| `keys` | Split each line at its first tab. Match by key, independent of order. Uppercase N denotes a one-based number. Some keys appear only on failure or when data is available. |
| `line` | Read the entire line as one value. The documented name is a label, absent from the output. |

Check the exit code before parsing. For example, `web status --plain`
prints just the state, while `--details` switches to keyed lines. A usage
error may exit before any report is available.

## Export JSON Lines

Use `help --layout --jsonl` for the supported reports, including
`queue inspect`, `queue compare` and `config sources`. Add `--jsonl` to write one
compact object per table row. It uses the same
display values and default columns as `--plain`. Use `--columns` to
select keys. Key order is unspecified. Omit `--header` and other output
modes. This writes rows individually after loading the snapshot or capture.
Check the exit code before relying on the complete export.

```bash
pocketcastsctl queue --jsonl --columns position,uuid,podcast,title
pocketcastsctl queue api shows --jsonl --top 5
pocketcastsctl har statuses capture.har --jsonl --columns status,count
pocketcastsctl help --layout --jsonl graphql
pocketcastsctl help --json-layout --jsonl queue
```

Use `--json` for original queue title separators or HAR report totals.
JSON Lines keeps display IDs and HTTP status codes as strings, positions
and counts as numbers, and hints and variable keys as arrays. An unnamed
GraphQL row has a null count. Empty text cells are empty strings.
Empty reports write no lines. A Web Player queue miss still exits 1.

With `--jsonl` as a layout search term, the format is `jsonl` and
`value_type` gives each key’s type. A `position` marks a default field.
Fields without a position require `--columns`.

## Select tab-separated columns

`--columns` selects a comma-separated list in the requested
order. Use `--columns` with either `--plain` (the default for selected
columns) or `--jsonl`. These modes are mutually exclusive. `--header`
adds the names as the first row and requires plain output. Omit `--raw`,
`--count` and `--json`. Names are case sensitive. Empty, unknown and duplicate names
are errors. Run `pocketcastsctl help --flags --columns` to see the choices.

```bash
pocketcastsctl queue --columns uuid,title,podcast --header
pocketcastsctl queue api ls --columns published,position --limit 5
pocketcastsctl queue ls --columns href
pocketcastsctl har hosts capture.har --columns host,client_error,server_error --header
pocketcastsctl har summarize capture.har --columns path,hints
pocketcastsctl har graphql capture.har --columns operation,variables
```

Queue `id` can be abbreviated. Use `uuid` for full episode IDs and
`podcast` for `--show-id`. `published` retains the publication time,
while `date` shows up to ten characters. The API queue and HAR reports
can print just a header when no rows match. The Web Player listing still
exits 1 with no output on a miss. HAR hints and variable names remain
JSON arrays in one cell. Projection changes neither grouping nor ordering,
so two rows can look identical if you omit the fields that distinguish them.

## Queue output

Use `queue api ls --json` for episode objects. A recognized empty queue produces `[]` and exits 0. Stop there if the array is empty. With no episode to select, `local play 1 --dry-run` exits 2. On v0.2.0, tabs or line breaks in titles can split plain output into extra fields or rows.

**Plain listings.** Each parsed episode occupies one line with tab-separated fields.

| Command | Fields in order |
|---|---|
| `queue --plain` or `queue api ls --plain` | Position, title, episode ID, publication date |
| `queue ls --plain` (Web Player) | Position, title, link |

A missing date leaves the fourth field empty, including the tab before it. Within a field, each run of tabs, carriage returns and line feeds becomes one space. Ordinary internal spaces and Unicode text are preserved by the formatter. Use `--json` to retain embedded separators in episode titles.

**JSON changes in v0.3.0.** Both `queue --json` and `queue api ls --json` write an episode array on success, including `[]` when no episodes match. If the CLI cannot parse the queue, it exits 1, leaves stdout empty and prints a diagnostic and recovery hint to stderr. Invalid arguments exit 2.

If your script used the fallback payload, switch to `queue api ls --raw` to inspect the response. Human-readable and `--plain` listings can display malformed JSON or unknown payloads for inspection. They reject incomplete or conflicting queues.

JSON Lines always disables the fallback. For plain output,
`--columns` or `--header` disables it too. An unreadable API queue exits 1 with empty stdout. A valid empty
queue exits 0 and prints only the header if requested. Selected `uuid` and
`podcast` values omit surrounding whitespace.

Filtered `--plain` rows keep original queue positions and ambiguous short IDs expand to full UUIDs. Use `index:N` for a displayed position or `id:UUID` for a stable episode reference. See [selector migration](queue.md#select-an-episode-by-title-or-id) for filtered result numbers.

In Bash or Zsh, enable `pipefail` so that a failed queue command also fails the pipeline.

```bash
set -o pipefail
pocketcastsctl queue --json | jq -r '.[].title'
```

**Supporting v0.2.0.** On that version, `queue api ls --json` can exit 0 with malformed JSON or an unexpected object. Keep the shape check if you support that version.

```bash
set -o pipefail
pocketcastsctl queue api ls --json |
  jq -r 'if type == "array" then .[].title else error("Unexpected queue response") end'
```

### Select one episode for a preview

The API listing includes `uuid`, `title`, `podcast`, `published` and `url`.
The URL can point to private audio. Select only the fields you need before
saving or sharing output. To print IDs and titles with embedded tabs and
newlines escaped, use Bash and jq.

```bash
set -o pipefail
pocketcastsctl queue --json | jq -r '.[] | [.uuid, .title] | @tsv'
```

Search runs before the limit. To detect ambiguous matches, request up to two
results. A limit of one would hide a second match. The script below stops on
zero or multiple matches and uses the full ID for a fresh playback preview.

```bash
set -o pipefail
episode_id=$(pocketcastsctl queue --search "Design" --limit 2 --json |
  jq -er 'if length == 1 then .[0].uuid else error("Expected one episode") end') || exit 1
pocketcastsctl play "id:$episode_id" --dry-run
```

A filtered JSON array has no queue position field. Its first element can
come from anywhere in Up Next. For a specific occurrence of a repeated
episode, check the original position in `queue --plain` and use `index:N`.

Two listing details matter when switching commands.

- `queue api ls --raw` returns the unfiltered response even with `--search`
  or `--limit`. Filters cannot narrow the data that goes into a raw export.
- `queue ls --json` reads visible Web Player links. With no matches it exits
  1 and leaves stdout empty. The API listing returns `[]` and exits 0.

### Filter and page a queue

`queue` and `queue api ls` accept `--show-id` with a full podcast
UUID from the `podcast` field of `queue --json`. The comparison ignores case.
Skip entries with an empty podcast ID. An explicitly blank `--show-id` exits 2.
Add `--in-progress` for a saved position or `--unplayed` for no saved
position. Conflicting positions are excluded from both. These filters use
the same Up Next snapshot as the listing. Omit `--raw` when paging or
filtering by podcast or progress.

Both account listings and `queue ls` (visible Web Player links) apply
filters first, skip `--offset` matches, then apply `--limit`. Numbered
rows keep their original positions. Each invocation observes a snapshot,
so edits between pages can cause gaps or repeats.

```bash
pocketcastsctl queue --in-progress --count
pocketcastsctl queue --search news --offset 10 --limit 10 --json
pocketcastsctl queue ls --search news --count
```

Use `--count` alone as the output mode to print the number of matches
on the page. A successful empty result prints `0`, including for `queue ls`.
An unreadable API queue exits 1 with no count. Omit both paging flags to
count all matches.

### Inspect queue entries in context

Select `progress` to distinguish `unplayed`, `in_progress` and
`conflict`. `saved_seconds` is blank in plain output and null in JSON Lines
unless the snapshot has an undisputed saved position. `has_audio` only
checks for a nonblank URL. It does not test the audio or expose the URL.

```bash
pocketcastsctl queue --columns position,progress,saved_seconds,has_audio --header
pocketcastsctl queue --columns position,uuid,occurrences,is_repeat --jsonl
pocketcastsctl queue --columns first_position,last_position,show_entries --limit 5
```

These occurrence and show counts always use the full snapshot. Filtering
and paging affect which entries appear. An entry on the first displayed
row can still have `is_repeat` set if a previous occurrence was skipped.
`first_position` and `last_position` locate the episode across Up Next.
`show_entries` is blank or null for a missing podcast ID. Use
`queue api shows` for group counts restricted to the current page.

Select `published_day`, `published_month`, `published_year`, `published_quarter`,
`published_week`, `published_weekday` or `published_hour` for UTC components.
The ISO week-year can differ from the calendar year. Date-only values leave
the hour blank. `publication_state` distinguishes missing and invalid values.
`is_first`, `is_last`, `is_duplicate`, `repeat_span` and `position_from_end` use
the whole queue. `has_show` checks for a podcast ID. `has_time` indicates a parsed publication timestamp with a time of day.

## Filter by publication, copies or audio

Account listings and queue summaries accept these filters before
`--offset` and `--limit`. Omit `--raw`. Browser listings and playback selectors
do not take these flags.

- `--since 2026-01-01 --before 2026-02-01` includes January in UTC. The start
  is inclusive and the end exclusive. Bounds exclude absent and invalid dates.
  Calendar dates use UTC midnight. Timestamps use RFC3339 with a time zone.
- `--publication dated` accepts a parsed date. `missing` selects blank text
  and `invalid` selects nonblank text that fails to parse.
- `--audio present` checks for a nonblank audio URL. `missing` selects the
  remaining entries. Neither option fetches audio.
- `--occurrence unique` selects IDs seen once in the entire snapshot.
  `duplicate` selects every copy of a repeated ID. `repeat` skips the first
  copy. `first` and `last` each keep one position per ID, including singletons.
  These positions are determined before other filters. A title search can
  therefore exclude the first occurrence even when a later copy matches.

## Inspect a saved queue

Use `queue inspect` with one successful `queue --json` export. It accepts
the [same arrays as queue compare](#compare-saved-queues), including `[]`.
The inspection runs offline, with no account, configuration or media access.
The input may contain signed links and episode titles. Keep it private.
Reports contain fixed labels, counts and positions, with no original IDs,
titles, dates or addresses.

```bash
pocketcastsctl queue inspect saved.json --min-count 1
pocketcastsctl queue inspect saved.json --area consistency --samples 3 --header
pocketcastsctl queue inspect --stdin --metric date_invalid --json < saved.json
pocketcastsctl queue inspect saved.json --area format --top 5 --columns metric,count,percent --jsonl
pocketcastsctl help --values --metric title
```

Each indicator counts occurrences once, and indicators can overlap.
For `[A, B, A]`, `repeated_id` counts both occurrences of A, while
`extra_copy` and `separated_copy` count only position 3. Positions start
at one in this file. A filtered export may differ from live Up Next.
`--show-id` limits counted rows while retaining full-file context for
neighbor comparisons, shared metadata and occurrence totals.

Use `--area` to select an indicator family or `--metric` for one name.
When supplying both, choose a metric from that area.

- `episode` and `show` describe repeated IDs, returns and consecutive runs.
  Episode and podcast IDs ignore case and outer whitespace.
- `consistency` flags every copy of an ID when its title, audio link,
  publication text or podcast association differs across copies. A change
  in signed parameters counts as a link difference. Shared audio addresses
  ignore outer whitespace. Shared titles use lowercase and collapsed whitespace.
- `title` checks formatting and compares adjacent normalized titles.
- `publication` compares adjacent usable dates in UTC. Missing or invalid
  neighbors break the comparison. A calendar date alone has no time of day.
- `audio` describes parsed address components. `format` checks the decoded
  path suffix ignoring case, query and fragment. Neither establishes
  reachability, actual file type or playback support.

`--min-count` filters indicators before `--top` ranks them by count.
Ties keep catalog order. Zero for either option disables it. JSON includes
`total`, `matched` and `rows`. Each percentage uses the matched occurrence
count. With zero matches it is null. First and last positions are null for
a zero count. Plain output uses empty cells for nulls. `--samples N` keeps
up to N matching positions per metric in file order. The default is an
empty array. Select `description` with `--columns` for the indicator definition.

## Compare saved queues

Save two successful `pocketcastsctl queue --json` outputs at different times
using distinct private files. Each can include signed audio addresses and
listening information. Use the same selection both times. An export filtered
with `--search` or `--limit` describes only that selection. File positions
start at 1 and can differ from live Up Next positions. Never use them as
current queue indices without checking the live queue.

`queue compare` reads both arrays offline. It skips configuration, account
access and playback. It prints no IDs, titles, dates or audio addresses.
Use the episode arrays from `queue --json` or `queue api ls --json`.
Each row needs exactly one of each of the string fields `uuid`, `podcast`, `published`, `title` and
`url` with a nonblank episode ID. Empty arrays are valid. Raw responses,
Web Player lists and projected JSON Lines are unsuitable. A read or data
error exits 1 before output. Invalid options exit 2.

```bash
pocketcastsctl queue compare --baseline before.json after.json --kind changed
pocketcastsctl queue compare --baseline before.json after.json --kind reordered --sort-by rank --limit 10 --json
pocketcastsctl queue compare --baseline before.json --stdin --kind extra-copy --header < after.json
pocketcastsctl queue compare --baseline before.json after.json --kind metadata --columns old_position,new_position,changes --jsonl
```

The first occurrence of an episode ID pairs with the first in the other
export, the second with the second, and so on. IDs ignore case and outer
whitespace. A surplus occurrence is added or removed. The pairing cannot
tell which physical copy was removed or whether someone moved an episode.

For example, `[A, B, A]` becoming `[X, A, B, A]` gives each retained entry
a `shift` of +1 and a `rank_shift` of zero. Rank excludes additions and
removals. A negative shift means earlier. `--kind displaced` selects position
changes with unchanged retained rank. `--kind reordered` selects changes
in retained rank, including entries at the same absolute position.

- `changes` lists changed title, audio URL, podcast association and
  publication fields on pairs. Text comparisons are exact except for podcast
  IDs. A refreshed signed URL counts as an edit. No audio link is fetched.
- `--kind changed` includes additions, removals and pairs with position,
  rank or metadata changes. Copy counts and show sizes provide context only.
  `--show-id` accepts a match on either side. A positive `--min-shift`
  excludes unpaired entries and requires that absolute position shift.
- Current order followed by removals is the default. `--sort-by baseline`
  puts additions last. Magnitude sorts use descending absolute differences,
  breaking ties in default order. Missing shifts sort last.
  `--offset` and `--limit` apply after sorting.
- JSON totals cover both entire exports. `matched` counts filtered rows
  before paging. `rows` contains the requested page. Plain output uses
  blanks for unavailable numbers and booleans. JSON uses null. The default
  columns include `changes` as a JSON array, even in plain output.

Use `help --values --kind` to choose a filter, `help --layout queue compare`
to select columns and `help --fields queue compare` for summary definitions.

## Publication periods and repeated episodes

Both reports use the same read-only snapshot policy as `queue api stats`.
They group the selected page after filtering and paging. The default order
follows the first original position. `--min-count` filters by matching entries
per group. A positive `--top` ranks the largest groups first, with ties in
original order. `--json` returns an array, empty when nothing qualifies.
Use `--header` for the full column list or `--columns` for a smaller export.

```bash
pocketcastsctl queue api periods --period year --columns period,total,unplayed --header
pocketcastsctl queue api repeats --columns positions,longest_run,largest_gap --jsonl
```

`periods` uses the publication date, not the date added to Up Next.
The default is `month`. Choose `year`, `quarter`, `week` (ISO), `day`, `weekday`
or `hour` with `--period`. Times use UTC. `weekday` and `hour` combine all
dates. The `missing` and `invalid` groups retain unusable dates. `date_only`
holds calendar dates in hourly reports. Each period counts distinct episodes
independently, so a repeated ID with different dates can appear in two groups.

`repeats` lists an ID only if at least two copies remain on the page.
A filter or page boundary can hide a copy. For a full inventory omit all
filters and pagination. `--occurrence duplicate` on the regular listing
instead returns individual matching rows for IDs repeated anywhere in the
snapshot. `positions` contains one-based original positions as a JSON array,
including in a TSV cell. For positions 2, 3 and 7, `adjacent_pairs` is 1,
`longest_run` is 2 and `largest_gap` is 3. Title, audio URL and publication variants
count distinct trimmed nonblank strings. Progress describes the episode ID
across the snapshot. Omit `uuid` with `--columns` to avoid printing IDs.
Neither report removes or reorders episodes.

## Compare shows in Up Next

`queue api shows` reads one snapshot under the same cache policy
as `queue api stats`. It groups by podcast ID without fetching podcast names
or printing episode titles. IDs ignore case and outer whitespace. Each group
uses its first matching spelling. Missing IDs form one group with a blank
`podcast` value, excluded from the distinct show count in `stats`.

```bash
pocketcastsctl queue api shows --top 5
pocketcastsctl queue api shows --unplayed --min-count 2 --columns podcast,total --header
pocketcastsctl queue api shows --search news --limit 20 --json
```

Filtering and paging apply to entries before grouping. Counts include repeats
unless marked unique. Episode uniqueness is local to each group. Position
numbers refer to the original queue. Groups follow first appearance unless
`--top N` ranks them by descending entry count with first appearance breaking
ties. `--min-count` applies before ranking. Zero disables each option.
No matches produce `[]` in JSON or no plain rows beyond any requested header.
Use `help --layout shows --columns` for the default column order.

## Summarize Up Next

`queue api stats` reads one Up Next snapshot with the same
display cache policy and filters as `queue api ls`. The report contains
only numbers and labels. It omits episode titles, IDs and audio URLs.

```bash
pocketcastsctl queue api stats
pocketcastsctl queue api stats --search news --limit 20 --json
pocketcastsctl queue api stats --in-progress --plain
```

All counts describe the selected page. `total` includes repeats, while
`unique_episodes` counts each episode ID once. `repeated_entries` measures
extra occurrences on that page. It can differ from a preview of deduplication
across the whole queue. Each occurrence contributes to exactly one of
`in_progress`, `unplayed` or `conflicting_progress`. Unlike the dashboard,
these counts include repeats.

`first_position` and `last_position` are one-based positions in Up Next.
An empty selection returns zero for every metric. An unreadable queue fails
without a report. Plain output uses the JSON keys followed by a tab and an
integer. Run `pocketcastsctl help --fields stats` for the complete list.

### Interpret queue previews

For a nonempty queue, check the number of repeated occurrences without
changing Up Next. This prints zero if all episodes are unique.

```bash
set -o pipefail
pocketcastsctl queue api dedupe --dry-run --json |
  jq -e '.current_count - .target_count'
```

For `move` and `bump`, read the one-based `from_index` and `to_index` along
with `changed`. Moving between identical adjacent entries can leave the queue
unchanged even when the indexes differ. A JSON dry run always uses the preview
fields. A successful reorder command without `--dry-run` returns the smaller
`status: "no-op"` JSON result when `--json` is set.

Both add and removal previews read a fresh, complete Up Next list without writing.
Piped `queue api rm --dry-run` prints one full UUID per line after validation.
Missing or repeated targets fail the entire preview. Use `--raw` for the
server response to a write. Interactive confirmation checks are separate
reads and never retry a write.

## Arguments and exit codes

Since v0.4.0, if stdout returns an error or a short write for JSON
or a raw queue response, the CLI reports the failure on stderr and exits 1.
An auth usage error keeps exit status 2. If a downstream program closes a
pipe, `SIGPIPE` can terminate the CLI before it prints a diagnostic.

In v0.5.0, the same checks apply to `--plain`. In v0.4.0, plain reports
can exit 0 with missing or partial output. Use `--json` on that release
when your script needs to detect write failures. In Bash, use `set -o pipefail`
to catch failures in a pipeline. If a partial result could trigger a change,
write to a temporary file and check the command’s exit status before using it.

In v0.5.0, `config path`, `version` and `--version` also report a failed or
short write on stderr and exit 1. Check the exit status before using the
value. In v0.4.0, these commands can exit 0 with missing or partial output.

In v0.5.0, `queue api pick --no-play` and `queue api rm --dry-run` stop
at the first failed or short UUID write, report it on stderr and exit 1.
Discard the entire result on failure. The picker starts no playback and
the preview sends no removal request, even with `--force`. In v0.4.0,
either command can exit 0 with incomplete UUID output.

On v0.3.0, some commands can exit 0 even when output is missing or incomplete.
Check the exit status and validate the JSON before using it. A change can
succeed even if its output fails. Before retrying, check `pocketcastsctl queue`,
`pocketcastsctl auth status` or `pocketcastsctl config show --saved` as appropriate.

`help` topics must match a complete command topic, such as `help auth login`
or `help queue api rm`. Unknown topics and extra trailing words return exit
status 2, with a diagnostic on stderr and root help on stdout.

Command flags may appear before or after positional arguments, including safety
flags such as `queue api rm <episode-uuid> --dry-run`. Use `--` to end flag
parsing when an argument begins with a dash. The shortcut selector `--local`
must immediately follow `play`, `pause` or `status` to choose the playback source.

If a flag is missing its value, check the example at the end of stderr.
For example, `now --watch --interval 5` needs a unit such as `5s`.
Use `--watch=false` to turn a switch off. A separate `false` is an operand.
These hints do not retry the command. An invalid flag value still exits 2.

Help and invalid arguments do not perform local playback actions.

See [setup exit codes](troubleshooting.md#setup) and [queue safety](queue.md#queue-safety) for command-specific behavior.

## Compatibility aliases

Use `help setup` for onboarding and `help queue api rm` for removal.
Explicit help topics also accept the aliases below without warnings.

| Alias | Preferred command | Direct invocation |
|---|---|---|
| `start` | `setup` | Warns once on stderr |
| `getting-started` | `setup` | Warns once on stderr |
| `queue api remove` | `queue api rm` | No alias warning |

For example, `pocketcastsctl help queue api remove` shows the same usage as
`pocketcastsctl help queue api rm`. Neither command changes Up Next.

## Removed aliases

Replace these commands in scripts and shell aliases.
The old names now return exit status 2.

| Removed | Replacement |
|---|---|
| `ls` | `queue api ls` |
| `pick` | `queue api pick` |
| `rm` | `queue api rm` |
| `login` | `auth login` |
| `auth sync` | `auth import-browser --browser <name>` |
| `auth tabs` | `web tabs` |
| `auth clear` | `auth logout` |

[All guides](../README.md#docs) · [Quick start](../README.md#quick-start)
