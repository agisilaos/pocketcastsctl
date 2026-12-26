# Releasing

Releases are prepared by an agent, reviewed by a human, and published from a clean macOS checkout of the default branch.

## Prepare the changelog

Ask an agent to prepare `vX.Y.Z`. The agent must start from the repository evidence:

```bash
make changelog-context VERSION=vX.Y.Z
```

The agent updates only the new top section of `CHANGELOG.md` and must:

- describe user-visible outcomes rather than copy commit subjects;
- group related implementation commits into one useful bullet;
- use clear headings such as `Added`, `Changed`, `Fixed`, or `Removed` when they help;
- link every bullet to its verified merged GitHub pull request, or to a GitHub commit when no pull request exists;
- call out breaking changes explicitly;
- preserve all existing release sections.

Verify each claim against the changes and their tests. Check merged pull requests before using commit links. Confirm the release date and [refresh the README and guides](docs/development.md#release) for the same version. Review the diff and commit the approved notes and documentation before running release checks.

## Validate and publish

Check the exact candidate from a clean macOS checkout. For a standalone readiness check, run `make release-check VERSION=vX.Y.Z`. It validates the version, changelog, module metadata, formatting, tests, documentation and version-stamped binary.

### Rehearse the release

```bash
make release-dry-run VERSION=vX.Y.Z
```

The dry run and publication both check the branch, clean checkout and local tag availability before running `scripts/release-check.sh`. The dry run allows other branches with a warning. Publishing requires `main`.

Inspect both macOS archives, `dist/SHA256SUMS`, the extracted changelog section in `dist/NOTES.md` and the rendered Homebrew formula. The dry run stops before cloning the tap and makes no remote changes.

### Publish after approval

Confirm the reviewed commit matches `origin/main`, its CI run passed and the tag is still unused on the remote. From the clean `main` checkout, run the following command only after release approval.

```bash
make release VERSION=vX.Y.Z
```

Publication rebuilds the artifacts and prepares the tap update locally. It rechecks the commit, checkout and local tag availability immediately before creating the tag. It then pushes the tag, publishes the GitHub release with the approved notes and assets, and pushes the tap update. Verify the published files against the checksums from this run. Rebuilding can change timestamps and checksums.

`HOMEBREW_TAP_BRANCH` selects the existing tap branch to check out and update (default: `main`). The formula commit is based on that branch, even when the tap's default branch differs.

## Changelog policy

- Keep concrete release headings in the form `## [vX.Y.Z] - YYYY-MM-DD`.
- Do not add an `Unreleased` section.
- Treat the reviewed changelog section as the source of truth for GitHub release notes.

## Local verification and recovery

`make release-check-ci` (or `scripts/release-check.sh --ci`) validates the top changelog version even when the tag exists. Release mode also requires an unused local tag and traceable changelog bullets.

The automatic `ci` workflow runs the CI check on pull requests and pushes, followed by focused lifecycle race tests and snapshot benchmarks. The separate `release-check` workflow runs only on manual dispatch. The full package tests include script tests. Use `make test-scripts` to run those separately.

Run `make verify` while iterating. It checks the pinned helper bundle and
disposable Go module metadata before formatting, vet, tests and docs/help.
Use Go 1.27.5, which both workflows and the release entry points select.
For playback changes also run `make test-race-local` and `make bench-local-ci`.
Session landing runs these after `make release-check-ci` and keeps the stamped
binary in the session evidence directory.

The repository owns the Makefile, workflows and settings in
`scripts/release-config.sh`. Update `scripts/cli-shared/` and its manifest
together with the shared sync tool. Review the source fingerprint before
changing the pin. After an interrupted release, follow the
[recovery guide](docs/release-recovery.md).
