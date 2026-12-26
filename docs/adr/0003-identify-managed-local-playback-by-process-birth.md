# Identify managed local playback by process birth

pocketcastsctl identifies managed local playback with a PID paired with the Darwin kernel process-start time and verifies that identity around every signal. Lifecycle operations remain short-lived and serialize through an interprocess lock rather than a supervisor daemon. Legacy records without a verifiable birth identity are invalidated without signaling, accepting possible unmanaged pre-upgrade playback and a small verification-to-signal race in exchange for avoiding adoption of an unrelated reused PID and keeping playback daemon-free.

## Authorizing a signal

`dispatchSignal` checks the PID and birth time again immediately before each
send, including escalation. A missing or reused PID permits reconciliation
without sending a signal. An inconclusive check blocks the send. If the
kernel reports that the process vanished after inspection, the controller
reconciles that outcome separately from a rejected signal. An accepted signal
still requires the controller to observe the requested state or exit.

The final inspection and PID-directed system call are separate operations.
The lifecycle lock serializes cooperating controllers. A process can still exit
and the OS can reuse its PID between the two calls.

## Native streams

The CLI can re-execute itself as a single detached Audio Queue player. A private pipe carries the media URL and user agent. The worker buffers a bounded prefix and primes the decoder in silence before replacement. If it cannot prepare the stream, the controller can still save the prefix and remaining response as one private file for `afplay`.

The controller takes the lifecycle lock, reconciles existing state, rechecks the staged worker’s identity and run state, stops the previous player, and authorizes playback. It checks the worker's running acknowledgement and kernel identity, saves a version 2 record, then waits for the worker to acknowledge ownership over the pipe. A failed handoff closes the pipe and reaps the controller's own child. Version 1 remains the format for external players. Neither format stores the media URL.

For native playback the worker pauses its queue before stopping itself. This keeps buffered sound from advancing while the CLI reports a paused process. Resume continues the worker and waits for it to confirm that the queue is running. The worker holds a read lock on the first byte of its state file only while playing. The controller checks the lock holder’s PID alongside the kernel birth identity. This lock is independent of the lifecycle lock and disappears on worker exit. Queue drain and pause transitions are serialized. A process-exit event can wake a waiting controller early, but only a fresh identity check authorizes cleanup.

A paused worker cannot handle `SIGTERM` while suspended. Continuing it could restart the audio queue. After pausing the queue, the worker releases its running lock and holds a read lock on the second byte of the same state file until it begins resuming. For an immediate `SIGKILL` during stop or replacement, the controller requires a valid version 2 record, a paused observation, and that exact pause lock held by the recorded PID. The controller rechecks both birth time and stopped state immediately before signaling. A resumed worker goes through graceful termination. Running players, external players and older workers without the pause lock keep the existing graceful termination and escalation path. A failed identity or lock inspection blocks signaling. All paths require exit or an identity change before clearing state or launching a replacement.
