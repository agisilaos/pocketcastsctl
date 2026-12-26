# Authentication

> [v0.3.0 or a source build](../README.md#install) · [Upgrading from v0.2.0](../README.md#upgrading-from-v020)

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

Terminal login and browser import resolve the active credential source before collecting or validating a replacement, then validate the candidate against the API before saving it. Access and refresh tokens are stored as separate, account/scope-aware macOS Keychain items; the JSON config contains only non-secret session metadata. The password and raw browser cookie are never stored or printed.

## Check or refresh a session

Saved sessions use one short-lived `/usr/bin/security` process to read the access item and then the optional refresh item. No credential cache is shared between CLI processes. Login, token exchange and candidate verification require a direct API endpoint. Use a base URL without a query or fragment. Redirected and partial responses are rejected.

```bash
pocketcastsctl auth status   # local and fast; no API call
pocketcastsctl auth verify   # verifies against the API
pocketcastsctl auth refresh  # forces refresh-token exchange
pocketcastsctl auth logout
```

Access tokens refresh proactively near expiry and once after a `401`. A process-only `POCKETCASTS_ACCESS_TOKEN` overrides Keychain and legacy credentials; it is never stored or refreshed. While that override is present, terminal login and browser import refuse to save a replacement—even with `--force`—because the replacement could not become active; unset the variable first. The dormant saved session and legacy credential remain unchanged on refusal. If the configured Keychain session is unavailable, the command fails explicitly instead of silently falling back to a plaintext legacy token.

Concurrent authentication commands serialize credential and session-metadata
writes. Refresh checks both stored tokens before exchange and before saving.
If it detects logout or replacement, the command discards its cached credentials
and stops. A conflicting account ID also stops refresh. Cleanup of a cancelled
installation can take up to three additional seconds. See
[the auth persistence decision](adr/0005-serialize-saved-api-session-writes.md)
for lock ownership and partial-success behavior.

Use `auth import-browser --browser <name>` instead of
`auth sync`, `web tabs` instead of `auth tabs`, and `auth logout` instead of
`auth clear`. The old commands have been removed.

## Recover from a rejected session

If you set `POCKETCASTS_ACCESS_TOKEN`, replace or unset it first. Run `pocketcastsctl auth verify --json` to check the active session. Login and browser import cannot replace an environment token.

If a saved session still returns `401 Unauthorized` after automatic refresh, sign in again or import a fresh session.

```bash
pocketcastsctl auth login
pocketcastsctl auth import-browser --browser dia
```

[All guides](../README.md#docs) · [Quick start](../README.md#quick-start)
