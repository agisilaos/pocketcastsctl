# Troubleshooting

Start with `pocketcastsctl doctor --quick`. If the API works but playback fails, check the [Web Player permissions](playback.md#permissions-and-browser-behavior). If Up Next fails, [verify your session](authentication.md#check-or-refresh-a-session).

[Doctor](#doctor) · [Setup](#setup) · [Configuration errors](#configuration-errors) · [HAR diagnostics](#har-diagnostics)

## Doctor

```bash
pocketcastsctl doctor --quick
pocketcastsctl doctor --full
pocketcastsctl doctor --fix      # suggestions only; no changes made
pocketcastsctl doctor --fix --apply   # apply supported in-tool fixes
pocketcastsctl doctor --json
```

`doctor explain <code>` explains specific doctor failure/warning codes and the fastest fix:

```bash
pocketcastsctl doctor explain doctor.auth.invalid
pocketcastsctl doctor explain doctor.auth.session_missing --json
```

Transient API or network warnings suggest retrying verification or inspecting the API response; they do not imply that the API session is invalid. A rejected session suggests login or browser session import. Legacy plaintext credentials retain migration guidance to a saved API session.

`doctor --fix` only prints guidance. Adding `--apply` can create a missing default config with `config init`; it does not log in, import credentials, change browsers, or install tools. Check statuses describe the state before repairs; applied repair failures also make the command exit unsuccessfully. Rerun Doctor to check the resulting state.

## Setup

`doctor` reports browser automation and API-session health separately and suggests next actions.
`setup` is the guided onboarding command ([older aliases](automation.md#compatibility-aliases) are deprecated).

Setup modes:

```bash
pocketcastsctl setup                 # full guided flow (interactive on TTY)
pocketcastsctl setup run --json      # non-interactive report; never prompts
pocketcastsctl setup check --plain   # quick readiness checks only
pocketcastsctl setup auth --no-input # prints exact auth follow-up commands
pocketcastsctl setup verify --json   # verify-only machine output
```

Setup reports use `warn` if any step warns or authentication is skipped, and
`fail` if a step fails. Warnings and skipped authentication still exit successfully;
blocking checks, verification failures, and config reload failures exit with code 1.
Authentication failures retain their underlying command's exit code.

## Configuration errors

Use `pocketcastsctl config path` to locate your file. [Check recovery options](configuration.md#recover-a-damaged-configuration) before resetting it.

## HAR diagnostics

> [!WARNING]
> HAR files can contain tokens, cookies and private account information. Keep the original private. Redact a copy and review it before sharing.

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
Add `--json` before the file argument for machine-readable output. In both views,
`total` counts all HAR entries and `matched` counts valid URLs with a hostname
that pass the filter, including requests without GraphQL bodies.

GraphQL analysis recognizes single JSON objects with a nonempty `operationName`
or `query` string. Named operations include counts and top-level variable keys;
queries without a name appear in `unknown` as distinct paths. Ordinary JSON,
malformed bodies, and batch arrays are not reported as GraphQL operations.
Summary hints use the same classification. Query text and variable values are never printed.

`har redact` preserves endpoint metadata such as request method, origin/path,
response status, and timings. It removes request and response header, cookie,
query, form, and body values, along with browser-specific HAR extension fields.
Malformed captures fail without replacing an existing output file, and successful
outputs are written atomically with owner-only (`0600`) permissions.

[All guides](../README.md#docs) · [Quick start](../README.md#quick-start)
