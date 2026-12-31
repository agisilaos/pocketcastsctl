# Automation

> [v0.7.0 guide](https://github.com/agisilaos/pocketcastsctl/blob/v0.7.0/docs/automation.md) · Upgrading from [v0.6.0](../README.md#upgrading-from-v060), [v0.5.0](../README.md#upgrading-from-v050), [v0.4.0](../README.md#upgrading-from-v040), [v0.3.0](../README.md#upgrading-from-v030) or [v0.2.0](../README.md#upgrading-from-v020)

[Output modes](#output-modes) · [Check setup](#check-setup) · [Queue output](#queue-output) · [Select one episode](#select-one-episode-for-a-preview) · [Queue previews](#interpret-queue-previews) · [Exit codes](#arguments-and-exit-codes) · [Removed aliases](#removed-aliases)

## Searchable command help

Search command names, shortcuts and task descriptions without
loading your configuration or contacting Pocket Casts. All terms must
match. Words are case insensitive and can match part of a word. Terms
starting with `--` match a complete option from the synopsis. The first argument after `help` selects the output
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
returns an array with `command`, `summary` and `usage`.
No matches means exit 0 with no plain rows or an empty JSON array.
Use `pocketcastsctl help play` for one command's syntax.

### Check what a command can do

Add `plan.all` to read prerequisites, possible effects and follow-up
advice. Help does not inspect your machine, contact the API or run the
command. The notes describe the command across its modes. Adding a flag
filters by availability and does not simulate that combination.

```bash
pocketcastsctl help --list plan.all cmd.queue.rm
pocketcastsctl help --plain plan.playback --dry-run
pocketcastsctl help --json plan.session |
  jq -r '.[] | [.command, .plan.before, .plan.effect] | @tsv'
```

Select one topic with `plan.session`, `plan.settings`, `plan.queue`,
`plan.playback`, `plan.diagnostics` or `plan.shell`. These groups describe
the main task. Account reads can still refresh credentials and command
output can contain private information. Search words also match the plan
text when a plan selector is present.

`cmd.queue` selects just the listing. Separate subcommands with dots,
as in `cmd.queue.shows`. Exact command searches also work without plans.
Use canonical names and at most one distinct selector of each kind.
Plain output keeps one name per line. Only plan searches add the JSON
`plan` object with `topic`, `before`, `effect` and an optional `check`.
Review suggested steps before running them.

### Find a working example

Use `pocketcastsctl help --flags` to compare flag meanings across canonical
commands. Search by description, command words or one exact flag name.
For example, `pocketcastsctl help --flags --force` groups
commands where the flag has the same effect. `help --list` finds commands
that offer multiple flags, even when those flags cannot be combined.

Use `cmd.` and the exact command path, with dots between words, to check
one command. For example, `cmd.queue` excludes subcommands.

```bash
pocketcastsctl help --flags cmd.queue --jsonl
pocketcastsctl help --flags cmd.play --from-start
pocketcastsctl help --json-flags cmd.queue.shows |
  jq -r '.[] | [.flag, ((.conflicts // []) | join(" "))] | @tsv'
```

An exact lookup includes `conflicts` when another active flag is incompatible
and `condition` for selected prerequisites, value rules and precedence.
For example, `now --offline` cannot be combined with `--watch`. The list describes
pairwise exclusions from shell completion. Missing conflicts do not guarantee
a valid invocation. Check values and required arguments separately. Search
one flag at a time. These lookups never run the target command.

Run `pocketcastsctl help --examples` for annotated commands. Narrow the
results with `pocketcastsctl help --examples queue --dry-run` or
`pocketcastsctl help --examples --columns`. Words match the task and example
text, and flags must appear in the example itself. Help never executes
the commands. Replace example titles, queue positions and file paths with
your own before running one.

To search by invocation, use `cmd.queue` for listings or `cmd.queue.shows`
for grouped results. Use `column.id` to require an explicit `id` selection
in `--columns`. It excludes `uuid` and implicit defaults. Tab completion
offers both kinds of selectors. Combine them with ordinary search terms
in either example format.

```bash
pocketcastsctl help --examples cmd.queue column.id
pocketcastsctl help --json-examples cmd.queue.shows column.total --header
pocketcastsctl help --examples cmd.doctor.explain timeout
```

For scripts, `help --json-flags` and `help --json-examples` accept the
same searches as their text versions. Both return arrays and use `[]`
for no matches. Each flag row includes `flag`, `description`, matching
`commands` and `takes_value`. Value options also include `value_hint`.
The hint is prose. Use the boolean to decide whether to prompt for a value.

Each example has a `task` and an `args` array of literal arguments,
excluding the executable.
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
queue statistics, Web Player and local status, API session
status and verification, the dashboard, setup and Doctor. Search by command, field name, type or description. A question mark
after a type means the key can be absent. A question mark in a jq path
makes that step optional. A missing value differs from zero or false.

```bash
pocketcastsctl help --fields queue uuid
pocketcastsctl help --fields web status position
pocketcastsctl help --fields auth seconds
pocketcastsctl help --fields now queue.status
pocketcastsctl help --fields doctor --list
pocketcastsctl help --fields setup api_verified
```

Check `.queue.status` before using `.queue.total` from `now --json`.
A failed lookup can also give zero. In a Doctor report, `.status` summarizes
the checks. Use the exit code to detect failures.
For diagnosis, `doctor explain --list --json`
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
Use `cmd.queue` to select fields for exactly that command or
`cmd.queue.shows` for the grouped report. Shared fields still list every
command using the same definition. `key.status` matches the final key of
a path, including nested status keys. Add a path to narrow it further.

```bash
pocketcastsctl help --json-fields now |
  jq -r '.[] | select(.optional and (.commands | index("now"))) | .path'
pocketcastsctl help --json-fields web status position
```

### Validate a whole report

Use `help --schema` to export a JSON Schema for a validator, or save
`help --jq-errors` as a jq program. Both run offline. Try a broken
queue entry without connecting to an account.

```sh
pocketcastsctl help --schema cmd.queue
pocketcastsctl help --jq-errors cmd.queue > queue-check.jq
printf '%s\n' '[{"title":42}]' | jq -f queue-check.jq
```

Look for `"path": [0, "title"]`. The first entry has a number where
a string belongs. Each diagnostic lists a path, expected types and
the actual type or `missing`. Paths start at `[]` and use zero-based
array indexes. Values stay out of the diagnostics. A matching document
produces `[]`. jq can exit successfully even if the array contains errors.

Use one exact command. The default format is `--json`. Include `--saved`
for `cmd.config.show`, `--list` for the Doctor explanation catalog or
the specific help mode for another directory.

```sh
pocketcastsctl help --schema cmd.config.show --saved
pocketcastsctl help --schema cmd.doctor.explain --list
pocketcastsctl help --schema cmd.help --json-fields
pocketcastsctl help --jq-errors cmd.queue --jsonl key.uuid key.saved_seconds > row-check.jq
printf '%s\n' '{"uuid":"example","saved_seconds":null}' | jq -f row-check.jq
```

For JSON Lines, match `--columns` with one `key.` per column. Omit
keys for the default columns. jq emits one result per input row.
To fail on any reported issue, enable `pipefail` in Bash or Zsh and
pipe the results to `jq -ne 'all(inputs; length == 0)'`. An empty
stream passes. Check the producer separately if rows are required.

Both formats check documented types and required keys, allow extra
properties and skip absent optional branches. They do not validate
undocumented array contents, status meanings or command success.

### Generate synthetic reports

Use `help --fixture` to try a parser without accessing your account
or running the selected command. Match the [report and options](#validate-a-whole-report)
you plan to consume. Each documented key is present, including optional
ones. Arrays have one element. Free-form maps are empty. Placeholder
values exercise JSON types only. Dates, IDs, URLs, totals and status
combinations can be unrealistic.

```sh
pocketcastsctl help --fixture cmd.doctor | jq '.checks[0]'
pocketcastsctl help --fixture cmd.queue --jsonl key.title key.saved_seconds
```

The second command prints one compact row. Omit the keys to use the
default columns. Use `help --invalid-fixtures` with the same selectors
for a JSON array of cases, even when the input shape is a JSON Lines row.
Each `input` changes one field to null or, if null is allowed, to a
different unsupported type. Its `issue` gives the expected diagnostic,
including the zero-based path. In an empty directory, check a
consumer against every case.

```sh
pocketcastsctl help --python-errors cmd.doctor > check_doctor.py
pocketcastsctl help --invalid-fixtures cmd.doctor > cases.json
python3 - <<'PY'
import json
from check_doctor import issues

with open("cases.json") as source:
    for case in json.load(source):
        if issues(case["input"]) != [case["issue"]]:
            raise SystemExit(f"Unexpected result at {case['issue']['path']}")
print("All cases matched")
PY
```

To test missing keys
or empty lists, remove a key or replace an array in the original fixture.

### Check parsed JSON in Python or JavaScript

Generate a module once for the exact report and options you consume.
The module needs no packages or network access. The
[generated types](#generate-python-and-typescript-types) help an editor
check your code. Call `issues(value)` at runtime to check the data itself.

Try a JSON Lines row with a missing ID and a boolean in a numeric field.
Use a fresh directory so the examples do not replace your files.

```sh
pocketcastsctl help --python-errors cmd.queue --jsonl key.uuid key.saved_seconds > episode_check.py
python3 - <<'PY'
import json
from episode_check import issues

print(issues(json.loads('{"saved_seconds":false}')))
PY
```

In Node.js 18 or later, save the ES module with the `.mjs` extension.

```sh
pocketcastsctl help --js-errors cmd.queue --jsonl key.uuid key.saved_seconds > episode_check.mjs
node --input-type=module <<'JS'
import { issues } from "./episode_check.mjs"
console.log(issues(JSON.parse('{"saved_seconds":false}')))
JS
```

Both results identify `saved_seconds` as `boolean` and `uuid` as
`missing`. With `{"uuid":"example","saved_seconds":null}` the result
is `[]`. Check the result length explicitly in JavaScript.

Pass the default decoded value from `json.loads` or `JSON.parse`.
Handle parse errors separately. Call once per line for JSON Lines
or once for the entire array for `cmd.queue --json`. Diagnostics follow
[the jq rules](#validate-a-whole-report), including paths and type names.
Extra keys are ignored and may still hold private data. A successful
check does not make the original report safe to share.

### Mask a copy in Python or JavaScript

The [validator modules above](#check-parsed-json-in-python-or-javascript)
also export `mask(value)`. Pass a parsed report or one decoded JSON Lines
row. The result is a new object or array. Your input still contains the
original values, so log only the copy. Try the modules generated above.

```sh
python3 - <<'PY'
from episode_check import mask

row = {"uuid": "example", "saved_seconds": None, "extra": "omit"}
print(mask(row))
PY
node --input-type=module <<'JS'
import { mask } from "./episode_check.mjs"

const row = {uuid: "example", saved_seconds: null, extra: "omit"}
console.log(mask(row))
JS
```

Both copies omit `extra`, blank the ID and preserve the null position.
The [jq masking rules](#keep-nested-fields-or-mask-their-values) also
apply here. Review the copy before sharing. List lengths, which fields
are present and where nulls occur can still reveal information.

On a shape mismatch, Python raises `ValueError` and JavaScript throws
`TypeError`. Neither returns a partial copy. Use `issues(value)` for
paths and expected types. Regenerate older modules to add `mask`.

### Keep nested fields or mask their values

Use `help --jq-pick` when a consumer needs only documented keys but
expects the original nesting. It keeps **actual values**, including
the entire contents of free-form maps and lists without an item schema.
Treat the result as private.

Use `help --jq-mask` to troubleshoot a report’s structure. It replaces
strings with `""`, numbers with `0` and booleans with `false`. It empties
free-form maps such as saved headers and replaces each item in a list
without an item schema with `""`. Null stays null. Review before sharing.
Which keys appear, which values are null and how many entries a list
contains can still reveal information.

Try both filters in an empty directory on the same JSON Lines row.

```sh
pocketcastsctl help --jq-pick cmd.queue --jsonl key.title key.saved_seconds > keep.jq
pocketcastsctl help --jq-mask cmd.queue --jsonl key.title key.saved_seconds > mask.jq
row='{"title":"Intro","saved_seconds":42,"position":1}'
printf '%s\n' "$row" | jq -c -f keep.jq
printf '%s\n' "$row" | jq -c -f mask.jq
```

Both omit `position`. The first keeps `"Intro"` and `42`. The second
emits `{"saved_seconds":0,"title":""}`. Omit the `key.` selectors for
the default columns. For a whole report, use its exact options, such
as `cmd.now --offline` for local status.

Both filters keep array order and omit absent optional fields. They
[check the shape](#validate-a-whole-report) before emitting each document.
Use [jq 1.7 or later](https://github.com/jqlang/jq/releases/tag/jq-1.7)
for streams. A missing required key or wrong type stops the filter with
exit code 5. Older jq versions can continue with the next input.
Earlier rows may already have been written. Check jq’s exit code and use
`help --jq-errors` to locate the problem. Keep parser diagnostics private.

### Turn reports into rows with jq or SQLite

Generate a jq filter or a read-only SQLite query for the
[report and options](#validate-a-whole-report) you saved. Both export
actual field values. Keep results private, especially account details
and signed audio URLs. Check the producer and validate the shape first.

```sh
pocketcastsctl help --jq-rows cmd.now > dashboard.jq
printf '%s\n' '{"queue":{"total":0}}' |
  jq -c -f dashboard.jq | jq '.["queue.total"]'
```

This fragment gives `0`. Each input object yields one row. An array
report such as `cmd.queue` yields one row per record in input order.
Use `jq -c -f` for one output line per row. For JSON Lines input, match
the selected columns with `--jsonl` and one `key.` per column.

```sh
pocketcastsctl help --sqlite cmd.queue --jsonl key.position key.has_audio > episode.sql
```

Bind one JSON document or one JSON Lines row as text to `:report`
using SQLite with JSON functions. Here is a Python example.

```python
import sqlite3
from pathlib import Path

sql = Path("episode.sql").read_text()
db = sqlite3.connect(":memory:")
row = '{"position":3,"has_audio":false}'
print(db.execute(sql, {"report": row}).fetchone())  # (3, 0)
```

The queries use literal dotted column names. A missing field and
explicit null both produce null. SQLite returns booleans as 0 or 1
and lists as JSON text. Object columns such as `auth.count` count
direct keys. Lists of records produce a count and parallel lists.
For example, `checks[].hint` has one entry per check, with null for
a missing hint. The jq filter rejects non-record rows. The SQL query
selects only objects with the expected top-level container and can
skip malformed rows. Neither checks the full input schema.

### Compare reports without printing values

Generate a jq program offline, then give jq exactly two JSON values.
Use `-n` so the program can read the entire stream. This example checks
two saved dashboard fragments.

```sh
pocketcastsctl help --jq-diff cmd.now > changes.jq
printf '%s\n' '{"queue":{"total":3}}' '{"queue":{"total":4}}' |
  jq -n -f changes.jq
```

The result is `[{"path":["queue","total"],"change":"changed"}]`.
`added` and `removed` describe presence, so adding a key with a null
value still counts. An unchanged pair returns `[]`. To compare files,
run `jq -n -f changes.jq before.json after.json`. jq counts JSON values,
not files. Use the same [report selectors](#validate-a-whole-report)
for both inputs.

Arrays of records match by zero-based position. Reordering queue entries
can produce many changes. An added or removed branch appears once at
its parent key or index. Free-form maps and arrays of strings compare
as a unit. Unknown keys in documented records are ignored.

### Count types and missing keys across a stream

Use `--jq-profile` to count observations by path. Select the columns
that your JSON Lines producer writes.

```sh
pocketcastsctl help --jq-profile cmd.queue --jsonl key.saved_seconds > counts.jq
printf '%s\n' '{"saved_seconds":42}' '{"saved_seconds":null}' '{}' |
  jq -n -f counts.jq
```

The `.saved_seconds` entry counts one number, one null and one missing
key. `.` counts root values. `.[]` groups array entries across reports.
Each object contributes one observation per documented child. Absent or
malformed parents have no child observations. An empty stream returns `{}`.

Both filters report observations, including changes to malformed fields.
Use `--jq-errors` for validation. Results omit field values, but paths,
counts and positions can still reveal activity. Review before sharing.

### Decode reports in Swift and Go

Use the [same report selectors](#validate-a-whole-report) to generate
Swift `Decodable` models or a Go package with JSON tags. Generation runs
offline. Keep each report in its own module or package because all use
the name `Report`.

```sh
pocketcastsctl help --swift cmd.queue > QueueReport.swift
mkdir -p report
pocketcastsctl help --go cmd.queue --jsonl key.uuid key.saved_seconds > report/row.go
```

Compile `QueueReport.swift` with your client. Keep the default decoding
strategy because the generated coding keys already map the JSON names.

```swift
import Foundation

func titles(in data: Data) throws -> [String] {
    try JSONDecoder().decode(Report.self, from: data).map(\.title)
}
```

The Go example describes a single JSON Lines row for
`queue --jsonl --columns uuid,saved_seconds`. From the same `report`
package, decode one row at a time into a fresh value.

```go
package report

import "encoding/json"

func readRow(dec *json.Decoder) (Report, error) {
    var row Report
    err := dec.Decode(&row)
    return row, err
}
```

Check the command exit status before decoding. A missing optional key
and an explicit null can both become `nil`. Go can also leave missing
required fields at their zero values. Check the schema first if presence
matters. Regenerate the types when you change columns or report versions.

### Generate Python and TypeScript types

Export one module per report. The generated `Report` type describes the
JSON value on stdout. For array reports, `ReportItem` describes one
element. For JSON Lines, `Report` describes a single row. The same
[report selectors](#validate-a-whole-report) work in both languages.

```sh
pocketcastsctl help --python cmd.queue > queue_report.py
pocketcastsctl help --typescript cmd.queue --jsonl key.uuid key.saved_seconds > progress.ts
```

Python 3.11 or later uses `TypedDict` and `NotRequired`. After checking
a saved queue, pass the decoded array to a typed function.

```python
from queue_report import Report

def titles(queue: Report) -> list[str]:
    return [entry["title"] for entry in queue]
```

In TypeScript, use strict null checks. The selected `saved_seconds`
column is required. Its value is null when there is no undisputed
positive saved position.

```ts
import type { Report } from "./progress"

export function progress(row: Report): string {
  return row.saved_seconds === null ? "unknown" : String(row.saved_seconds)
}
```

These declarations describe documented output, including successful
sign-in responses. They do not parse input or check it at runtime.
Check the exit status and validate untrusted input before using it.
Regenerate the module when changing CLI versions, report modes or columns.

### Check report shapes with jq

Get a check for one field before processing a saved report.

```sh
pocketcastsctl help --fields cmd.queue key.uuid guard.required
pocketcastsctl help --fields cmd.now key.total guard.all
pocketcastsctl help --json-fields cmd.doctor guard.optional
```

Run the printed `jq -e` command on a single JSON document. A true
result exits successfully. `guard.all` includes every matching path.
`guard.required` and `guard.optional` select by the leaf key’s presence
rule. A missing optional parent passes. A present key must have the
documented type, including explicit null only where allowed. Checks
cover every array element, so an empty array passes. They do not check
value ranges, report completeness or whether a diagnostic succeeded.

For JSON Lines, choose a column included in your output.

```sh
pocketcastsctl help --layout cmd.queue key.saved_seconds guard.all
pocketcastsctl help --json-layout cmd.queue.shows guard.all
```

Here `guard.all` implies `--jsonl` and cannot be combined with `--json`.
The printed `jq -ne 'all(inputs; …)'` checks every row. An empty stream
passes, so check the producer’s exit status separately. A missing column
fails even when null is valid. With these selectors, `--json-fields`
exports a `guard` predicate per document path and `--json-layout`
exports one per row column. Both omit the surrounding shell command.

### Find a jq filter for a report

Use `jq.all` to search task descriptions alongside field names and notes.
For example, find a filter that skips failed queue lookups while preserving
a confirmed count of zero.

```bash
pocketcastsctl help --fields cmd.now key.total jq.all
pocketcastsctl help --fields cmd.queue jq.count copies
pocketcastsctl help --json-fields jq.check cmd.doctor |
  jq -r '.[] | [.recipe.task, .recipe.filter] | @tsv'
```

Choose `jq.count` for counts, `jq.select` for selections, `jq.summary`
for grouped or condensed results, `jq.check` for conditions or
`jq.convert` for conversions. A check can return `null` when a comparison
is inconclusive, for example when a player title is missing. Each recipe is indexed under one primary
field. `type.number` matches numeric fields including optional ones.
It describes the input field, not the result of the filter.

A `jq.` or `sample.` search adds the `recipe` object with `category`, `task`
and `filter` to matching JSON rows. Help works offline without jq.
Review the filter before using it with jq on a complete JSON report.
Check the original command’s exit status separately. A filter may
produce no rows. Counts apply to the returned page or selection.
Review titles, identifiers and messages locally before sharing output.

### Try a filter without an account

Use `sample.all` to see a runnable pipeline, its expected output and an
explanation. The inputs are synthetic fragments with only the fields
needed for the example. Help prints the pipeline without executing it.
Copy the `printf` line into a POSIX shell with jq installed to try it.

```bash
pocketcastsctl help --fields cmd.now key.total sample.all
pocketcastsctl help --fields sample.none
pocketcastsctl help --json-fields cmd.queue sample.number |
  jq -r '.[] | [.path, .sample.input, .sample.output] | @tsv'
```

`sample.number` selects examples that return a number. Other choices
are `string`, `boolean`, `object`, `array`, `null` and `none`.
`sample.none` means the filter emits no result. `sample.null` means
it emits a JSON null. These describe the illustrated input only.
Combine a sample selector with `jq.check` or another recipe category
to narrow the results. Search words also match the explanation.

Only sample searches add a `sample` object. `input` and `output` are
strings containing JSON text. An empty output string means no result.
`kind` gives the result type or `none` and `note` explains the result.

### Interpret a reported value

Use `value.all` to list fields with documented string values. Replace
`all` with a specific value to see where it appears and what it means.
For example, an unavailable queue does not establish that it is empty.

```bash
pocketcastsctl help --fields cmd.now .queue.status value.all
pocketcastsctl help --fields value.unverified
pocketcastsctl help --json-fields cmd.doctor key.id value.all |
  jq -r '.[] | .values | to_entries[] | [.key, .value] | @tsv'
```

`--json-fields` adds a `values` object only for a value search. Its keys
are literal report values and its strings explain those values. Selectors
ignore case. Use one selector of each kind per search. Quote
`'value.number|null'` to keep the pipe literal. The guide covers selected
fields. Handle unfamiliar values in scripts as reports evolve.

## Trace configuration without printing values

`pocketcastsctl config sources` reads the selected file once. It does not create
a missing file, open Keychain, verify credentials or contact the API. A broken
file stops the report with exit 1. Check `config path` locally before sharing logs.

`source` shows the layer selected before command-specific flags. For the four
string settings, a nonempty environment variable wins over a nonempty saved
string, then defaults apply. Whitespace counts. `environment` names the variable
even when inactive. The report always includes all nine settings.

`saved` reports file presence for `profile`. For stored settings, `absent`
includes null, `empty` marks an empty string or object with no populated
known fields, and `set` indicates a populated field. An empty headers map
still comes from the file. Derived settings use `n/a`. A `keychain` source
means a session key was selected. Use `auth status` to check availability.
A `queue_cache` environment source indicates opt-in, independent of cache hits.

```sh
pocketcastsctl config sources --plain
pocketcastsctl config sources --json | jq '.[] | select(.setting == "credential")'
pocketcastsctl config sources --json | jq '.[] | select(.source == "environment")'
```

## Output modes

Human queue listings, playback previews and dashboard rows collapse embedded
control characters and line separators in titles. Human configuration and
account summaries also keep individual fields on one line. For episode titles with
embedded whitespace, use `pocketcastsctl queue --json`. Dashboard
and local status titles may have surrounding whitespace trimmed.

- Primary command output is written to `stdout`. Check the exit code before using redirected output. If output stops while you’re changing settings, check `pocketcastsctl config show --saved` before retrying a change.
- Diagnostics, warnings, prompts, and errors are written to `stderr`.
- For scripting:
  - Prefer `--json` where available for structured output.
  - Prefer `--plain` for stable tab/line-oriented output. In `auth`, `setup` and `doctor`, embedded tabs and line breaks in a field collapse to a space. Use `--json` to preserve them.
- Choose one output mode. API authentication commands reject `--json` and `--plain` together. The same applies to `now --offline`.
- Destructive safety checks (for example `queue rm` without `--force` in non-interactive mode) fail with a non-zero exit code and error text on `stderr`.

When redirecting `alias` or `completion` output to a file, check the exit code
before loading the script. In v0.5.0, both commands exit 1 on a failed or
short write. In v0.4.0, they can exit 0 with a partial script.

| Command | Human | `--plain` | `--json` |
| --- | --- | --- | --- |
| `queue shows` | podcast groups | [selectable counts](#compare-shows-in-up-next) | array of groups |
| `queue stats` | labeled counts | — | [queue statistics](#summarize-up-next) |
| `queue` | numbered episodes | tab-separated rows | [episode array](#queue-output) |
| `now` | local playback and Up Next | key/value lines | full snapshot object |
| `setup` | guided onboarding | key/value step report | structured step report |
| `doctor` | checklist | tab-separated checks | structured checks + counts |
| `doctor explain` | one explanation | code, title, description and fix | explanation object |
| `doctor explain --list` | matching codes and titles | one code per line | diagnostic array |
| `config sources` | setting origins without values | setting, source, saved, environment | array with descriptions |
| `auth login` | guided terminal login | status fields | structured result/error |
| `auth import-browser` | explicit session import | status fields | structured result/error |
| `auth refresh` | refresh result | status fields | structured result/error |
| `auth status` | local session summary | key/value lines | status object |
| `auth verify` | API verification result | key/value lines | verification object |
| `auth logout` | logout result/warning | status fields | structured result/warning |
| `web status` | episode details | single state line | playback snapshot object |
| `now --offline` | human status line | key/value lines | `status`, plus `title` and `player` while playing or paused |

All three formats identify the player while playing or paused. Scripts that support v0.3.0 should treat `player` as optional.

## Check setup

`setup` includes `api_verified` in JSON and plain reports. It is true only when this invocation verified the API session. Skipped sign-in, a blocked check or failed verification gives false. Inspect `steps` for the reason. The `command` field remains `run`.

In Bash, use `pipefail` so command failures stop the check. A malformed config file exits 1 before setup can write a report. Both skipped sign-in and a verified session with warnings can return `warn` and exit 0.

```bash
set -o pipefail
pocketcastsctl setup --json | jq -e '.api_verified == true' >/dev/null || exit 1
```

For scripts that also support v0.2.0, use the following check. It verifies the session once, then checks the response shape before printing the episode count. Stop before choosing an episode if the count is zero.

```bash
set -o pipefail
pocketcastsctl auth verify --json | jq -e '.verified == true' >/dev/null || exit 1
rows=$(pocketcastsctl queue --json) || exit 1
printf '%s\n' "$rows" | jq -se '
  if length == 1 and (.[0] | type) == "array"
  then .[0] | length
  else error("Unexpected queue response") end'
```

Full setup can succeed when only Web Player automation is unavailable. Use `doctor --quick` for strict [browser diagnostics](troubleshooting.md#setup). After verification, the full report suggests only `pocketcastsctl queue`. Treat `next` as guidance and avoid executing its strings automatically.

If a configured Keychain session is unavailable, setup exits 1. A fresh setup with no saved session can still skip sign-in and exit 0. For `auth import-browser`, `auth.browser.verify_failed` means verification could not complete. Check connectivity before retrying the import.

## Session and dashboard results

For local playback only, use `pc now --offline --json`. This skips credentials and the queue. Request the local schema with `pc help --schema cmd.now --offline`.

For `now --json`, read `queue.status` before using the counts. Only `ready` and
`empty` establish a queue size. The numeric fields stay zero for `unauthorized`
and `unavailable`. Use `pc auth verify` for explicit authentication checks.
Watch mode requires human output. For scripts, read a single snapshot.

```bash
snapshot=$(pc now --json) || exit 1
printf '%s\n' "$snapshot" | jq -e '
  if .queue.status == "ready" or .queue.status == "empty"
  then .queue.total
  else error("Cannot confirm queue size") end'
```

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

`help --layout` describes `--plain` output offline. Search by
command, field, description or format. Options match whole tokens.
Use `--columns` as a search term to find only selectable tables.

```bash
pocketcastsctl help --layout queue --columns
pocketcastsctl help --layout web status
pocketcastsctl help --layout setup step_N
pocketcastsctl help --json-layout --columns |
  jq -r '.[] | select(.command == "queue") | .name'
```

The JSON export uses `[]` for no matches. Each entry has a canonical
`command`, output `options`, `format`, `name` and `description`.
Options identify a layout and can omit required operands.

| Format | How to parse it |
| --- | --- |
| `table` | Split on tabs. `position` is one-based in the default order. Fields without a position require `--columns`. |
| `row` | Split on tabs using the fixed one-based `position`. These labels cannot be passed to `--columns`. |
| `keys` | Split each line at its first tab. Match by key, independent of order. Uppercase N denotes a one-based number. Some keys appear only on failure or when data is available. |
| `line` | Read the entire line as one value. The documented name is a label, absent from the output. |

Check the exit code before parsing. For example, `web status --plain`
prints just the state. A usage
error may exit before any report is available.

### Find the JSON equivalent of a plain field

Add `--json` to a layout search to show the matching jq filters. Use
`cmd.queue` to exclude subcommands or `cmd.queue.shows` to select one.
`key.id` matches the exact layout label and excludes `uuid`. For numbered
keys use the pattern, such as `key.step_N_hint`. Searches ignore case.

```bash
pocketcastsctl help --layout --json cmd.now key.queue_in_progress
pocketcastsctl help --layout --json .checks
pocketcastsctl help --json-layout --json cmd.queue.shows |
  jq -r '.[] | [.name, .jq] | @tsv'
```

For example, `queue_in_progress` comes from `.queue.in_progress_count`.
The exported `jq` field appears only in this lookup. `options` still
describes the plain layout. Use the filter on the corresponding `--json`
report in place of parsing plain text. Keep the same report variant,
such as `doctor explain --list`. The lookup runs offline without jq.

Raw values can differ from formatted text. Missing keys can yield `null`,
and array filters can return multiple values or none. Check the command
exit code and distinguish error reports from success reports. Fields
without a direct equivalent, such as queue position and shortened ID,
are omitted. Search with `--jsonl` separately for selectable JSON Lines
columns. Combining both format searches returns no matches.

## Export JSON Lines

Use `help --layout --jsonl` for the supported reports, including
`queue` and `queue shows`. Add `--jsonl` to write one
compact object per table row. It uses the same
display values and default columns as `--plain`. Use `--columns` to
select keys. Key order is unspecified. Omit `--header` and other output
modes. This writes rows individually after loading the snapshot.
Check the exit code before relying on the complete export.

```bash
pocketcastsctl queue --jsonl --columns position,uuid,podcast,title
pocketcastsctl queue shows --jsonl --top 5
pocketcastsctl help --layout --jsonl shows
pocketcastsctl help --json-layout --jsonl queue
```

Use `--json` for original queue title separators.
JSON Lines keeps display IDs as strings and positions and counts as numbers.
Empty text cells are empty strings.
Empty reports write no lines. A Web Player queue miss still exits 1.

With `--jsonl` as a layout search term, the format is `jsonl` and
`value_type` gives each key’s type. A `position` marks a default field.
Fields without a position require `--columns`.

## Select tab-separated columns

`--columns` selects a comma-separated list in the requested
order. Use `--columns` with either `--plain` (the default for selected
columns) or `--jsonl`. These modes are mutually exclusive. `--header`
adds the names as the first row and requires plain output. Omit
`--count` and `--json`. Names are case sensitive. Empty, unknown and duplicate names
are errors. Run `pocketcastsctl help --flags --columns` to see the choices.

```bash
pocketcastsctl queue --columns uuid,title,podcast --header
pocketcastsctl queue --columns published,position --limit 5
```

Queue `id` can be abbreviated. Use `uuid` for full episode IDs and
`podcast` for `--show-id`. `published` retains the publication time,
while `date` shows up to ten characters. The API queue
can print just a header when no rows match.
Projection changes neither grouping nor ordering,
so two rows can look identical if you omit the fields that distinguish them.

## Queue output

Use `queue --json` for episode objects. A recognized empty queue produces `[]` and exits 0. Stop there if the array is empty. With no episode to select, `play 1 --dry-run` exits 2. On v0.2.0, tabs or line breaks in titles can split plain output into extra fields or rows.

**Plain listings.** Each parsed episode occupies one line with tab-separated fields.

| Command | Fields in order |
|---|---|
| `queue --plain` | Position, title, episode ID, publication date |

A missing date leaves the fourth field empty, including the tab before it. Within a field, each run of tabs, carriage returns and line feeds becomes one space. Ordinary internal spaces and Unicode text are preserved by the formatter. Use `--json` to retain embedded separators in episode titles.

`queue --json` writes an episode array on success, including `[]` when no episodes match. If the CLI cannot parse the queue, it exits 1, leaves stdout empty and prints a diagnostic to stderr. Invalid arguments exit 2.

Human-readable and `--plain` listings can display malformed JSON or unknown payloads for inspection. They reject incomplete or conflicting queues.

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


### Filter and page a queue

`queue` accepts `--show-id` with a full podcast
UUID from the `podcast` field of `queue --json`. The comparison ignores case.
Skip entries with an empty podcast ID. An explicitly blank `--show-id` exits 2.
Add `--in-progress` for a saved position or `--unplayed` for no saved
position. Conflicting positions are excluded from both. These filters use
the same Up Next snapshot as the listing.

Account listings apply
filters first, skip `--offset` matches, then apply `--limit`. Numbered
rows keep their original positions. Each invocation observes a snapshot,
so edits between pages can cause gaps or repeats.

```bash
pocketcastsctl queue --in-progress --count
pocketcastsctl queue --search news --offset 10 --limit 10 --json
```

Use `--count` alone as the output mode to print the number of matches
on the page. A successful empty result prints `0`.
An unreadable API queue exits 1 with no count. Omit both paging flags to
count all matches.

### Inspect queue entries in context

Select `progress` to distinguish `unplayed`, `in_progress` and
`conflict`. `saved_seconds` is blank in plain output and null in JSON Lines
unless the snapshot has an undisputed saved position. `has_audio` only
checks for a nonblank URL. It does not test the audio or expose the URL.

```bash
pocketcastsctl queue --columns position,progress,saved_seconds,has_audio --header
pocketcastsctl queue --columns position,uuid,show_entries --jsonl
```

`show_entries` counts all entries for that podcast across Up Next. It is blank or null for a missing podcast ID. Use `queue shows` for counts restricted to matching entries.

Select `published_day`, `published_month`, `published_year`, `published_quarter`,
`published_week`, `published_weekday` or `published_hour` for UTC components.
The ISO week-year can differ from the calendar year. Date-only values leave
the hour blank. `publication_state` distinguishes missing and invalid values.
`position_from_end` counts back from the end of Up Next. `has_show` checks for a podcast ID. `has_time` identifies timestamps with a time of day.

## Filter by publication date

Use date filters on the listing, stats and shows. Only the listing accepts `--offset` and `--limit`.

- `--since 2026-01-01 --before 2026-02-01` includes January in UTC. The start
  is inclusive and the end exclusive. Bounds exclude absent and invalid dates.
  Calendar dates use UTC midnight. Timestamps use RFC3339 with a time zone.

## Compare shows in Up Next

`queue shows` reads one snapshot under the same cache policy
as `queue stats`. It groups by podcast ID. The human table looks up podcast names for displayed groups and falls back to IDs. Structured output skips the lookup. IDs ignore case and outer whitespace. Each group
uses its first matching spelling. Missing IDs form one group with a blank
`podcast` value, excluded from the distinct show count in `stats`.

```bash
pocketcastsctl queue shows --top 5
pocketcastsctl queue shows --unplayed --min-count 2 --columns podcast,total --header
pocketcastsctl queue shows --search news --json
```

Filters apply before grouping. Position
numbers refer to the original queue. Groups follow first appearance unless
`--top N` ranks them by descending entry count with first appearance breaking
ties. `--min-count` applies before ranking. Zero disables each option.
No matches produce `[]` in JSON or no plain rows beyond any requested header.
Use `--plain` for all nine tab-separated fields or `--columns` for selected fields. Add `--header` to label them. Use `--json` for the full array or `--jsonl` for one object per show with optional `--columns`.
Use `help --layout shows --columns` for the default column order.

## Summarize Up Next

`queue stats` reads one Up Next snapshot with the same
display cache policy as `queue`. Use `--show-id` for one podcast. The report contains
only numbers and labels. The human summary shows nonzero issues and adds first and last positions for filtered results. It omits episode titles, IDs and audio URLs.

```bash
pocketcastsctl queue stats
pocketcastsctl queue stats --search news --json
pocketcastsctl queue stats --in-progress --json
```

All counts describe matching entries. Each contributes to exactly one of `in_progress`, `unplayed` or `conflicting_progress`.

`first_position` and `last_position` are one-based positions in Up Next.
An empty selection returns zero for every metric. An unreadable queue fails
without a report. Run `pocketcastsctl help --fields stats` for the JSON fields.

### Interpret queue previews

Both add and removal previews read a fresh, complete Up Next list without writing.
Piped `queue rm --dry-run` prints one full UUID per line after validation.
Missing or repeated targets fail the entire preview. Interactive confirmation checks are separate
reads and never retry a write. If the CLI verifies an add or removal but
cannot print its confirmation, it exits 1 and reports the verified change on
stderr. Check Up Next before retrying.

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

`queue rm --dry-run` stops at the first failed or short UUID write, reports it on stderr and exits 1. Discard partial output. The preview sends no removal request, even with `--force`.

Pass an episode number, UUID or title to `pc play` and `pc web play` in scripts. Both commands exit 2 before reading Up Next if no episode is given outside a terminal. The interactive `--search` filter cannot be combined with an episode or a preview.

When [saved positions differ](playback.md#mac-bookmarks), noninteractive local playback prints both times on stderr and exits 2 without launching a player. Preview with `pc play 1 --dry-run` or `pc continue --dry-run`. Use `--from-start` with `play` only when a restart is intended.

On v0.3.0, some commands can exit 0 even when output is missing or incomplete.
Check the exit status and validate the JSON before using it. A change can
succeed even if its output fails. Before retrying, check `pocketcastsctl queue`,
`pocketcastsctl auth status` or `pocketcastsctl config show --saved` as appropriate.

Successful `help`, `-h` and `--help` requests write to stdout. Invalid flags
write their diagnostics and usage to stderr and exit 2.

`help` topics must match a complete command topic, such as `help auth login`
or `help queue rm`. Unknown topics and extra trailing words return exit
status 2, with a diagnostic on stderr and root help on stdout.

Command flags may appear before or after positional arguments, including safety
flags such as `queue rm <episode-uuid> --dry-run`. Use `--` to end flag
parsing when an argument begins with a dash.

If a flag is missing its value, check the example at the end of stderr.
Use `--watch=false` to turn a switch off. A separate `false` is an operand.
These hints do not retry the command. An invalid flag value still exits 2.

Help and invalid arguments do not perform local playback actions.

See [setup exit codes](troubleshooting.md#setup) and [queue safety](queue.md#queue-safety) for command-specific behavior.

## Removed aliases

Replace these commands in scripts and shell aliases.
The old names now return exit status 2.

| Removed | Replacement |
|---|---|
| `start`, `getting-started` | `setup` |
| `ls` | `queue` |
| `rm` | `queue rm` |
| `login` | `auth login` |
| `auth sync` | `auth import-browser --browser <name>` |
| `auth tabs` | Inspect tabs directly in the browser |
| `auth clear` | `auth logout` |

[All guides](../README.md#docs) · [Quick start](../README.md#quick-start)
