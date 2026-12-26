# Development

## Linux and Codex Cloud

Use a private environment with this repository, the Go version in `go.mod`,
Git, Make, Bash, Python 3, tar and gzip. Install Node.js to run Web Player
JavaScript fixtures and Ruby to check Homebrew formula syntax. Zsh and Fish
enable the optional shell tests. No service, port or Pocket Casts login is
required.

From the checkout root, prepare the Go cache once and verify it works offline.

```bash
go mod download
go mod verify
make verify-cloud
GOPROXY=off make verify-cloud
```

Allow Go module downloads during setup. Keep credentials, browser profiles
and personal media out of the saved environment. Publish after the checks
pass. In a fresh task, confirm the branch and run `make verify-cloud`.
Repeat preparation when dependencies change.

The Linux CI job uses the same target. It clears live test flags and the
access token, then runs `make verify`'s module, formatting, vet, test, docs
and help checks. Tests use temporary repositories, local HTTP servers and
fake players. Run [focused tests](README.md#testing-notes) while editing.

Use macOS for real Keychain access, AppleScript, native audio, process
identity and the release gate. Passing Linux checks does not qualify a release.

## Build and test

Use Go 1.27.5 on macOS. Run these commands from the repository root.

For local iteration:

```bash
make build   # builds ./pocketcastsctl
make test    # runs unit tests
make verify  # validate local changes without a clean checkout or release version
make test-race-local  # runs focused lifecycle race tests
make bench-local  # benchmarks local snapshot hot paths
make test-scripts  # runs script failure-path tests
make test-scripts-cover  # runs scripts package coverage
make check-help-docs
make release-check-ci  # runs the complete validation gate from a clean checkout
```

On macOS, automatic PR and push validation runs `make release-check-ci` once, including all package and script tests, vet, docs/help, module metadata, formatting, changelog checks, and a version-stamped build. CI also runs the focused lifecycle race tests and snapshot benchmarks. The `release-check` workflow provides the same validation gate on manual dispatch. Use `make test-scripts` for focused script iteration; it is already included in the complete gate.

Run `./scripts/docs-check.sh` after editing guides. It checks local files, links to Markdown headings, key README bookmarks and help snapshots offline. When moving a section, update incoming links and keep an explicit anchor for existing bookmarks.

See the [code map](README.md#cli-command-layout), [focused tests](README.md#testing-notes) and [session workflow](agents/sessions.md).

## Help snapshots

- CLI help snapshots: `docs/help/root.txt`, `docs/help/setup.txt`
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

## Record the README demo

On macOS, install `mpv` and Python 3 with Pillow. Pass the released binary to the recorder from the repository root.

```bash
pocketcastsctl --version
python3 docs/assets/record.py "$(command -v pocketcastsctl)"
```

The recorder runs the CLI in a temporary home with a loopback queue, a fake token and a silent WAV file. It captures terminal output and renders the commands with simulated typing in `docs/assets/terminal.gif`. Review the GIF before committing it.

## Release

Follow the [release runbook](../RELEASING.md). When a release ships, move the released examples from Coming next into the relevant sections and guides. Remove the section and its navigation link when it is empty.

[All guides](../README.md#docs) · [Quick start](../README.md#quick-start)
