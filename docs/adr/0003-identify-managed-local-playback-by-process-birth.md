# Identify managed local playback by process birth

pocketcastsctl identifies managed local playback with a PID paired with the Darwin kernel process-start time and verifies that identity around every signal. Lifecycle operations remain short-lived and serialize through an interprocess lock rather than a supervisor daemon. Legacy records without a verifiable birth identity are invalidated without signaling, accepting possible unmanaged pre-upgrade playback and a small verification-to-signal race in exchange for avoiding adoption of an unrelated reused PID and keeping playback daemon-free.

## Native streams

The CLI can re-execute itself as a single detached Audio Queue player. A private pipe carries the media URL and user agent. The worker buffers a bounded prefix and primes the decoder in silence before replacement. If it cannot prepare the stream, the controller can still save the prefix and remaining response as one private file for `afplay`.

The controller takes the lifecycle lock, reconciles existing state, rechecks the staged worker’s identity and run state, stops the previous player, and authorizes playback. It checks the worker's running acknowledgement and kernel identity, saves a version 2 record, then waits for the worker to acknowledge ownership over the pipe. A failed handoff closes the pipe and reaps the controller's own child. Version 1 remains the format for external players. Neither format stores the media URL.

For native playback the worker pauses its queue before stopping itself. This keeps buffered sound from advancing while the CLI reports a paused process. Resume continues the worker and waits for it to confirm that the queue is running. The worker holds a read lock on the first byte of its state file only while playing. The controller checks the lock holder’s PID alongside the kernel birth identity. This lock is independent of the lifecycle lock and disappears on worker exit. Queue drain and pause transitions are serialized. A process-exit event can wake a waiting controller early, but only a fresh identity check authorizes cleanup.
