# Serialize saved API session writes

All cooperating CLI config writers share an interprocess lock on the config
directory. Locking the directory keeps the lock identity stable when atomic
replacement changes the config file's inode. The original auth-only lock let a
concurrent browser update publish stale credentials after logout. Config init
now checks for an existing file under the same lock, and browser updates hold
it from reading the document through publication.

`internal/config.WithSessionWrite` supplies the auth operation with a scoped
metadata writer while the lock covers credential checks, writes and cleanup.
The writer pins the profile path and expires when its callback returns.
Locking, temporary file creation, rename and directory sync follow the same
path as the original read, including a symlink followed by `..`. A directory
suffix is invalid even for forced initialization.

Waiting for the lock respects the caller's context. Standalone config
writes allow ten seconds for contention.
External editors and older clients can still write outside the lock. The
directory lock is supported on Darwin, Linux, FreeBSD, OpenBSD, NetBSD and
DragonFly BSD. A missing or failed lock prevents config writes.

Candidate validation and refresh network requests run outside the lock.
Install reloads configuration under the lock and rejects a changed saved session
key. Refresh also reloads stored credentials and rejects changes to either the
key or the credentials used for its request. This prevents a delayed refresh from
restoring a logged-out or replaced session without holding a lock across network
requests. Logout reloads the current saved session under the lock, disables it in
config, and then deletes its credentials.

A new profile can reuse an identified account’s key. Before switching to
such a key, install takes a second directory lock on `pocketcastsctl-install`
in the user cache and checks the store. Only a missing pair permits
[rollback](../../internal/authn/session_profiles_test.go).
An unreadable pair stops the install. Holding this lock through publication
and cleanup prevents two profiles with different config directories from
both treating the same key as new. Lock acquisition allows up to ten seconds
within the caller’s deadline. This coordination requires a shared cache root.
If the profile and install locks refer to the same directory, even through
a symlink, the writer keeps the profile lock for both operations.

The two stores still commit separately. `config.Publication` distinguishes a
failure before rename, a visible replacement whose directory sync failed, and
a durable replacement. The first state permits cleanup of a new, unreferenced
credential. Only the last permits deletion of a previous credential.

Install and refresh save credentials before metadata. They write or clear the
refresh item before writing the access item. If the second step fails on the
active key, the pair may be inconsistent. If both writes succeed but metadata
publication fails, new credentials can already be active. Both cases stop
automatic list retries and produce distinct [persistence outcomes](../automation.md#partial-changes-to-a-saved-session).

When a shared pair is updated but the new profile cannot publish its metadata,
the existing profile sees the updated pair. The new profile keeps its previous
settings and reports `install_metadata_failed`.

When the key changes, install keeps the previous Keychain item until the new
credentials and metadata are durable. Cleanup after a durable replacement or
logout has its own three-second deadline even if the caller cancels. Cleanup
failure can leave an inactive Keychain item after the saved session changes.

Tests cover [delayed installs and refreshes](../../internal/authn/session_concurrency_test.go),
[refresh and logout across processes](../../internal/authn/session_persistence_process_test.go),
[metadata failures](../../internal/authn/authn_test.go),
[credential failures](../../internal/authn/credentials_test.go) and
[interrupted pair writes and cleanup](../../internal/authn/install_interruption_test.go).
[Concurrent writer tests](../../internal/config/writer_concurrency_test.go) exercise
overlapping browser, init and auth writes. The
[logout regression](../../internal/config/logout_test.go) checks that a browser
preference update cannot restore a removed legacy credential.
