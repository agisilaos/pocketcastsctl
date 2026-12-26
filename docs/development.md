# Development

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

Automatic PR and push validation runs `make release-check-ci` once, including all package and script tests, vet, docs/help, module metadata, formatting, changelog checks, and a version-stamped build. CI also runs the focused lifecycle race tests and snapshot benchmarks. The `release-check` workflow provides the same validation gate on manual dispatch. Use `make test-scripts` for focused script iteration; it is already included in the complete gate.

Run `./scripts/docs-check.sh` after editing guides. It checks local files, links to Markdown headings, key README bookmarks and help snapshots offline. When moving a section, update incoming links and keep an explicit anchor for existing bookmarks.

See the [code map](README.md#cli-command-layout), [focused tests](README.md#testing-notes) and [session workflow](agents/sessions.md).

## Help snapshots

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
