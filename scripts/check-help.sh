#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
./scripts/update-help.sh --out-dir "$work" >/dev/null
if ! diff -u -r docs/help "$work"; then
  echo "Help snapshots differ. Run scripts/update-help.sh and review the changes." >&2
  exit 1
fi
echo "help snapshots are up to date"
go test -count=1 ./cmd/pocketcastsctl -run "^TestReleaseDocs"
