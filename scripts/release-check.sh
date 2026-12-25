#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
source ./scripts/release-config.sh
export GOTOOLCHAIN="$RELEASE_GO_TOOLCHAIN"
source ./scripts/cli-shared/release-core.sh
# Nested script fixtures must never overwrite session evidence.
out_dir="${POCKETCASTSCTL_RELEASE_CHECK_OUT_DIR:-dist/release-check}"
unset POCKETCASTSCTL_RELEASE_CHECK_OUT_DIR POCKETCASTSCTL_PUBLISHING
if git rev-parse --is-inside-work-tree >/dev/null 2>&1; then
  git rev-parse --verify HEAD >/dev/null 2>&1 || cli_release_die "repository has no commits yet"
fi
cli_release_preflight "$@"
./scripts/verify.sh
cli_release_build_check "$version" "$out_dir"
