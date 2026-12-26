# Documentation

## Core

- [Quick start](../README.md#quick-start) and [user guides](../README.md#docs)
- [Development and contributing](development.md)
- Roadmap: `../ROADMAP.md`
- Release history: `../CHANGELOG.md`
- Domain vocabulary: `../CONTEXT.md`
- Architecture decisions: `adr/`
- [Agent sessions and direct landing](agents/sessions.md)

## Help Snapshots

- Root command help: `help/root.txt`
- Setup help: `help/setup.txt`

Snapshot registry: `../scripts/help-snapshots.txt`. Generation and checks use
`../scripts/update-help.sh`; see [Help snapshots](development.md#help-snapshots) for the check/update workflow.

## CLI Command Layout

- Entry and shared helpers: `../cmd/pocketcastsctl/main.go`
- Per-command dependencies, browser environment and help probes live in `../cmd/pocketcastsctl/invocation.go`.
- `../cmd/pocketcastsctl/terminal.go` binds input, output, diagnostics, executable lookup and display environment access. Tests supply streams per invocation.
- Config command handling: `../cmd/pocketcastsctl/cmd_config.go`
- Setup/start flows: `../cmd/pocketcastsctl/cmd_setup.go`
- Now dashboard flow: `../cmd/pocketcastsctl/cmd_now.go`
- Web and HAR handlers: `../cmd/pocketcastsctl/cmd_web_har.go`, `../cmd/pocketcastsctl/cmd_web_login.go`
- Playback snapshot output helpers: `../cmd/pocketcastsctl/playback_output.go`
- Completion command and shell scripts: `../cmd/pocketcastsctl/cmd_completion.go`
- Shared utility helpers and types: `../cmd/pocketcastsctl/cmd_shared_helpers.go`
- Web-player launch and interactive picker helpers: `../cmd/pocketcastsctl/cmd_picker_webplay.go`
- Auth handlers: `../cmd/pocketcastsctl/cmd_auth.go`, `../cmd/pocketcastsctl/cmd_auth_login.go`, `../cmd/pocketcastsctl/cmd_auth_import_browser.go`, `../cmd/pocketcastsctl/cmd_auth_logout.go`, `../cmd/pocketcastsctl/cmd_auth_status_verify.go`, and `../cmd/pocketcastsctl/cmd_auth_refresh.go`
- API-session lifecycle, Keychain storage, and browser-cookie import: `../internal/authn/`
- Credential precedence lives in `../internal/authutil/source.go` and partial writes in `../internal/authn/persistence_error.go`.
- Auth persistence ownership and partial-success semantics: `adr/0005-serialize-saved-api-session-writes.md`
- Config writers share the directory lock and publication states in `../internal/config/writer.go`.
- Queue handlers: `../cmd/pocketcastsctl/cmd_queue_dispatch.go`, `../cmd/pocketcastsctl/cmd_queue_api_ls.go`, `../cmd/pocketcastsctl/cmd_queue_api_mutations.go`, `../cmd/pocketcastsctl/cmd_queue_api_play_pick.go`, `../cmd/pocketcastsctl/cmd_queue_api_reorder.go`, `../cmd/pocketcastsctl/cmd_queue_helpers.go`, `../cmd/pocketcastsctl/cmd_queue_fetch.go`
- The display and podcast name caches share location, clock and eligibility rules in `../internal/upnextcache/policy.go`. Only listings and one-shot dashboards can reuse a queue.
- Browser retry and auth recovery helpers: `../cmd/pocketcastsctl/cmd_retry.go`
- Up Next auth and queue probe: `../internal/app/upnext_probe.go`
- Dashboard states and suggested command arguments live in `../internal/app/now.go`. See [automation results](automation.md#session-and-dashboard-results).
- [Read budgets](queue.md#up-next-read-retries) live in `../internal/upnextretry/policy.go`. Server delays are handled in `../internal/retryafter/`.
- Shared flag parsing/usage helpers: `../cmd/pocketcastsctl/flag_helpers.go`
- Managed local-playback lifecycle, process identity, persistence, and locking: `../internal/localplayback/`
- Other command handlers: `../cmd/pocketcastsctl/cmd_local.go`, `../cmd/pocketcastsctl/cmd_doctor.go`, `../cmd/pocketcastsctl/help.go`

## Release

- [Release workflow and scripts](../RELEASING.md)

## Testing Notes

- Targeted coverage command for lower-level packages:
  - `go test -cover ./internal/pocketcasts ./internal/browsercontrol ./internal/authn ./internal/localplayback ./internal/app`
- Local-playback race and performance checks:
  - `make test-race-local`
  - `make bench-local`
  - The native audio tests check streaming before EOF for generic and missing content types and verify that a validated MP3 range can start before the artwork arrives. The playback test plays a quiet four-second MP3 over loopback and checks pause, resume, natural completion and cleanup. It requires a working output device. Generate your own fixture with `ffmpeg -f lavfi -i sine=frequency=440:duration=4 -af volume=0.005 -b:a 128k test.mp3` outside the checkout. Run `POCKETCASTS_LOCAL_AUDIO_FIXTURE=/absolute/path/to/test.mp3 go test -count=1 -run '^Test(NativeQueuePauseAndNaturalEnd|GenericMP3StreamsBeforeEOF|MP3RangeBeforeArtwork|MP3RangeRejectsPlayableSubstitution)$' ./internal/localplayback` on macOS.
  - To test trailing M4A metadata on macOS, generate a quiet four-second file outside the checkout with `ffmpeg -f lavfi -i 'anoisesrc=duration=4:amplitude=0.0005:sample_rate=44100:seed=1' -ac 2 -c:a aac -b:a 192k -movie_timescale 44100 tail.m4a`. Run `POCKETCASTS_LOCAL_TAIL_M4A_FIXTURE=/absolute/path/to/tail.m4a go test -count=1 -run '^TestTailMovieNative$' ./internal/localplayback` with a working output device. This checks preparation before EOF, byte-for-byte fallback, pause, resume and natural completion.
  - For the AAC playback tests, generate a four-second stereo file outside the checkout with `ffmpeg -f lavfi -i sine=frequency=440:duration=4 -af volume=0.005 -ac 2 -c:a aac -b:a 128k -movflags +faststart test.m4a` and remux it with `ffmpeg -i test.m4a -c copy -f adts test.aac`. Run `POCKETCASTS_LOCAL_M4A_FIXTURE=/absolute/path/test.m4a POCKETCASTS_LOCAL_AAC_FIXTURE=/absolute/path/test.aac go test -count=1 -run '^Test(AACNativePlayback|M4ARejectsShortenedBodyBeforeHandoff)$' ./internal/localplayback`. Both files exercise preparation before EOF, pause, resume and natural completion. The M4A test also cuts the response short while advertising its shorter length.
  - Snapshot benchmarks cover stopped and active lifecycle reads with allocation reporting; compare results on the same machine rather than treating one machine's timings as universal.
- Command-contract coverage examples:
  - `go test ./cmd/pocketcastsctl -run 'TestRunQueueAPI(Add|Play|Pick)|TestRunAuth(Login|Tabs|Sync)'`
- HTTP/API behavior tests for Pocket Casts client live in: `../internal/pocketcasts/client_http_test.go`
- Web Player startup retries use virtual time in `../cmd/pocketcastsctl/playback_retry_test.go`. Run `go test ./cmd/pocketcastsctl -run '^TestPlaybackStart' -count=100` to exercise retry decisions without browser processes. Navigation and Dia verification use fake browser processes in `../cmd/pocketcastsctl/cmd_picker_webplay_retry_test.go`.
- Browser AppleScript execution/parsing tests with a fake `osascript` binary live in: `../internal/browsercontrol/controller_exec_test.go`
- App-layer queue/auth status tests live in: `../internal/app/now_queue_test.go`, `../internal/app/auth_verify_test.go`
- Shared-request, credential-rotation, deadline, and retry regressions: `../internal/app/now_probe_test.go`, `../internal/app/upnext_probe_test.go`, `../internal/app/upnext_probe_context_test.go`
- Auth session rechecks and cross-process persistence regressions: `../internal/authn/session_concurrency_test.go`, `../internal/authn/session_persistence_process_test.go`
- Auth credential/metadata failure behavior: `../internal/authn/authn_test.go`, `../internal/authn/credentials_test.go`
- Controlled auth benchmarks with an in-memory store run with `go test ./internal/authn -run '^$' -bench '^BenchmarkSessionResolution$' -benchmem`.
- On macOS, `POCKETCASTS_KEYCHAIN_LIVE=1 go test ./internal/authn -run '^TestLiveKeychainStoreRoundTrip$' -bench '^BenchmarkLiveKeychainLoad$' -benchtime=15x -count=1` writes, reads and deletes disposable Keychain items. It does not use a saved session.
- Opt-in, non-persisting browser smoke test: `POCKETCASTS_LIVE_BROWSER=dia go test ./internal/authn -run TestLiveBrowserSession -count=1`
- Script harness coverage command: `make test-scripts-cover`

## Research Notes

- [Why Up Next reordering is preview-only](research/queue-sync.md)
- Web Player playback snapshot evidence: `research/web-player-playback-snapshot-2026-08-22.md`
