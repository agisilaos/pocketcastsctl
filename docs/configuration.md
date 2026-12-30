# Configuration

> [v0.6.0 guide](https://github.com/agisilaos/pocketcastsctl/blob/v0.6.0/docs/configuration.md) · Upgrading from [v0.5.0](../README.md#upgrading-from-v050), [v0.4.0](../README.md#upgrading-from-v040), [v0.3.0](../README.md#upgrading-from-v030) or [v0.2.0](../README.md#upgrading-from-v020)

## Inspect and change settings

`config path` and `config set` accept `-h` or `--help`.
For example, `pocketcastsctl config set --help` prints the same usage as
`pocketcastsctl help config set`, even if the config file is damaged.

`config show` hides nonempty `api_headers` values and replaces
`api_base_url` with `[redacted]` if it contains user information, a query or a
fragment, or cannot be parsed as an absolute HTTP or HTTPS URL. This also
applies to `--saved`.

The CLI uses the legacy `api_headers.Authorization` credential only
when neither an environment token nor a saved Keychain session takes precedence.
If legacy `Authorization` entries disagree, remove the conflicting values before
signing in. Header names are case-insensitive. Use `auth login` or
`auth import-browser` to migrate to Keychain.

```bash
pocketcastsctl config path
pocketcastsctl config show
pocketcastsctl config show --saved
pocketcastsctl config show --json
pocketcastsctl config set browser safari
```

`config show` displays the effective runtime configuration after defaults and
environment settings are resolved. Active settings name the environment variables that override the file. Saved settings omit absent fields and label explicit empty strings. `config show --saved` displays only known
values actually present in the file. `config set browser` persists the Web
Player browser and clears a stale application-name override. Saving a browser preference creates the file if needed.

Use `pc config sources` to see which settings come from defaults, the file or the environment without printing their values. Use `--plain` for four tab-separated columns or `--json` to include descriptions. See [filtering examples](automation.md#trace-configuration-without-printing-values).

## Recover a damaged configuration

Check `pocketcastsctl config path` first. If it points to a directory or an
unreadable file, correct the path or file permissions before trying again.
A missing file is normal. Use `pc config show` to see defaults and environment overrides.
If the file already exists, inspect it with `pocketcastsctl config show --saved`.

For invalid JSON, back up the file privately before editing it. Repair the JSON, then run `pc config show --saved` to verify it. Moving the file aside restores defaults but also disconnects any saved session metadata.

Malformed or unreadable config stops commands that consume runtime settings
before browser, credential-store, or API setup begins. Recovery and
config-independent commands remain available: help and version output,
completion generation, `config path`,
`doctor explain`, and `local pause|resume|stop|status`. If `setup` cannot
reload config after its authentication step, it reports a failed `config` step
in the selected output format and stops before API verification.

## Environment overrides

- `POCKETCASTS_CONFIG` (override the config file path and [isolate local playback by profile](playback.md#process-management-and-upgrades))
- `POCKETCASTS_BROWSER`
- `POCKETCASTS_BROWSER_APP`
- `POCKETCASTS_URL_CONTAINS`
- `POCKETCASTS_API_BASE_URL`
- `POCKETCASTS_UP_NEXT_CACHE` (set to `1` to cache read-only queue displays for five seconds)
- `POCKETCASTS_ACCESS_TOKEN` (process-only override; never persisted or refreshed)

The API defaults to `https://api.pocketcasts.com`. Leaving `POCKETCASTS_API_BASE_URL`
empty keeps the saved or default endpoint. A value containing only spaces or
slashes is rejected before the CLI sends credentials.

Browser, browser-application, URL-match, and API-base environment settings are
runtime-only and are never copied into the config file by another update. An
API session cannot be installed, imported, or refreshed while
`POCKETCASTS_API_BASE_URL` differs from the saved or default API base; persist
the intended endpoint in the config file before changing a saved session.
Endpoint comparisons ignore scheme and hostname case but preserve path and query
case.

`web login` saves only browser flags supplied explicitly. With no browser flags,
it launches using the effective runtime settings without changing the file.
An explicit `--browser` clears an inherited browser-application override for
both this launch and saved settings, unless `--browser-app` is also supplied.

### Web Player browser names

`config set browser` and `web login --browser` save recognized names in short
form. For example, `Google Chrome`, `google-chrome` and `google_chrome` all
save as `chrome`. Existing aliases work without rewriting your file. Custom
app names keep their capitalization.

For a Chromium-based app, supply its macOS name directly or pair `chromium`
with an explicit app, as in `pocketcastsctl web login --browser chromium --browser-app "Chromium"`.

[All guides](../README.md#docs) · [Quick start](../README.md#quick-start)
