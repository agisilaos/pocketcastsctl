# Troubleshooting

> [v0.7.0 guide](https://github.com/agisilaos/pocketcastsctl/blob/v0.7.0/docs/troubleshooting.md) · Upgrading from [v0.6.0](../README.md#upgrading-from-v060), [v0.5.0](../README.md#upgrading-from-v050), [v0.4.0](../README.md#upgrading-from-v040), [v0.3.0](../README.md#upgrading-from-v030) or [v0.2.0](../README.md#upgrading-from-v020)

Start with `pocketcastsctl doctor --quick`. If the API works but playback fails, check the [Web Player permissions](playback.md#permissions-and-browser-behavior). If Up Next fails, [verify your session](authentication.md#check-or-refresh-a-session).

[Doctor](#doctor) · [Setup](#setup) · [Configuration errors](#configuration-errors)

## Mistyped commands

For a close match like `pocketcastsctl pla`, the CLI suggests
`pocketcastsctl help play` on stderr and exits 2. It never runs the
suggested command. If several names fit, use `pocketcastsctl help queue`
to list the choices. Flag suggestions use the current command's options.

## Doctor

`pc doctor --quick` skips API verification. It exits 1 if saved credentials are inaccessible, lookup is interrupted or authorization headers conflict. A missing session alone produces a warning and exits 0. Full `pc doctor` still reports these local credential problems as warnings.

```bash
pocketcastsctl doctor --quick
pocketcastsctl doctor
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

Both modes show repair suggestions beside the affected checks. For example, a missing local player can suggest `brew install mpv`. Run only the commands you need. JSON includes `suggested_fixes`, while `--plain` keeps four columns. A full API check can refresh saved credentials. A missing config file is normal. For invalid JSON, [repair the saved configuration](configuration.md#recover-a-damaged-configuration). For a warning or failure, run the printed `doctor explain` command.

## Unreadable browser replies

If a playback command reports an unexpected reply, check the Web Player before repeating the action. The button may already have been clicked. Use `pocketcastsctl web status` to check the selected tab. If that also fails, inspect your browser tabs locally. Redact private URLs before sharing output.

For an empty or incomplete list, check the account with `pocketcastsctl auth status`.

## Setup

`setup` guides you through sign-in and API session verification.

**On v0.2.0**, if setup stops before sign-in, run `pocketcastsctl doctor --quick`. If Chrome is missing and Safari is installed, run `POCKETCASTS_BROWSER=safari pocketcastsctl setup` to select Safari for this command only.

Since v0.3.0, full setup warns about a missing browser, unavailable AppleScript or disabled Dia JavaScript and continues to sign-in. If the session verifies, this changes the exit code from 1 to 0 for those failures. `doctor --quick` and `doctor` still fail on those conditions. Invalid settings still block setup. Importing a session never selects a playback browser.

If interactive `setup` can’t read a browser session or Pocket Casts rejects it, enter `y` to sign in with your Pocket Casts email and password in the same run. Press Return or enter `n` to stop and keep the browser retry instructions. If you mistype a profile number, setup asks again. The standalone `auth import-browser` command and unattended runs never offer the switch to email.

Both sign-in methods need API and Keychain access. If setup can’t verify a browser session, check your connection and retry. If your saved Keychain session is unavailable, restore access before retrying. To discard the saved session and start over, run `pocketcastsctl auth logout` and then `pocketcastsctl setup`.

Choose the command for your task.

```bash
pocketcastsctl setup                   # guided sign-in in a terminal
pocketcastsctl setup --json            # non-interactive setup report
pocketcastsctl doctor --quick --plain  # local readiness checks
pocketcastsctl auth verify --json      # verify the API session
```

Setup reports use `warn` if any step warns or authentication is skipped, and
`fail` if a step fails. Warnings and skipped authentication still exit successfully;
blocking checks, verification failures, and config reload failures exit with code 1.
Authentication failures retain their underlying command's exit code. Use the
[verification result](automation.md#check-setup) to decide whether to read Up Next.

## Configuration errors

Use `pocketcastsctl config path` to locate your file. [Check recovery options](configuration.md#recover-a-damaged-configuration) before resetting it.
