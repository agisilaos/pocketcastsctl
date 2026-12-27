#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
./scripts/update-help.sh --check
go test -count=1 ./cmd/pocketcastsctl -run "^TestReleaseDocs"
