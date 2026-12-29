# Troubleshooting

> [v0.6.0 guide](https://github.com/agisilaos/pocketcastsctl/blob/v0.6.0/docs/troubleshooting.md) · Upgrading from [v0.5.0](../README.md#upgrading-from-v050), [v0.4.0](../README.md#upgrading-from-v040), [v0.3.0](../README.md#upgrading-from-v030) or [v0.2.0](../README.md#upgrading-from-v020)

Start with `pocketcastsctl doctor --quick`. If the API works but playback fails, check the [Web Player permissions](playback.md#permissions-and-browser-behavior). If Up Next fails, [verify your session](authentication.md#check-or-refresh-a-session).

[Doctor](#doctor) · [Setup](#setup) · [Configuration errors](#configuration-errors) · [HAR diagnostics](#har-diagnostics)

## Mistyped commands

For a close match like `pocketcastsctl queue api pla`, the CLI suggests
`pocketcastsctl help queue api play` on stderr and exits 2. It never runs the
suggested command. If several names fit, use `pocketcastsctl help queue api`
to list the choices. Flag suggestions use the current command's options.

## Doctor

```bash
pocketcastsctl doctor --quick
pocketcastsctl doctor --full
pocketcastsctl doctor --fix      # suggest repairs
pocketcastsctl doctor --fix --apply   # apply supported in-tool fixes
pocketcastsctl doctor --json
```

Search the diagnostic directory without loading your profile or
running checks. All words must match the code, title or description. Use
`--plain` for one code per line or `--json` for an array of matching entries.
No matches produces zero plain rows or `[]` and exits successfully.

```bash
pocketcastsctl doctor explain --list
pocketcastsctl doctor explain --list auth network --plain
pocketcastsctl doctor explain --list browser --json
```

Look up one code for a suggested fix. With a single code, `--plain` prints
the code, title, description and fix separated by tabs.

```bash
pocketcastsctl doctor explain doctor.auth.invalid
pocketcastsctl doctor explain doctor.auth.session_missing --json
```

The human report includes a `check` line for isolating the cause or confirming a fix.
Run those checks yourself. The explanation runs no repairs and the JSON fields stay the same.

For transient API or network warnings, check connectivity and retry verification. If the API rejects an environment token, replace or unset `POCKETCASTS_ACCESS_TOKEN` before verifying again. For a rejected saved session, [sign in or import a fresh session](authentication.md#sign-in).

`doctor --fix` suggests repairs. A full API check can refresh saved credentials. Adding `--apply` can create a missing default config with `config init`. It does not log in, import credentials, change browsers or install tools. Check statuses describe the state before repairs. A failed repair makes the command exit unsuccessfully. Rerun Doctor to check the resulting state.

## Unreadable browser replies

If a playback command reports an unexpected reply, check the Web Player before repeating the action. The button may already have been clicked. Use `pocketcastsctl web status --details` to check the selected tab. If that also fails, inspect `pocketcastsctl web tabs` locally. Redact private URLs before sharing output.

For an empty or incomplete list, compare `pocketcastsctl queue ls` with `pocketcastsctl queue`. The first reads visible episode links on the page. The second reads [Up Next](queue.md) through the API. Scrolling or switching tabs can change the visible list without changing Up Next.

## Setup

`setup` guides you through sign-in and API session verification. [Older aliases](automation.md#compatibility-aliases) are deprecated.

**On v0.2.0**, if setup stops before sign-in, run `pocketcastsctl doctor --quick`. If Chrome is missing and Safari is installed, run `POCKETCASTS_BROWSER=safari pocketcastsctl setup` to select Safari for this command only.

Since v0.3.0, full setup warns about a missing browser, unavailable AppleScript or disabled Dia JavaScript and continues to sign-in. If the session verifies, this changes the exit code from 1 to 0 for those failures. `setup check` and `doctor` still fail on those conditions. Invalid settings still block setup. Importing a session never selects a playback browser.

If interactive `setup` or `setup auth` can’t read a browser session or Pocket Casts rejects it, enter `y` to sign in with your Pocket Casts email and password in the same run. Press Return or enter `n` to stop and keep the browser retry instructions. If you mistype a profile number, setup asks again. The standalone `auth import-browser` command and unattended runs never offer the switch to email.

Both sign-in methods need API and Keychain access. If setup can’t verify a browser session, check your connection and retry. If your saved Keychain session is unavailable, restore access before retrying. To discard the saved session and start over, run `pocketcastsctl auth logout` and then `pocketcastsctl setup`.

Setup modes:

```bash
pocketcastsctl setup                 # full guided flow (interactive on TTY)
pocketcastsctl setup run --json      # non-interactive report; never prompts
pocketcastsctl setup check --plain   # quick readiness checks only
pocketcastsctl setup auth --no-input # show sign-in guidance if needed
pocketcastsctl setup verify --json   # verify-only machine output
```

Setup reports use `warn` if any step warns or authentication is skipped, and
`fail` if a step fails. Warnings and skipped authentication still exit successfully;
blocking checks, verification failures, and config reload failures exit with code 1.
Authentication failures retain their underlying command's exit code. Use the
[verification result](automation.md#check-setup) to decide whether to read Up Next.

## Configuration errors

Use `pocketcastsctl config path` to locate your file. [Check recovery options](configuration.md#recover-a-damaged-configuration) before resetting it.

## HAR diagnostics

> [!WARNING]
> Keep the original HAR private. It can contain tokens, cookies and account details.
> **v0.3.0 leaves page titles intact.** Check `log.pages[].title` for private text
> or full URLs in older exports. v0.4.0 replaces these titles with `<redacted>`.
> Review the entire redacted copy before sharing it.

Run GraphQL analysis on the original capture before redaction removes the request bodies.

```bash
pocketcastsctl har summarize capture.har
pocketcastsctl har graphql capture.har
pocketcastsctl har redact capture.har capture.redacted.har
```

`har summarize` and `har graphql` default to `--host api.pocketcasts.com`.
Both match the parsed hostname (case-insensitively), including its subdomains;
hostnames appearing only in a URL's path or query do not match. Use `--host=` to
include all hosts, or `--host pocketcasts.com` for that domain and its subdomains.
Add `--json` for machine-readable output. In both views,
`total` counts all HAR entries and `matched` counts valid URLs with a hostname
that pass the filter, including requests without GraphQL bodies.

`har hosts` groups all hosts by default. It folds case and combines
ports and schemes. Hostnames can still identify private services. This
report omits paths, query strings, headers and bodies. Rows sort by hostname
unless ranked by count. The plain columns are hostname, count, 1xx, 2xx,
3xx, 4xx, 5xx and unknown. The last six counts sum to the row count.

Use `--status` with any report to match one code from 100 through 599,
a whole class such as `4xx` or `unknown` for absent or out-of-range codes.
This filters before grouping, so other classes show zero in a filtered
host row. HTTP success does not establish GraphQL success.

```bash
pocketcastsctl har hosts capture.har --top 10
pocketcastsctl har hosts capture.har --status 5xx --plain
pocketcastsctl har summarize capture.har --status 429
pocketcastsctl har graphql capture.har --status unknown --json
```

Use `har statuses` to count exact codes across all hosts. Each row
reports the code as text (or `unknown`), request count, distinct hostnames,
distinct nonempty methods and distinct escaped paths. Queries do not affect
the path count. The same path on two hosts counts once within a group.
An empty path and `/` count separately. The last two plain cells are host
and method. They stay blank unless grouped and available.

```bash
pocketcastsctl har statuses capture.har --status 4xx --top 5
pocketcastsctl har statuses capture.har --by-method --columns status,method,count
pocketcastsctl har statuses --stdin --by-host --min-count 2 --json < capture.har
```

`--by-host` and `--by-method` split each code before ranking. Both can be
used together. These options can expose hostnames and method text.
A host filter also appears in JSON and human report headings. The report
omits request paths and bodies. Rows sort by code (unknown last), then
host and method. Ranked ties use that order. `matched` counts requests
before applying `--min-count` or `--top`.

Use `har stats` for counts across all hosts without listing URLs,
header values or bodies. Standard methods have fixed labels. Other nonempty
methods share one count. Successful reports omit filter text. For every
observed HTTP code use `har statuses`. The stats report covers classes and
selected codes. The `escaped_path` metric uses the normalized escaped path,
so literal non-ASCII characters can also contribute.
Errors can include arguments or file paths. Keep the original capture private.

```bash
pocketcastsctl har stats capture.har --section request --min-count 1
pocketcastsctl har stats capture.har --section response --status 206 --json
pocketcastsctl har stats capture.har --columns metric,description --header
```

Choose `url` for URL structure, `method` for verbs, `status` for codes,
`body` for request post data, or `request` and `response` for header
presence. Header names ignore case and outer spaces. Repeated headers
count once per entry, even with empty values. Body types use the recorded
media type without parameters. The report does not validate the payload.

Each metric counts matching entries independently. A 206 response contributes
to both `success` and `partial_content`, so avoid summing the rows.
Compare the `range` request count with `partial_content` and `range_error`
to investigate media delivery. Aggregate counts cannot pair individual requests.
`--section status` selects metrics while `--status 206` filters entries.

Plain rows contain `section`, `metric` and `count`. Add `description`
with `--columns` for definitions. JSON includes `total`, `matched` and
`metrics` with all four fields. Even with no matches, the report lists
zero counts in catalog order. Use `--min-count 1` to omit them.
Ranked ties keep catalog order.

### Comparing two captures

Record the same workflow twice with comparable export settings. Keep the
originals private. `har compare` reads the earlier file first and accepts
the current capture from a file or standard input. Both need a `log.entries`
array. The report uses fixed labels and suggested checks. It omits captured
addresses, header values, payloads and file names. Review arguments and
shell history separately.

```bash
pocketcastsctl har compare --baseline before.har after.har --change changed --top 10
pocketcastsctl har compare --baseline before.har after.har --section status --order share --header
pocketcastsctl har compare --baseline before.har --stdin --change appeared --json < after.har
pocketcastsctl har compare --baseline before.har after.har --min-delta 2 --columns metric,delta,check --jsonl
```

Both sides use the same `har stats` filters. Check matched totals first.
Counts can rise while the share falls. For example, 2 of 4 requests becoming
3 of 10 gives a delta of +1 and a drop of 20 percentage points (pp).
Each percentage uses that capture’s matched requests, rounded to six decimal
places before subtraction. An empty side leaves its percentage and the
difference unavailable (blank in plain output, null in JSON). A missing or
unreadable capture stops the comparison.

- `--change` defaults to `all`. Choose `changed`, `unchanged`, `increased`
  or `decreased` by count. `appeared` and `disappeared` isolate transitions
  from and to zero. Equal counts can have different percentages.
- `--min-count` applies to the larger count. `--min-delta` sets a minimum
  absolute count difference. Both thresholds include equality.
- `--order magnitude` ranks absolute count differences first by default.
  `increase` and `decrease` sort signed deltas descending and ascending.
  `share` ranks absolute percentage-point changes. `catalog` preserves
  indicator order, also used for ties or unavailable share rankings.
  `--top` applies last.

Plain columns are `section`, `metric`, `before`, `after`, `delta` and `points`.
Select `before_pct`, `after_pct`, `description` and `check` for context.
JSON includes all columns in `rows` and both total and matched counts.
Each check suggests what to investigate. The comparison cannot establish
causality or pair individual requests.

### Timing and size distributions

`har measures` summarizes elapsed time across all hosts by default.
Use `--measure` to select one recorded value per request. Measurements
remain in milliseconds or bytes. The JSON report includes the unit.

```bash
pocketcastsctl har measures capture.har --json
pocketcastsctl har measures capture.har --measure wait --group class --rank p95 --header
pocketcastsctl har measures capture.har --measure response_body --columns key,count,missing,mean,max --plain
```

- **Timing** uses `time`, `blocked`, `dns`, `connect`, `ssl`, `send`, `wait` or `receive`.
  Connection setup can include TLS. Avoid adding the phases to reconstruct elapsed time.
- **Bytes** uses `request_headers`, `request_body`, `response_headers`,
  `response_body` or `content`. `request` and `response` combine headers and body
  on one side. `bodies` adds the two bodies. `exchange` includes all four components.
  Missing components invalidate the sum. `content` is the reported response content size.
- **Grouping** defaults to `all`. `status` and `class` use `unknown` for invalid
  codes. `host`, `method` and `path` can reveal private text. Paths omit query
  strings and combine identical escaped paths across hosts.
- **Samples** exclude missing, negative and nonnumeric values. Byte samples require
  integer literals and totals below 2^53. A measured zero counts. `--min-count` applies
  to usable samples. With no usable samples, statistics are null in JSON or blank
  in TSV. With no matching entries there are no rows.
- **Ranking** sorts descending by `count` unless `--rank` selects another numeric
  column. Missing statistics sort last and ties use the group key. `--top` limits
  the result. Percentiles use nearest rank, so p50 takes the lower middle of
  two values. Check the sample count before comparing small groups.

Plain rows contain `key`, `count`, `missing`, `zero`, `min`, `mean`, `p50`, `p75`,
`p90`, `p95`, `p99` and `max`. Use `--header` for names.

### Traffic over time

Use `har timeline` to locate bursts, error clusters and slow intervals.
It reads a saved HAR offline. Output exposes UTC times and request counts.
It omits captured hosts, addresses, methods, headers and bodies as text.
Keep the capture private and review timestamps before sharing a report.

```bash
pocketcastsctl har timeline capture.har --window 5s --header
pocketcastsctl har timeline capture.har --window 1m --measure wait --rank p95 --min-count 20 --top 5 --json
pocketcastsctl har timeline capture.har --from 2026-01-02T10:00:00Z --until 2026-01-02T11:00:00Z --columns key,requests,peak_second,errors --header
pocketcastsctl har timeline --stdin --window 1h --measure response_body --columns key,count,missing,p50,p95 --jsonl < capture.har
```

Each request belongs to the window containing its `startedDateTime`.
A request that crosses a boundary still counts once. Windows align to UTC
midnight and default to one minute. Use `help --values --window` to choose
a width from one second to one day. Empty windows are skipped. The
`key` is the inclusive start, even for a partly selected window.

`--from` is inclusive and `--until` exclusive. Both require RFC3339 timestamps
with a zone and up to nine fractional digits. `matched` counts requests
passing the host, method, status and path filters. It equals `included` plus
`missing_start`, `invalid_start`, `before_range` and `after_range`.
`windows` counts occupied intervals before thresholds and limits.
No usable timestamps produce an empty `rows` array.

Use the same timing and size choices as `har measures`. Each window’s
`requests` equals `count` plus `missing` for the selected measurement.
A measured zero counts as a usable sample. Statistics are null without usable samples.
`--min-count` applies to usable samples. `--rank` sorts descending by
statistic with missing statistics last and earlier windows first on ties.
Without ranking, `--top N` keeps the earliest N qualifying windows.

Default columns are `key`, `requests`, `errors`, `count`, `missing`,
`p50`, `p95` and `max`. Use `help --layout har timeline` for extra
columns. `errors` counts 4xx and 5xx responses. Specific code counts
overlap their classes. `active_seconds` counts distinct UTC seconds with
request starts. `peak_second` is the largest start count in one such
second. Neither measures concurrent transfers.

### Shared input and filters

All eight reports accept a capture on standard input with `--stdin`
instead of a positional file path. For `har compare` this supplies the
current capture. The baseline still requires a file. Each capture must
fit in memory.
`--method` compares HTTP methods without regard to case. `--path-prefix`
matches the escaped path literally, including the first slash. Case matters
and the query string is excluded. Combine these with `--host` to narrow
`matched` before body analysis.

For frequency reports, `--min-count 2` hides one-off groups and `--top 10` lists
the ten most frequent groups. The threshold applies first. Ties follow the default
order (host, path and method for endpoints, path and name for operations).
These options leave `matched` unchanged. A positive value for either excludes
unnamed GraphQL paths because they have no count. Zero disables each option.

```bash
pocketcastsctl har summarize capture.har --method POST --path-prefix /api/ --top 10
pocketcastsctl har graphql --stdin --min-count 2 --json < capture.har
```

GraphQL analysis recognizes single JSON objects with a nonempty `operationName`
or `query` string. Named operations include counts and top-level variable keys;
queries without a name appear in `unknown` as distinct paths. Ordinary JSON,
malformed bodies, and batch arrays are not reported as GraphQL operations.
Human reports quote fields containing control characters, quotes or backslashes.
In variable lists, an empty key appears as `""` and a key containing a comma
is quoted as a single name. Use `--json` to read names without display quoting.
Summary hints use the same classification. Query text and variable values are never printed.

Use `--plain` for headerless tab-separated rows.
`har summarize` writes host, method, path, count and a JSON array of hints.
`har graphql` writes kind, path, operation name, count and a JSON array
of variable names. Named operations come first. Each distinct unnamed
path gets one `unnamed` row with blank name and count fields and `[]`.
By default empty reports write no rows. Use [column selection](automation.md#select-tab-separated-columns) to reorder fields or include a header. Use `--json` for totals and exact names
when controls in a text field would otherwise split a row.

```bash
pocketcastsctl har summarize capture.har --plain
pocketcastsctl har graphql capture.har --plain
```

For filenames starting with a hyphen, use relative paths such as
`pocketcastsctl har redact ./-input.har ./-output.har`. This also works on
v0.3.0 and v0.4.0.

`har redact` preserves endpoint metadata such as request method, origin/path,
response status and timings. Page IDs and request references stay intact. It removes request and response header, cookie, query,
form, and body values, along with browser-specific HAR extension fields.
Current builds also mask free-form comments, upload filenames, server IP
addresses and cache ETags. Retained numeric metadata keeps its precision.
Check paths, parameter names and page IDs for private information before
sharing a copy. Regenerate older exports from the original capture.

Malformed captures fail without replacing an existing output file. This includes
incorrect capitalization of protected fields, such as `URL` in place of `url`,
even if both spellings appear. Successful outputs are written atomically with
owner-only (`0600`) permissions.

In v0.5.0, `har redact` exits 1 if it writes the file but cannot print the
confirmation. If stderr says the file was written, inspect the destination
before running the command again.

[All guides](../README.md#docs) · [Quick start](../README.md#quick-start)
