---
name: pocketcasts-playback-verification
description: Verify PocketCastsCTL changes or diagnose playback regressions involving Web Player controls, managed local playback, now snapshots, process races or snapshot performance. Use for contributor testing and review. Excludes routine listening, queue management, account setup and release publishing.
---

# Verify PocketCastsCTL playback

Identify the command, selected episode and [playback source](../../../CONTEXT.md).
Web Player playback and local playback can coexist. An API session can resolve
an episode for either source. It proves neither player started. For a bug,
reproduce the failure in the closest fixture before changing behavior. For a
review, leave implementation untouched.

## Isolate the run

Use the checkout root on macOS. In the shell running tests, race checks and
the full gate, clear inherited opt-ins first.

```sh
unset POCKETCASTS_LIVE_BROWSER POCKETCASTS_SCOPE_LIVE_BROWSER POCKETCASTS_KEYCHAIN_LIVE
unset POCKETCASTS_LOCAL_AUDIO_FIXTURE POCKETCASTS_LOCAL_M4A_FIXTURE
unset POCKETCASTS_LOCAL_TAIL_M4A_FIXTURE POCKETCASTS_LOCAL_AAC_FIXTURE
```

Prefer fixture HTTP servers, fake browser execution, temporary state and
test-owned child processes. A temporary home alone cannot isolate browser
automation or Keychain. Even a local status read can reconcile saved state.
Never stop an existing player to make a test pass. Clean up only the children
and files created by the run. Keep tokens, cookies and media URLs out of logs.

Select the relevant checks below. Confirm each intended test actually ran.
A zero exit with no matching tests or skipped fixtures leaves a gap.

## Web Player and API

```sh
go test -count=1 -v ./internal/browsercontrol -run '^Test(ControllerStatusExtractsWebPlayerSnapshot|PlayAfterNavigationRejectsStaleDocument|DiaMissingNavigationIdentityStopsBeforeClick|ChromePendingNavigationDoesNotClickPreviousEpisode|PlayStaysOnNavigatedTab|AppleScriptMutationsStopOnError)$'
go test -count=1 -v ./internal/app -run '^Test(CollectNowSnapshotSharesOneRequest|NowSnapshotStartsIndependentCollectorsConcurrently|NowSnapshotCancellationReachesAllCollectors|NowProbeUsesOneManagerThroughRefresh)$'
```

- For `pc web play`, trace selection through navigation to the intended
  episode. A stale page must not receive the click. If a click may already
  have happened, do not retry automatically. Offline fixtures cannot establish
  what happened in a live tab.
- Keep [API authentication independent of browser control](../../../docs/adr/0001-separate-api-authentication-from-browser-control.md).
  Verify that `pc now` reads local playback and Up Next without creating a
  browser controller. Use `pc web status` for browser details and `pc auth verify`
  for explicit API checks. Verify cancellation reaches both dashboard collectors.

## Managed local playback

```sh
go test -count=1 -v ./internal/localplayback -run '^Test(SnapshotReconcilesStaleAndReusedPIDWithoutSignaling|DarwinProcessIdentityDetectsBirthMismatch|PauseResumeAndIdempotentStopUseObservedState|FailedStopPreservesPausedSnapshot|StopChecksPauseAcknowledgement|StopSuspendedNativeWorker|ResumeRequiresAudioConfirmation)$'
go test -count=1 -v ./internal/localplayback -run '^Test(ConcurrentControllerStartsAcrossProcessesLeaveOneManagedPlayer|StartDoesNotLaunchAfterCancellationDuringReplacement|StartCommitsAfterCallerCancellationAndRollsBackSaveFailure|LostStagedWorkerPreservesExistingPlayback|CommitRejectsMissingWorkerAcknowledgement)$'
```

- Follow the [process identity decision](../../../docs/adr/0003-identify-managed-local-playback-by-process-birth.md).
  Require the PID and kernel start time before signaling. A stale, reused
  or unverifiable PID must receive no signal. Check observed process state
  rather than trusting a saved pause flag.
- Exercise competing starts under the lifecycle lock. Require confirmed exit
  or identity change before replacement. Cancellation before launch prevents
  startup. After launch verify persistence or rollback, including a failed save.
- For Audio Queue handoff, check that preparation stays silent, the worker
  acknowledges running and ownership, and a failed handoff reaps its child.
  Immediate forced termination of a paused worker requires a v2 record,
  its matching pause lock and fresh birth-time and stopped-state checks.
  Older workers without that lock follow graceful termination and escalation.
  Verify resume waits for audio confirmation and a failed stop preserves state.

## Mac bookmarks

Check the matching listener, API endpoint, profile, podcast and episode with
synthetic credentials. Confirm that conflicting positions leave playback
unchanged when canceled or redirected. Check for exit 2 in scripts and
verify the displayed choice again before launch.

With mpv installed, run the silent generated-media tests. They use the null
audio output and a temporary home. The command fixture uses a loopback queue.

```sh
POCKETCASTS_TEST_MPV=1 go test -count=1 -v ./internal/localplayback ./cmd/pocketcastsctl -run '^Test(MPVBookmarkInterruptionAndEOF|MacBookmarkRoundTrip)$'
```

## Command behavior and handoff

```sh
go test -count=1 -v ./cmd/pocketcastsctl -run '^Test(CLISmokeQueueAPIPlayDryRun|CLISmokeLocalPlayDryRun|LocalLifecycleArgumentsNeverActOnHelpOrInvalidInput|LocalStatusJSONContract|InvocationAdaptersReachDashboard|RemovedPlaybackRoutes|PlaybackPositionResolution|PlaybackConflictPreservesPlayer|PlaybackChoiceRechecksFullPrecision)$'
```

For command changes, check stdout, stderr, status and resulting fixture state.
Dry runs prove selection and planning. For actual output or codec changes,
use the [opt-in audio fixtures](../../../docs/development.md#audio-fixtures) only
when audible playback is authorized and an output device is available. Use
synthetic media outside the checkout. Verify pause, resume, natural completion
and cleanup. Treat live browser access, Keychain writes and account changes
as separate actions requiring authorization.

Follow the checkout's [CI workflow](../../../.github/workflows/ci.yml).
Run `make verify` for local edits where available. The clean-checkout gate
`make release-check-ci` requires a clean snapshot containing the edits.
Keep both additional CI checks even when ordinary verification passes.

```sh
make test-race-local
make bench-local-ci
```

Check localplayback, app and command packages for races. Confirm stopped and
active snapshot benchmarks ran for 100 iterations with allocation reporting.
For performance claims, repeat `make bench-local` on the same machine and
toolchain before and after the change. Compare ns/op, B/op and allocs/op.
One CI run establishes coverage only.

Report revision, fixture paths exercised, outcomes, skipped checks and any
unverified live behavior. Keep [session evidence](../../../docs/agents/sessions.md)
outside the checkout.
