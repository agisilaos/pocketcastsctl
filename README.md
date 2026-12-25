# pocketcastsctl

Control Pocket Casts playback, Up Next, and API authentication from the command line on macOS.

[![release](https://img.shields.io/github/v/release/agisilaos/pocketcastsctl?display_name=tag&sort=semver)](https://github.com/agisilaos/pocketcastsctl/releases)
[![platform](https://img.shields.io/badge/platform-macOS-000000)](#)

Web Player controls use browser automation. API-backed queue commands use a separate API session, so signing the CLI in never requires opening or scripting a browser.

Supported browsers for automation depend on whether the macOS app is scriptable; you can set `--browser` to `chrome`, `safari`, `dia`, `arc`, `brave`, `edge`, or pass a custom app name with `--browser-app`. Safari, Chrome, and Dia have dedicated adapters; the remaining browser applications are best effort.

## Install

```bash
cd pocketcastsctl
mkdir -p bin
# Go 1.27.5 is the project toolchain.
go build -o ./bin/pocketcastsctl ./cmd/pocketcastsctl
./bin/pocketcastsctl help
```

To install the CLI on your command path from this source checkout:

```bash
go install ./cmd/pocketcastsctl
```

Go installs the binary into `GOBIN`, or `$(go env GOPATH)/bin` when `GOBIN` is unset. Add that directory to your `PATH`.

After a tagged release:

- Homebrew tap (macOS): `brew tap agisilaos/tap && brew install pocketcastsctl`
- Prebuilt tarballs: download from GitHub Releases (`pocketcastsctl_<ver>_darwin_<arch>.tar.gz`)

For local iteration:

```bash
make build   # builds ./pocketcastsctl
make test    # runs unit tests
make verify  # checks local changes without a release version or clean tree
make test-race-local  # runs focused lifecycle race tests
make bench-local  # benchmarks local snapshot hot paths
make test-scripts  # runs script failure-path tests
make test-scripts-cover  # runs scripts package coverage
make check-help-docs
make release-check-ci  # runs the complete validation gate from a clean checkout
make release-check VERSION=vX.Y.Z
make release-dry-run VERSION=vX.Y.Z
make release VERSION=vX.Y.Z
```

Automatic PR and push validation runs `make release-check-ci` once, including all package and script tests, vet, docs/help, module metadata, formatting, changelog checks, and a version-stamped build. CI also runs the focused lifecycle race tests and snapshot benchmarks. The `release-check` workflow provides the same validation gate on manual dispatch. Use `make test-scripts` for focused script iteration; it is already included in the complete gate.

### Everyday shortcuts

Run `pocketcastsctl queue` to list Up Next. It accepts the same flags as
`queue api ls`, including `--search`, `--limit`, `--json`, `--plain` and `--raw`.
For group help use `queue --help` or `help queue`. The existing `queue ls`
still reads the Web Player tab.

| Task | Web Player | Local audio |
| --- | --- | --- |
| Play queue item 3 | `pocketcastsctl play 3` | `pocketcastsctl play --local 3` |
| Pause | `pocketcastsctl pause` | `pocketcastsctl pause --local` |
| Resume | `pocketcastsctl web play` | `pocketcastsctl resume` |
| Check status | `pocketcastsctl status` | `pocketcastsctl status --local` |
| Stop | — | `pocketcastsctl stop` |

`play`, `pause` and `status` default to the Web Player even when local audio is active.
Put `--local` immediately after the command to select local playback.
`next`, `prev` and `toggle` always target the Web Player.
Preview either route with `play 3 --dry-run` or `play --local 3 --dry-run`.
Existing `local`, `web` and `queue api` commands keep their behavior.

#### Continue listening

```bash
pocketcastsctl continue --dry-run
pocketcastsctl continue
pocketcastsctl continue --local
```

With the optional alias, use `pc continue`. This checks live Up Next for
episodes with saved progress, excluding known completions. A single match
starts immediately. With several, choose the original queue number in a
terminal or press Enter to cancel. The CLI checks the chosen episode and
offset again before playback. Repeated entries share one choice. If the
episode has moved, the CLI follows its UUID. If it has left the queue,
finished, or lost its saved position, playback stops before launch.
Partial responses and conflicting progress records also prevent launch.

`--dry-run` lists the route and saved positions without starting a player.
Without a terminal, multiple matches print choices to stderr and exit 2.
No matches exit 1. Up Next doesn't report when you last listened, so the
picker keeps queue order. Publication dates and time elapsed don't establish
listening order. [Listening History](https://support.pocketcasts.com/knowledge-base/view-and-manage-listening-history-features-limitations-and-faqs/)
is separate and limited on the web.

The Web Player handles its own synced position. For local listening,
`continue --local` requires `mpv` (`brew install mpv`) to start at the saved
offset. This uses Pocket Casts progress, which can differ from your last
local position. To unpause the existing local player, use `resume`.
Use `web play` to resume the current Web Player episode.

#### Select an episode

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

Filtered listings keep their original positions. If the first result is
number 7, use `play 7` or `play --local 7`. For compatibility,
`play 1 --search Design` still means the first matching Web Player result.
Use `play index:7 --search Design` to require that position 7 matches.
Queue positions can change between commands.

Positions and IDs take priority over titles. A full UUID or unique prefix
selects the first occurrence of that episode. Prefixes must be unique across
the entire queue, even with `--search`. The listing expands conflicting IDs.
Eight or more digits are treated as an ID and never fall back to a position. Use `id:1234` for a shorter numeric prefix, `index:3`
for a position, or `title:1984` for a numeric or ID-like title. Queue edits
do not accept titles.

#### Optional pc alias

Run the line for your shell after loading completions. Add the same line to
your shell startup file to keep it across sessions.

| Shell | Command |
| --- | --- |
| Zsh | `eval "$(pocketcastsctl alias zsh)"` |
| Bash | `eval "$(pocketcastsctl alias bash)"` |
| Fish | `pocketcastsctl alias fish \| source` |

The generated shell function leaves an existing `pc` command alone. Check
`type pc` before using it. It forwards arguments unchanged, so `pc play 3`
uses the browser and `pc play --local 3` uses local audio.

### Shell completion

Generate a script with `pocketcastsctl completion bash`, `zsh`, or `fish`.
Completions suggest flags for the current command, browser names where
supported, and diagnostic codes for `doctor explain`.

For Bash, including the macOS system Bash:

```bash
mkdir -p ~/.local/share/pocketcastsctl
pocketcastsctl completion bash > ~/.local/share/pocketcastsctl/completion.bash
source ~/.local/share/pocketcastsctl/completion.bash
```

Add the source line to `~/.bash_profile` for login shells or `~/.bashrc` for
non-login interactive shells.

For Zsh:

```zsh
mkdir -p ~/.zsh/completions
pocketcastsctl completion zsh > ~/.zsh/completions/_pocketcastsctl
fpath=(~/.zsh/completions $fpath)
autoload -Uz compinit && compinit
```

Add the `fpath` line to `~/.zshrc` before `compinit`. If your configuration
already runs `compinit`, keep that invocation.

For Fish, the generated file loads automatically in new shells:

```fish
mkdir -p ~/.config/fish/completions
pocketcastsctl completion fish > ~/.config/fish/completions/pocketcastsctl.fish
```

Try pressing Tab after `pocketcastsctl queue api rm <episode-uuid> --d` (replace
`<episode-uuid>` with a UUID), `pocketcastsctl config show --sa`, or
`pocketcastsctl web login --browser c`.

## Usage

Show build metadata:

```bash
./bin/pocketcastsctl --version
./bin/pocketcastsctl help
./bin/pocketcastsctl now
./bin/pocketcastsctl now --watch
./bin/pocketcastsctl help setup
./bin/pocketcastsctl help queue api
```

`help` topics must match a complete command topic, such as `help auth login`
or `help queue api rm`. Unknown topics and extra trailing words return exit
status 2, with a diagnostic on stderr and root help on stdout.

Command flags may appear before or after positional arguments, including safety
flags such as `queue api rm <episode-uuid> --dry-run`. Use `--` to end flag
parsing when an argument begins with a dash. The shortcut selector `--local`
must immediately follow `play`, `pause` or `status` to choose the playback source.

Help and invalid arguments do not perform local playback actions.

Recommended first-run flow:

```bash
./bin/pocketcastsctl setup
./bin/pocketcastsctl queue api ls
./bin/pocketcastsctl queue api play 1
```

`doctor` reports browser automation and API-session health separately and suggests next actions.
`setup` is the guided onboarding command (`start` is kept as a deprecated alias).

Setup modes:

```bash
./bin/pocketcastsctl setup                 # full guided flow (interactive on TTY)
./bin/pocketcastsctl setup run --json      # non-interactive report; never prompts
./bin/pocketcastsctl setup check --plain   # quick readiness checks only
./bin/pocketcastsctl setup auth --no-input # prints exact auth follow-up commands
./bin/pocketcastsctl setup verify --json   # verify-only machine output
```

Setup reports use `warn` if any step warns or authentication is skipped, and
`fail` if a step fails. Warnings and skipped authentication still exit successfully;
blocking checks, verification failures, and config reload failures exit with code 1.
Authentication failures retain their underlying command's exit code.

Doctor modes:

```bash
./bin/pocketcastsctl doctor --quick
./bin/pocketcastsctl doctor --full
./bin/pocketcastsctl doctor --fix      # suggestions only; no changes made
./bin/pocketcastsctl doctor --fix --apply   # apply supported in-tool fixes
./bin/pocketcastsctl doctor --json
```

### I/O contract

- Primary command output is written to `stdout`.
- Diagnostics, warnings, prompts, and errors are written to `stderr`.
- For scripting:
  - Prefer `--json` where available for structured output.
  - Prefer `--plain` for stable tab/line-oriented output.
- `--json` and `--plain` are mutually exclusive for API-authentication commands;
  the deprecated `auth tabs` alias follows `web tabs`.
- Read/status commands now support machine-friendly output modes consistently:
  - See the contract table below.
- Destructive safety checks (for example `queue api rm` without `--force` in non-interactive mode) fail with a non-zero exit code and error text on `stderr`.

Output contract table:

| Command | Human | `--plain` | `--json` |
| --- | --- | --- | --- |
| `now` | dashboard with Web Player playback details | key/value lines | full snapshot object |
| `setup` | guided onboarding | key/value step report | structured step report |
| `doctor` | checklist | tab-separated checks | structured checks + counts |
| `web tabs` | URL list | URL list | JSON array of URLs |
| `auth login` | guided terminal login | status fields | structured result/error |
| `auth import-browser` | explicit session import | status fields | structured result/error |
| `auth refresh` | refresh result | status fields | structured result/error |
| `auth status` | checklist | key/value lines | status object |
| `auth verify` | checklist | key/value lines | verification object |
| `auth logout` | logout result/warning | status fields | structured result/warning |
| `web status` | single state line; `--details` adds snapshot rows | single state line; `--details` adds key/value rows | playback snapshot object |
| `local status` | human status line | key/value lines | `{ \"status\": ... }` |

### Playback (Web Player tab)

Open and sign into the Web Player, then control it independently from API authentication:

```bash
./bin/pocketcastsctl web login --browser dia
./bin/pocketcastsctl web tabs --browser chrome
./bin/pocketcastsctl web status
./bin/pocketcastsctl web status --details
./bin/pocketcastsctl web status --json
./bin/pocketcastsctl web toggle
./bin/pocketcastsctl web next
```

`web status --json` adds available `episode_title`, `podcast_title`, `position_seconds`, `duration_seconds`, and `progress_percent` fields alongside the existing `state`. State is derived from the primary Web Player audio element—not unrelated page-level Play buttons—and can be `playing`, `paused`, `loading`, `transition`, `no_episode`, or `unknown`. Missing metadata is omitted from JSON and shown as `unknown` in detailed human/plain output; a snapshot with state only remains successful.

Web Player flags:

- `--browser safari|chrome|dia` (default: `chrome`)
- `--browser-app <app>` selects an explicit browser application.
- `--url-contains <substring>` (default: `pocketcasts.com`) selects the tab for playback actions and status; `web login` uses `--url` instead.

On macOS, the CLI sends Apple Events directly to Google Chrome. Other browsers use `osascript`, which also handles Chrome when native tab discovery is unavailable. macOS may ask for Automation permission to control your browser.

When a Chrome read finds no matching tab, the CLI checks again briefly. Two identical, fully loaded tab lists confirm the miss. Loading tabs, `about:blank` documents, and changing tab lists keep the longer retry window. The CLI can miss a tab that opens or starts navigating after the second check.

After navigating to an episode, `queue api play` and `queue api pick` wait up to ten seconds for Play on the requested page. A redirect to a different URL can prevent playback. If a click may already have happened, the CLI stops and reports the error. Check the player before retrying.

Rich Web Player playback details also require the browser to allow JavaScript from Apple Events. Safari exposes this in Settings > Developer. Dia must be launched with `--enable-applescript-javascript`; `web login --browser dia` adds the flag automatically when Dia is not already running. If Dia is already running without it, quit Dia and rerun the login command. Dia supports rich status inspection, but some versions refuse scripted playback actions; the CLI verifies those actions and recommends Safari or Chrome instead of reporting false success. Dia must expose the current navigation entry ID for playback verification. The CLI reads Dia’s player state before clicking and checks the same document again after the click handler returns. If the change is unclear, the CLI rechecks status for half a second without repeating the click. Other browser applications are best effort and may not expose a compatible AppleScript interface.

### Now-playing cockpit

Use `now` as the main dashboard command:

```bash
./bin/pocketcastsctl now
./bin/pocketcastsctl now --watch --interval 3s
./bin/pocketcastsctl now --watch --max-updates 10
./bin/pocketcastsctl now --verify-auth
./bin/pocketcastsctl now --json
```

`now` merges a Web Player playback snapshot, local status, queue health, auth state, and next-action suggestions in one view. Web Player and local playback collection run concurrently with the API check. With `--verify-auth`, queue health and auth verification share one Up Next request and credential manager; successful authentication does not require a readable queue response. Watch mode reports positions observed from the player at each interval; it does not estimate progress between observations.

Watch mode starts immediately and fetches fresh data on every update. The interval (default 5 seconds) includes collection and rendering time. Slow updates skip missed intervals without overlapping or catching up. Watch leaves at least half an interval idle and waits at least one interval from the latest request, including a retry or authenticated replay. A shorter interval increases API traffic. After a queue failure, watch waits a full interval after rendering and honors longer `Retry-After` delays. An invalid or ambiguous delay, or one over 20 seconds, stops watch with an error before another request. Press Ctrl-C to cancel.

Use `--max-updates N` to stop watch mode after N snapshots; `0` (the default) is unlimited.

The combined API check has a six-second budget, including credential lookup and retries. Ordinary `now` makes one attempt; `now --verify-auth` allows two attempts and `auth verify` allows three. Verification retries HTTP 408, 429, and 5xx responses and recognized transient network errors, stopping when its deadline expires or the caller cancels. A 401 can trigger one token refresh and one authenticated replay. A failed refresh or replay ends the read, even for a transient error.

Sample output:

```text
POCKETCASTS NOW
========================================================================
Updated: 2026-02-13 22:39:30
Web    : PAUSED
Episode : Ep. 5 – A Deep Module
Podcast : Software Design Notes
Progress: 18:42 / 52:10 (35.9%)
Local  : STOPPED
Queue  : READY (4 items, 1 in progress) | next: Ep. 6 – On Being God
Auth   : CONFIGURED
------------------------------------------------------------------------
Recommended next actions:
  1. pocketcastsctl web toggle
  2. pocketcastsctl local pick --in-progress --recent
  3. pocketcastsctl queue api pick --recent
```

### Playback (Local, no browser)

Local playback prefers `mpv` and uses Pocket Casts progress (`playedUpTo`) when available. With the system `afplay` and no `mpv`, the CLI can stream MP3, compatible M4A with AAC audio, and AAC-LC in ADTS frames through macOS Audio Queue Services. Fast-start files put playback metadata near the beginning. The native player appears as `audioqueue` in local status.

The player checks the opening bytes for generic or missing media types and primes the native decoder before replacing playback. Streaming uses a bounded buffer and needs a working connection during playback. A broken connection can end playback early.

For MP3 files with a large leading ID3 tag (128 KiB or more), the native player can skip artwork and other metadata. It makes one additional request only when the server advertises byte ranges and provides a known length and a strong ETag. The player checks the returned range, file identity and MP3 frames on both sides of the claimed tag boundary before switching streams. If the check or decoder preparation fails, it continues with the original response.

For M4A files with metadata at the end, the player can fetch the metadata in one extra request while keeping the original audio stream open. This requires a known length, a strong ETag and byte ranges. It supports a single AAC track in one contiguous chunk, with a trailing `moov` box up to 1 MiB and a file size of at least 64 KiB. The player checks the sample sizes, timing and offset before moving a copy of the metadata in memory. Fast-start files need no extra request.

If the layout or format is unsupported, or the decoder cannot prepare the stream, the CLI downloads the original file for `afplay`. A custom `afplay` on PATH also keeps that behavior.

The player runs independently of the command that starts it. Local lifecycle commands are serialized across concurrent CLI processes, verify that a PID still refers to the player originally launched by pocketcastsctl, and observe the live process rather than trusting a saved paused flag. `local stop` is idempotent and confirms termination before returning.

Audio preparation may take up to two minutes when the `afplay` fallback must download media. Once preparation finishes, `local play` limits pre-launch lock acquisition and replacement work to five seconds; cancellation before launch prevents a new player from starting, while a player that has launched is either persisted or rolled back before the command returns.

Existing version 1 records for `mpv` and `afplay` still work. Native streams use version 2 so older CLIs will refuse to manage them. Stop a native stream before downgrading.

Legacy PID-only files do not contain a verifiable process identity. The first local command after upgrading discards that state without signaling its PID and prints a warning; a player started by an older version may continue until it exits. Downloaded `afplay` media is removed after stop or when a later lifecycle command reconciles naturally completed playback.

```bash
./bin/pocketcastsctl local pick
./bin/pocketcastsctl local pick --from-start
./bin/pocketcastsctl local play 3
./bin/pocketcastsctl local play --from-start 3
./bin/pocketcastsctl local pause
./bin/pocketcastsctl local resume
./bin/pocketcastsctl local stop
./bin/pocketcastsctl local status --json
```

Resume/start-offset behavior:

- `mpv` supports starting at saved progress (`playedUpTo`).
- Native streams and `afplay` start from the beginning. Pause and resume work during playback.
- If you want reliable resume-from-progress, install `mpv`:

```bash
brew install mpv
```

### Queue (best-effort, from Web UI)

`queue ls` reads visible episode links from the current Pocket Casts tab and prints them.

```bash
./bin/pocketcastsctl queue ls
./bin/pocketcastsctl queue ls --json
```

### API authentication

API authentication is independent from the browser configured for Web Player playback. Choose one of these first-run paths:

```bash
# Native Pocket Casts account: hidden password prompt, no browser interaction.
./bin/pocketcastsctl auth login --email person@example.com

# Automation: password comes from a secret manager over stdin and is never stored.
op read 'op://Private/Pocket Casts/password' | \
  ./bin/pocketcastsctl auth login --email person@example.com --password-stdin

# Existing social or native session: reads only Pocket Casts' auth cookie.
./bin/pocketcastsctl auth import-browser --browser dia
./bin/pocketcastsctl auth import-browser --browser chrome --profile 'Profile 1'
./bin/pocketcastsctl auth import-browser --browser safari
```

Terminal login and browser import resolve the active credential source before collecting or validating a replacement, then validate the candidate against the API before saving it. Access and refresh tokens are stored as separate, account/scope-aware macOS Keychain items; the JSON config contains only non-secret session metadata. The password and raw browser cookie are never stored or printed.

Saved sessions use one short-lived `/usr/bin/security` process to read the access item and then the optional refresh item. No credential cache is shared between CLI processes. Login, token exchange and candidate verification require a direct API endpoint. Use a base URL without a query or fragment. Redirected and partial responses are rejected.

```bash
./bin/pocketcastsctl auth status   # local and fast; no API call
./bin/pocketcastsctl auth verify   # verifies against the API
./bin/pocketcastsctl auth refresh  # forces refresh-token exchange
./bin/pocketcastsctl auth logout
```

Access tokens refresh proactively near expiry and once after a `401`. A process-only `POCKETCASTS_ACCESS_TOKEN` overrides Keychain and legacy credentials; it is never stored or refreshed. While that override is present, terminal login and browser import refuse to save a replacement—even with `--force`—because the replacement could not become active; unset the variable first. The dormant saved session and legacy credential remain unchanged on refusal. If the configured Keychain session is unavailable, the command fails explicitly instead of silently falling back to a plaintext legacy token.

Concurrent authentication commands serialize credential and session-metadata
writes. Refresh checks both stored tokens before exchange and before saving.
If it detects logout or replacement, the command discards its cached credentials
and stops. A conflicting account ID also stops refresh. Cleanup of a cancelled
installation can take up to three additional seconds. See
[the auth persistence decision](docs/adr/0005-serialize-saved-api-session-writes.md)
for lock ownership and partial-success behavior.

`auth sync`, `auth tabs`, and `auth clear` remain as deprecated compatibility
commands, with removal planned for `v0.3.0`. Use `auth import-browser`, `web tabs`,
and `auth logout` respectively.

### Queue (API, best effort)

This path calls Pocket Casts’ private API (`up_next/list`, `up_next/play_next`, and `up_next/remove`) with the active API session.

```bash
./bin/pocketcastsctl auth verify
./bin/pocketcastsctl queue api ls
./bin/pocketcastsctl queue api play 1
./bin/pocketcastsctl queue api pick --in-progress --recent
./bin/pocketcastsctl queue api bump 5 --dry-run
./bin/pocketcastsctl queue api move 5 2 --dry-run
./bin/pocketcastsctl queue api dedupe --dry-run
```

#### Podcast names in the terminal

`queue api ls` shows the podcast beside the episode at 90 columns or more.
The podcast column grows with the longest visible show name, up to 40% of
the space shared with episode titles. In narrower windows the podcast,
short ID and date move to a second line, where show names can use the
space left by the ID and date.
Very narrow windows drop the date first, then the ID. Long names and titles
end in an ellipsis. Filtered listings retain original queue positions. When a short ID
could match another episode or a queue position, the listing uses the full ID
if space permits.

After search and limit, the CLI makes at most one extra request to
`/user/episodes` for missing names. The lookup reuses the queue read’s credential
and never triggers a token refresh. It has a three-second timeout.
Unresolved shows display as `Unknown podcast`. Redirected output, `--plain`,
`--json` and `--raw` skip this lookup and keep their existing formats.

On macOS and Linux, the CLI caches podcast IDs and names for up to 24 hours
per entry in an encrypted `podcast-names` file under `pocketcastsctl-upnext-v1`
in the user cache directory. This is separate from the optional queue cache.
If HTTP headers require revalidation or allow less than 24 hours of reuse,
the CLI displays the returned names without saving them.
Switching profiles, endpoints or credentials (including token refresh) can
require a fresh lookup. Expired entries can remain on disk until replacement.

#### Up Next read retries

Up Next reads in `queue api` allow up to three attempts. A dropped connection gets one quick retry after 25 ms. If that fails, the final attempt retains the original recovery window. HTTP 408, 429, and 5xx responses use longer backoff. A valid `Retry-After` can extend the wait. If it is ambiguous or exceeds the remaining budget, the CLI returns the server error. A 401 with a `Retry-After` header stops without refreshing. Other permanent failures stop immediately, regardless of the diagnostic text. These retries never repeat a queue mutation or a playback action.

#### Optional cache for repeated reads

By default each command fetches a fresh queue. On macOS and Linux, set `POCKETCASTS_UP_NEXT_CACHE=1` to let repeated listings and one-shot dashboards reuse a queue for up to five seconds from the start of the request.

```bash
POCKETCASTS_UP_NEXT_CACHE=1 ./bin/pocketcastsctl queue api ls
POCKETCASTS_UP_NEXT_CACHE=1 ./bin/pocketcastsctl queue api ls --search news
POCKETCASTS_UP_NEXT_CACHE=1 ./bin/pocketcastsctl now
```

Listings and dashboards use separate snapshots. Edits on another device or a server-side session revocation can take up to five seconds to appear. Unset the variable for a live read. Raw output, watch and interactive modes, auth checks, pickers, playback, reorder previews and mutations always use live data. A displayed index may change before you play it.

Each read resolves credentials normally. Snapshots are encrypted and bound to the active credential, API endpoint, request headers and config profile. Two private files under `pocketcastsctl-upnext-v1` in the user cache directory can remain on disk after expiry. Hits never extend the deadline. The CLI invalidates snapshots on queue writes, session changes and rejected credentials. Missing, unsafe, corrupt or expired entries fall back to the API. Only complete, recognized lists up to 2 MiB with compatible HTTP caching directives are eligible.

#### Queue safety

**Queue reordering is preview-only.** Clearing and rebuilding Up Next can lose entries if a request fails. Other reorder methods can overwrite edits from another device. When `bump`, `move`, or `dedupe` would change the queue, the command exits with status 1 before sending any changes. Use `--dry-run` to preview the change. Requests that already match the queue still succeed.

Previews and no-op checks require a complete, direct queue response. Custom API base URLs can include a path prefix. Up Next requests reject redirects and base URLs with queries or fragments because they can route a POST to the wrong endpoint.

Numeric selectors address a specific queue occurrence. A UUID selector addresses its first occurrence. The `dedupe` preview keeps that first occurrence and lists later occurrences for removal.

For a recognized empty queue, `queue api ls --json` prints `[]`, the plain listing prints no items, and `now` reports the queue as empty. An unknown response shape is not treated as empty: playback and reorder commands report a parse failure, while the listing keeps its response fallback for inspection. Use `queue api ls --raw` to print the original response, even when its shape or JSON cannot be parsed.

A recognized queue array determines membership and order. Episode metadata
elsewhere in the response cannot replace that array; malformed queue entries
produce a parse failure.

`doctor explain <code>` explains specific doctor failure/warning codes and the fastest fix:

```bash
./bin/pocketcastsctl doctor explain doctor.auth.invalid
./bin/pocketcastsctl doctor explain doctor.auth.session_missing --json
```

Transient API or network warnings suggest retrying verification or inspecting the API response; they do not imply that the API session is invalid. A rejected session suggests login or browser session import. Legacy plaintext credentials retain migration guidance to a saved API session.

`doctor --fix` only prints guidance. Adding `--apply` can create a missing default config with `config init`; it does not log in, import credentials, change browsers, or install tools. Check statuses describe the state before repairs; applied repair failures also make the command exit unsuccessfully. Rerun Doctor to check the resulting state.

Deprecated short aliases (still work for now, but print warnings):

```bash
./bin/pocketcastsctl ls
./bin/pocketcastsctl pick
./bin/pocketcastsctl rm <episode-uuid>
```

The interactive picker uses `fzf` when available (nice arrow-key selector). If `fzf` is unavailable or fails, it falls back to a simple numbered prompt. Pressing Escape or Ctrl-C in `fzf` cancels the command without opening the fallback prompt.

With `queue api pick --no-play`, stdout contains only the selected UUID; the
fallback menu and prompt go to stderr.

Time spent choosing an episode or confirming removal does not consume the
following operation's 15-second budget.

Picker filters:

- `--recent`: sort episodes by publish time (newest first)
- `--unplayed`: only episodes without saved progress
- `--in-progress`: only episodes with saved progress

These are available on both `queue api pick` and `local pick`.

If `queue api` commands still return `401 Unauthorized` after their automatic refresh retry, create or import a fresh session:

```bash
./bin/pocketcastsctl auth login
./bin/pocketcastsctl auth import-browser --browser dia
```

Remove from Up Next:

```bash
./bin/pocketcastsctl queue api rm --dry-run <episode-uuid>
./bin/pocketcastsctl queue api rm --force <episode-uuid>
```

By default, `queue api rm` prompts for confirmation on TTY. In non-interactive mode, you must pass `--force` (or use `--dry-run`).

Play a specific item from Up Next:

```bash
./bin/pocketcastsctl queue api ls
./bin/pocketcastsctl queue api play 3
```

Add “Play Next” (requires episode fields observed in HAR; easiest is `--episode-json`):

```bash
./bin/pocketcastsctl queue api add --episode-json '{"uuid":"...","podcast":"...","published":"...","title":"...","url":"..."}'
```

### HAR diagnostics

Inspect the original capture before creating a copy that is safer to share:

```bash
./bin/pocketcastsctl har summarize capture.har
./bin/pocketcastsctl har graphql capture.har
./bin/pocketcastsctl har redact capture.har capture.redacted.har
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
outputs are written atomically with owner-only (`0600`) permissions. Because body
values are removed, run `har graphql` on the original capture first. Treat the
original HAR as sensitive and review redacted files before sharing them.

## Config + environment

Show the config path and non-secret settings. Legacy `api_headers.Authorization`
is still read for migration compatibility when no environment override or saved
Keychain session takes precedence, and is redacted by default. Migrate it with
`auth login` or `auth import-browser`; no removal release is currently specified
for this legacy config field:

```bash
./bin/pocketcastsctl config path
./bin/pocketcastsctl config show
./bin/pocketcastsctl config show --saved
./bin/pocketcastsctl config show --json
./bin/pocketcastsctl config show --json --reveal-secrets
./bin/pocketcastsctl config set browser safari
```

`config show` displays the effective runtime configuration after defaults and
environment settings are resolved. `config show --saved` displays only known
values actually present in the file. `config set browser` persists the Web
Player browser and clears a stale application-name override. `config init`
creates a missing config and refuses to replace an existing file; use
`config init --force` for an explicit reset or recovery from malformed JSON.

Malformed or unreadable config stops commands that consume runtime settings
before browser, credential-store, or API setup begins. Recovery and
config-independent commands remain available: help and version output,
completion generation, HAR diagnostics, `config path`, `config init`,
`doctor explain`, and `local pause|resume|stop|status`. If `setup run` cannot
reload config after its authentication step, it reports a failed `config` step
in the selected output format and stops before API verification.

Environment overrides:

- `POCKETCASTS_CONFIG` (override config file path)
- `POCKETCASTS_BROWSER`
- `POCKETCASTS_BROWSER_APP`
- `POCKETCASTS_URL_CONTAINS`
- `POCKETCASTS_API_BASE_URL`
- `POCKETCASTS_UP_NEXT_CACHE` (set to `1` to cache read-only queue displays for five seconds)
- `POCKETCASTS_ACCESS_TOKEN` (process-only override; never persisted or refreshed)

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

## Release

Ask an agent to prepare the changelog from commit and PR evidence, review and commit it, then validate and publish:

```bash
make changelog-context VERSION=vX.Y.Z
make release-check VERSION=vX.Y.Z
make release-dry-run VERSION=vX.Y.Z
make release VERSION=vX.Y.Z
```

Every new changelog bullet links to its pull request or direct commit. The approved changelog section becomes the GitHub Release notes. The dry run builds both macOS archives and checksums and renders the Homebrew formula without remote writes.

After argument, branch and checkout checks, dry-run and publish run the shared `scripts/release-check.sh` readiness gate. Publish requires `main`; dry-run permits other branches with a warning. Both recheck tag conflicts after building. CI uses `make release-check-ci` to validate the top changelog version even when its tag already exists.

See `RELEASING.md` for the agent authoring policy and full runbook. Release scripts are `scripts/changelog-context.sh`, `scripts/release-check.sh`, and `scripts/release.sh`. Homebrew tap updates use configurable HTTPS through `HOMEBREW_TAP_URL`.

## Docs

- CLI help snapshots: `docs/help/root.txt`, `docs/help/start.txt`
- Product roadmap: `ROADMAP.md`
- Release history: `CHANGELOG.md`

The registry in `scripts/help-snapshots.txt` maps each snapshot filename to its
CLI help command. Go golden tests and documentation checks use the same files.
From the repository root, check, regenerate after a help change, then check again:

```bash
make check-help
scripts/update-help.sh
make check-help
```

Checks fail for stale, missing, or unregistered files. Add new snapshot commands
to the registry; remove obsolete files from `docs/help` when removing an entry.
Use `scripts/update-help.sh --help` for options, including `--out-dir <path>` to
generate or check snapshots in a scratch directory.

## Roadmap

See `ROADMAP.md` for shipped milestones, outstanding live browser verification,
and ongoing reliability and delivery work.
