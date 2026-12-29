# Development

## Build and test

Use Go 1.27.5 on macOS. Run these commands from the repository root.

For a guide edit, run `make docs-check`. It checks local files, links to
Markdown headings, key README bookmarks and help snapshots offline. When
moving a section, update incoming links and keep an explicit anchor for
existing bookmarks.

```bash
make build       # Build ./pocketcastsctl
make test        # Run all Go packages, including the script tests
make verify      # Check local changes, including vet, tests, docs and help
```

`make verify` works in a modified checkout. Push and pull request CI runs
`make release-check-ci` from a clean checkout, plus `make test-race-local`
and `make bench-local-ci`. The manual release-check workflow runs the
clean-checkout gate too.

See the [code map](README.md#cli-command-layout) and [session workflow](agents/sessions.md).

## Focused checks

Run these in a shell with the live browser, Keychain and audio fixture
variables unset. The [playback verification guide](../.agents/skills/pocketcasts-playback-verification/SKILL.md#isolate-the-run)
lists the variables and how to isolate a run.

### Commands and browser retries

Check the top-level test names in the verbose output. `web login` and
`web tabs` have their own tests. The last command exercises startup retry
decisions with a virtual clock.

```bash
go test ./cmd/pocketcastsctl -count=1 -v -run '^Test(RunQueueAPIAdd|CLISmokeQueueAPIPlay|PickRequires|QueuePick)'
go test ./cmd/pocketcastsctl -count=1 -v -run '^TestRunWeb(Login|Tabs)'
go test ./cmd/pocketcastsctl -count=1 -v -run '^Test(RunAuth|Auth)'
go test ./cmd/pocketcastsctl -run '^TestPlaybackStart' -count=100
```

- **Browser control** — [Startup retries](../cmd/pocketcastsctl/playback_retry_test.go), [navigation and Dia](../cmd/pocketcastsctl/cmd_picker_webplay_retry_test.go) and [fake AppleScript execution](../internal/browsercontrol/controller_exec_test.go).
- **API and dashboard** — [HTTP behavior](../internal/pocketcasts/client_http_test.go), [queue status](../internal/app/now_queue_test.go), [auth verification](../internal/app/auth_verify_test.go), [shared requests](../internal/app/now_probe_test.go), [credential changes](../internal/app/upnext_probe_test.go) and [deadlines](../internal/app/upnext_probe_context_test.go).
- **Saved sessions** — [Concurrent updates](../internal/authn/session_concurrency_test.go), [cross-process writes](../internal/authn/session_persistence_process_test.go), [metadata failures](../internal/authn/authn_test.go) and [credential failures](../internal/authn/credentials_test.go).

### Coverage, races and benchmarks

`make test-scripts-cover` runs the script tests. Its percentage measures only
the Go command runner in [runner.go](../scripts/runner.go). The tests exercise
shell and Python scripts, but Go cannot measure coverage inside those scripts.

```bash
go test -cover ./internal/pocketcasts ./internal/browsercontrol ./internal/authn ./internal/localplayback ./internal/app
make test-scripts
make test-scripts-cover
make test-race-local
make bench-local
go test ./internal/authn -run '^$' -bench '^BenchmarkSessionResolution$' -benchmem
```

Compare stopped and active playback snapshots on the same machine, including
allocations. The session benchmark uses an in-memory store.

## Live session checks

These macOS checks are opt-in. The [Keychain test](../internal/authn/keychain_live_test.go)
writes, reads and deletes disposable items. It leaves the saved session alone.

```bash
POCKETCASTS_KEYCHAIN_LIVE=1 go test ./internal/authn -count=1 -v \
  -run '^TestLiveKeychainStoreRoundTrip$' -bench '^BenchmarkLiveKeychainLoad$' -benchtime=15x
```

The [browser test](../internal/authn/browser_live_test.go) reads an existing
Pocket Casts cookie and validates it against the live API without saving it.
Choose a signed-in browser (`dia`, `chrome` or `safari`).

```bash
POCKETCASTS_LIVE_BROWSER=dia go test ./internal/authn -run '^TestLiveBrowserSession$' -count=1 -v
```

## Audio fixtures

These optional macOS checks play quiet, four-second samples over loopback.
They require `ffmpeg` and a working output device. Each recipe creates its
own temporary directory. Check for skipped tests in the verbose output.

### MP3

Check playback, pause, resume, natural completion and cleanup. The streaming
tests cover generic and missing content types, starting before artwork
arrives and rejecting substituted audio.

```bash
fixtures=$(mktemp -d) &&
  ffmpeg -f lavfi -i sine=frequency=440:duration=4 -af volume=0.005 -b:a 128k "$fixtures/test.mp3" &&
  POCKETCASTS_LOCAL_AUDIO_FIXTURE="$fixtures/test.mp3" \
    go test -count=1 -v ./internal/localplayback \
    -run '^Test(NativeQueuePauseAndNaturalEnd|GenericMP3StreamsBeforeEOF|MP3RangeBeforeArtwork|MP3RangeRejectsPlayableSubstitution)$'
```

### M4A with trailing metadata

Check preparation before the download finishes, byte-for-byte fallback,
pause, resume and natural completion.

```bash
fixtures=$(mktemp -d) &&
  ffmpeg -f lavfi -i 'anoisesrc=duration=4:amplitude=0.0005:sample_rate=44100:seed=1' \
    -ac 2 -c:a aac -b:a 192k -movie_timescale 44100 "$fixtures/tail.m4a" &&
  POCKETCASTS_LOCAL_TAIL_M4A_FIXTURE="$fixtures/tail.m4a" \
    go test -count=1 -v ./internal/localplayback -run '^TestTailMovieNative$'
```

### Fast-start M4A and AAC

Check preparation before the download finishes, pause, resume and natural
completion. The M4A test also cuts the response short while advertising its
shorter length.

```bash
fixtures=$(mktemp -d) &&
  ffmpeg -f lavfi -i sine=frequency=440:duration=4 -af volume=0.005 -ac 2 \
    -c:a aac -b:a 128k -movflags +faststart "$fixtures/test.m4a" &&
  ffmpeg -i "$fixtures/test.m4a" -c copy -f adts "$fixtures/test.aac" &&
  POCKETCASTS_LOCAL_M4A_FIXTURE="$fixtures/test.m4a" \
  POCKETCASTS_LOCAL_AAC_FIXTURE="$fixtures/test.aac" \
    go test -count=1 -v ./internal/localplayback \
    -run '^Test(AACNativePlayback|M4ARejectsShortenedBodyBeforeHandoff)$'
```

## Help snapshots

The [registry](../scripts/help-snapshots.txt) maps [root help](help/root.txt)
and [setup help](help/setup.txt) to their CLI commands. Go golden tests and
documentation checks use the same files. Check the snapshots, regenerate
them after a help change, then check again.

```bash
make check-help
scripts/update-help.sh
make check-help
```

Each registry line pairs a unique `.txt` filename with a unique `help` topic,
separated by one tab. Use `help` alone for the root. Filenames must be distinct
even on case-insensitive volumes. Remove obsolete files from `docs/help` when
removing an entry. The generator captures both output streams and rejects empty help.

Preview the entire change without updating the checkout. A diff exits 1 when
the generated files differ. Use a fresh directory because the generator
rejects unrelated entries and linked output directories.

```bash
(
  scratch=$(mktemp -d) || exit 1
  trap 'rm -rf "$scratch"' EXIT
  scripts/update-help.sh --out-dir "$scratch" &&
    diff -ru docs/help "$scratch"
)
```

## Record the README demo

On macOS, install `mpv` and Python 3 with Pillow. Pass the released binary to the recorder from the repository root.

```bash
pocketcastsctl --version
python3 docs/assets/record.py "$(command -v pocketcastsctl)"
```

The recorder runs the CLI in a temporary home with a loopback queue, a fake token and a silent WAV file. It captures terminal output and renders the commands with simulated typing in `docs/assets/terminal.gif`. Review the GIF before committing it.

## Release

Follow the [release runbook](../RELEASING.md). Before tagging, update the README
examples and links to the tagged README and all seven [user guides](../README.md#docs).
Keep earlier upgrade instructions and link to any new migration steps before
installation. Move shipped items from “Coming next” into the relevant sections
and guides. Remove the empty section and all links to it.

Run `go test ./cmd/pocketcastsctl -run '^TestReleaseDocs'` to check that the
README and guides target the version at the top of `CHANGELOG.md`.

[All guides](../README.md#docs) · [Quick start](../README.md#quick-start)
