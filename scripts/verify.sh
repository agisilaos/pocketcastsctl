#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
source ./scripts/release-config.sh
source ./scripts/cli-shared/release-core.sh
cli_tooling_check "$CLI_TEMPLATE_FINGERPRINT"
./scripts/cli-shared/module-check.sh
if grep -R -nE '(^|[[:space:]])(r[g]|j[q]|y[q]|f[d])([[:space:]]|$)' scripts >/dev/null; then
  cli_release_die "scripts/ requires non-portable tooling on stock macOS runners"
fi
unformatted="$(gofmt -l cmd internal scripts)"
[[ -z "$unformatted" ]] || cli_release_die "run make fmt to format: $unformatted"
go vet ./...
go test ./...
./scripts/docs-check.sh
