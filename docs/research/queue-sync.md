# Why Up Next reordering is preview-only

In tests on a disposable account on December 24, 2026, two writers
could both receive HTTP 200 while one writer’s change disappeared.
Even a successful readback of the requested order could hide a lost
addition from another device.

The CLI therefore [previews queue reorders](../queue.md#queue-safety).
If `bump`, `move` or `dedupe` would change the queue, the command refuses
to write. A safe implementation would need evidence that the server
atomically rejects stale writes or preserves concurrent edits.

## What a local backup misses

In the original simulation, a server returned A and B on both reads,
then appended C just before applying the replacement. The client read
back B and A and reported success. Neither the backup nor a third read
could reveal that C was lost. The archived prototype’s regression test
checks that the client now refuses this write.

## Disposable account result, 2026-12-24

The production API **applied a stale replacement** with the candidate
wire format from the archived prototype (`8b0c251`). A separate runner
used a fresh password login, checked the returned identity, and seeded
three public episodes on an empty disposable account.
Both requests in this table preserved membership.

| Request | Base revision | modified (ms) | HTTP | Verified order | New revision |
| --- | --- | --- | --- | --- | --- |
| Fresh ABC to BAC | 1798126882380 | 1798126884466 | 200 | BAC | 1798126884802 |
| Stale ABC to CBA | 1798126882380 | 1798126886915 | 200 | CBA | 1798126887247 |

Two list reads confirmed each order and revision. A separate login and
two more reads confirmed CBA. This rules out relying on the supplied
revision for atomic conflict protection. This replacement trial stopped
before testing concurrent additions, simultaneous writers or deletion.
The following sections describe separate experiments.

The list also returned an empty `alternateEnclosures` array on seeded
episodes. The runner allowed that empty array and sent only the five
candidate fields. The prototype’s stricter snapshot check would
have rejected this list before dispatch.

## Single-episode moves on the disposable account, 2026-12-24

Both version 2 move endpoints lost concurrent edits. The runner
checked the disposable email and UUID on login and matched the full
episode records to four pinned public fixtures. Each trial used independent
HTTPS requests and two full reads separated by a delay. A–D denote UUIDs.

- `play_next(A)` took CBA to CAB. Targeting the first item with
  `play_next(C)` took CBA to BCA. The observed destination was position two.
- `play_last(A)` took CAB to CBA. Repeating either move preserved a single
  occurrence and advanced the revision. Two simultaneous adds of the same
  absent UUID also left one copy in one trial per endpoint.
- In eight paired trials without a revision, a move raced with adding or
  removing an unrelated D. Both requests returned 200 each time. Three of
  four adds were missing and three of four removals left D present. Both
  move endpoints exhibited both failures. These counts describe only this
  run. Two move-vs-move trials each produced an order consistent with one
  serial execution.

### Two distinct sessions with the same revision

Both writers sent the same current `serverModified` decimal string and
overlapped on separate connections. Both returned HTTP 200. Either serial
order should have preserved D. Both sessions instead saw the move alone.

| Base | Revision | Move and reply | Add and reply | Expected | Final |
| --- | --- | --- | --- | --- | --- |
| CBA | 1798127122640 | play_next A → CAB | play_last D → CBAD | CABD | CAB |
| CAB | 1798127132203 | play_last A → CBA | play_next D → CDAB | CDBA | CBA |

A backup and successful readback of the mover's desired order would miss
the loss in both cases. Local locks cannot serialize other devices.

### Stale requests and duplicates

After a completed addition, a stale move of another UUID preserved the
addition in one trial per endpoint. After a completed removal, a stale
move of the removed UUID added it back for both endpoints. Each stale
request supplied the earlier revision as a string and returned 200.

To attempt a duplicate fixture only on the disposable account, action 5
sent CBADD and CDBAD. Readback was CBAD and CDBA respectively. Neither
seed produced two stored copies, so behavior on pre-existing duplicates
remains unknown. The final two reads confirmed the starting order CBA.

## Mobile sync experiments, 2026-12-24

The [Android sync service](https://github.com/Automattic/pocket-casts-android/blob/ef481eefe27cb4cf81060fc5fc1b9e3a773c508e/modules/services/servers/src/main/java/au/com/shiftyjelly/pocketcasts/servers/sync/SyncService.kt#L107-L112)
sends JSON or Protobuf to the same `/up_next/sync` endpoint.
The [iOS sync task](https://github.com/Automattic/pocket-casts-ios/blob/41481bd18cf79c9fb6eac365913424ff358e736a/Modules/Sources/PocketCastsServer/Public/Sync/UpNextSyncTask.swift#L99-L170)
uses Protobuf. Both the [Android schema](https://github.com/Automattic/pocket-casts-android/blob/ef481eefe27cb4cf81060fc5fc1b9e3a773c508e/modules/services/protobuf/src/main/proto/sync_api.proto#L360-L407)
and [iOS bindings](https://github.com/Automattic/pocket-casts-ios/blob/41481bd18cf79c9fb6eac365913424ff358e736a/Modules/Sources/PocketCastsServer/Private/Protobuffer/api.pb.swift#L4199-L4235)
have an unused repeated string field `upNext.order`. Neither client sets
it in its sync builder. There is no separate move-by-position action in
the inspected clients.

Using disposable credentials and the same three pinned episodes, the
runner encoded mobile requests with version "2", device time, numeric
server revision and, for Protobuf, a test device ID and octet-stream
headers. Android Protobuf included model "mobile". The iOS shape omitted
model. The runner used the webplayer login scope and simulated the mobile
protocols. No mobile device was involved and no CLI settings changed.

- All three formats returned HTTP 400 for a fresh UUID order alone and
  for an order plus a play-last action on the existing tail. The queue
  stayed CBA. These failures do not establish conflict detection.
- Action 5 succeeded on a fresh revision in each format. A second request
  with that same revision and a later modification time also applied in
  each format. Android Protobuf went CBA → BAC → ACB, iOS Protobuf
  ACB → CBA → BAC and Android JSON BAC → ACB → CBA. All six returned
  200 and two list reads verified each change.
- Android Protobuf actions 2 and 3 and a batch of three action 3 moves
  each applied with a stale revision after a successful fresh control.

### Race between a batch and an addition

Two independent logins verified the same starting snapshot. One sent a
single sync containing two play-last actions to reverse the tail. The
other sent one play-next action adding D. Each sent the same current
revision, with distinct device IDs for Protobuf. Either serial execution
would put D second and reverse the final two entries. Both requests
returned 200 in every trial. Two reads from the first session and one
from the second agreed on each final state.

| Format | Base revision | Start | Expected | Final | Lost edit |
| --- | --- | --- | --- | --- | --- |
| Android Protobuf | 1798127498696 | ACB | ADBC | ABC | Addition |
| Android JSON | 1798127514151 | ABC | ADCB | ADBC | Reorder |
| iOS Protobuf | 1798127524177 | ABC | ADCB | ADBC | Reorder |

In the Android Protobuf race one reply contained ADCB at revision
1798127514149 and the other ABC at 1798127514151. The final state was
exactly what the mover wanted, with no evidence of D. The two JSON
replies even reported different orders at the same revision 1798127521389.
These trials establish that edits can be lost. They do not measure how
often this happens. The runner restored the disposable queue and verified
the order CBA twice.

## Protocol sources

The [official Web Player bundle](https://static.pocketcasts.com/webplayer/assets/api-BdzcqY9S.js)
uses `upNextRearrange` to post version 2 to `/up_next/sync`. A single
`upNext.changes` element contains action 5, a millisecond modification time,
and the complete ordered array of episode UUID, title, URL, podcast and
publication date. Its remove and play-next operations use different routes.

The [Android change model](https://github.com/Automattic/pocket-casts-android/blob/ef481eefe27cb4cf81060fc5fc1b9e3a773c508e/modules/services/model/src/main/java/au/com/shiftyjelly/pocketcasts/models/entity/UpNextChange.kt)
identifies action 5 as replacement. The [Android sync implementation](https://github.com/Automattic/pocket-casts-android/blob/ef481eefe27cb4cf81060fc5fc1b9e3a773c508e/modules/services/repositories/src/main/java/au/com/shiftyjelly/pocketcasts/repositories/sync/UpNextSync.kt#L80-L112)
sends the last observed revision as `upNext.serverModified`. The candidate request includes
that field with the Web Player replacement. The observed Web Player doesn't
include this field for reordering. Its presence does not establish that the
service rejects stale revisions.

Read-only production list checks returned a positive decimal string in
`serverModified`, an `episodes` array with the five string fields above, and an
`episodeSync` array. Two consecutive reads agreed on the revision, order and
episode fields. These earlier checks were read-only.

## Safeguards in the archived prototype

The following design was tested against isolated HTTP fixtures. The
prototype allowed replacement only on registered test servers. The
disposable-account experiments used a separate runner. These safeguards
could protect a local snapshot but could not prevent a remote lost update.

- Plan from a full list. Dry runs and no-ops end after this read.
- Require direct HTTP 200 responses, a top-level episodes array, a positive
  revision, and exactly the five observed string fields per episode. Refuse
  writes for unknown shapes, ranged responses and repeated UUIDs except
  explicit dedupe. Check that the plan preserves
  every original episode or exactly the first occurrences for dedupe.
- Lock against local writers using the same config directory. Save the original
  ordered episode records with mode 0600 in the private queue directory
  beside the config file. Sync the file and directory before sending a
  replacement and compare the saved bytes before dispatch.
- Recheck revision and contents immediately before the write. A remote edit
  between that check and the write could still be lost. The local copy cannot
  contain edits made after it was taken.
- Submit one replacement. Never replay a failed or redirected mutation, clear
  the queue, or run an automatic rollback. Check an independent full list
  and an advanced revision before reporting success. Report cleanup errors
  separately so that a successful write is never retried for local cleanup.
- On uncertainty, retain the original records and check the copy before
  printing its path. Compare it with a fresh listing before making further
  edits. It can contain private media URLs. It excludes playback progress,
  authentication headers and edits made after the snapshot.

## Verification

Run the current CLI’s read-only reorder tests from the repository root.

```sh
go test -count=1 ./cmd/pocketcastsctl -run '^TestQueueReorder'
```

The separate prototype archive contains a stateful HTTP fixture. In a
restored copy of that archive, this test verifies that the prototype
blocks an unsafe replacement before sending it.

```sh
go test -race -count=1 ./cmd/pocketcastsctl -run '^TestQueueUnverifiedReplacementCanLoseConcurrentAddition$'
```

Any live follow-up requires a disposable account and an independent
record of its queue. Compare the complete queue before and after each
move, including edits from other sessions. Confirm that a stale revision
is rejected before relying on server-side conflict protection.
