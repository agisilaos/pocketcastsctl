# Authentication

> [v0.7.0 guide](https://github.com/agisilaos/pocketcastsctl/blob/v0.7.0/docs/authentication.md) · Upgrading from [v0.6.0](../README.md#upgrading-from-v060), [v0.5.0](../README.md#upgrading-from-v050), [v0.4.0](../README.md#upgrading-from-v040), [v0.3.0](../README.md#upgrading-from-v030) or [v0.2.0](../README.md#upgrading-from-v020)

Use an API session to read Up Next or start local playback. To control a browser tab, [sign in to the Web Player](playback.md#web-player) separately.

## Sign in

Choose one sign-in method. The browser used for import can differ from your Web Player browser. If `pocketcastsctl setup` can’t find a valid browser session, enter `y` to switch to email and password without restarting setup.

> [!WARNING]
> Keep passwords out of command arguments and shell history. Use the hidden prompt or pipe a password from a secret manager with `--password-stdin`.

```bash
# Native Pocket Casts account: hidden password prompt, no browser interaction.
pocketcastsctl auth login --email person@example.com

# Automation: password comes from a secret manager over stdin and is never stored.
op read 'op://Private/Pocket Casts/password' | \
  pocketcastsctl auth login --email person@example.com --password-stdin

# Existing social or native session: reads only Pocket Casts' auth cookie.
pocketcastsctl auth import-browser --browser dia
pocketcastsctl auth import-browser --browser chrome --profile 'Profile 1'
pocketcastsctl auth import-browser --browser safari
```

If more than one Chrome or Dia profile has a valid session, choose one
in the terminal or supply its profile directory name with `--profile`.
Scripts using `--no-input`, `--json` or `--plain` need an explicit choice
when multiple sessions match. Omit `--profile` for Safari.

Terminal login and browser import resolve the active credential source before collecting or validating a replacement, then validate the candidate against the API before saving it. Access and refresh tokens are stored as separate, account/scope-aware macOS Keychain items; the JSON config contains only non-secret session metadata. The password and raw browser cookie are never stored or printed.

If a session has neither an account ID nor an email address, each new sign-in
or import gets its own Keychain items. Older profiles can still point to the
same items. Replacing or removing one such session can leave the other
profile without credentials. If a profile’s saved item is missing, run
`pocketcastsctl auth logout` for that profile to clear the stale reference.
Sign in again or import the intended session
separately for each affected profile. Profiles using the same identified
account, API endpoint and scope can still share credentials.

## Check or refresh a session

`auth status` reads local credentials only. An unchecked session may still be valid. Run `auth verify` to check API access. Signing in or out of the CLI leaves the Web Player session unchanged.

Each saved-session lookup uses one short-lived `/usr/bin/security` process to read the access item and then the optional refresh item. No credential cache is shared between CLI processes. Login, token exchange and candidate verification require a direct API endpoint. Use a base URL without a query or fragment. Redirected and partial responses are rejected.

```bash
pocketcastsctl auth status   # local and fast; no API call
pocketcastsctl auth verify   # verifies against the API
pocketcastsctl auth refresh  # forces refresh-token exchange
pocketcastsctl auth logout
```

With a saved refresh token, the CLI refreshes access near expiry and retries once after a `401`. A `401` with `Retry-After` stops the request without refreshing, including when validating a new login or browser import. A process-only `POCKETCASTS_ACCESS_TOKEN` overrides Keychain and legacy credentials; it is never stored or refreshed. While that override is present, terminal login and browser import refuse to save a replacement—even with `--force`—because the replacement could not become active; unset the variable first. The dormant saved session and legacy credential remain unchanged on refusal. If the configured Keychain session is unavailable, the command fails explicitly instead of silently falling back to a plaintext legacy token.

Concurrent authentication commands serialize credential and session-metadata
writes. Refresh checks both stored tokens before exchange and again before
saving. A logout, session replacement or conflicting account ID stops the
refresh. Cleanup of a cancelled installation can take up to three additional
seconds.

Config initialization and browser preference changes use the same lock as
authentication commands. Changing browsers during logout cannot restore the
old session.

If saving or removing a session fails, run `pocketcastsctl auth status` before
retrying. Some changes may already have taken effect. See
[partial changes to a saved session](automation.md#partial-changes-to-a-saved-session)
for script output and [the persistence decision](adr/0005-serialize-saved-api-session-writes.md)
for how the CLI coordinates writes.

Use `auth import-browser --browser <name>` instead of
`auth sync` and `auth logout` instead of
`auth clear`. The old commands have been removed.

## Recover from a rejected session

If you set `POCKETCASTS_ACCESS_TOKEN`, replace or unset it first. Run `pocketcastsctl auth verify --json` to check the active session. Login and browser import cannot replace an environment token.

If a saved session still returns `401 Unauthorized` after automatic refresh, sign in again or import a fresh session.

```bash
pocketcastsctl auth login
pocketcastsctl auth import-browser --browser dia
```

[All guides](../README.md#docs) · [Quick start](../README.md#quick-start)
