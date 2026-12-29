#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

generated="$(mktemp -d)"
trap 'rm -rf "$generated"' EXIT
./scripts/update-help.sh --out-dir "$generated"

# Refuse links and special files before diff can follow or read them.
[[ ! -L docs/help && -d docs/help ]] || { echo "error: expected a regular docs/help directory" >&2; exit 1; }
for path in docs/help/* docs/help/.[!.]* docs/help/..?*; do
  [[ -e "$path" || -L "$path" ]] || continue
  [[ ! -L "$path" ]] || { echo "error: help snapshot is a symlink: $path" >&2; exit 1; }
  [[ -f "$path" ]] || { echo "error: help snapshot is not a file: $path" >&2; exit 1; }
done

if ! diff -u docs/help "$generated"; then
  echo "run: scripts/update-help.sh" >&2
  exit 1
fi
echo "help snapshots are up to date"
go test -count=1 ./cmd/pocketcastsctl -run "^TestReleaseDocs"
