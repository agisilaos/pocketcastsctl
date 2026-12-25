#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
source ./scripts/release-config.sh
export GOTOOLCHAIN="$RELEASE_GO_TOOLCHAIN"
source ./scripts/cli-shared/release-core.sh
cli_tooling_check "$CLI_TEMPLATE_FINGERPRINT"
if git rev-parse --is-inside-work-tree >/dev/null 2>&1; then
  git rev-parse --verify HEAD >/dev/null 2>&1 || cli_release_die "repository has no commits yet"
fi
export POCKETCASTSCTL_PUBLISHING=1
source ./scripts/cli-shared/release.sh "$@"
