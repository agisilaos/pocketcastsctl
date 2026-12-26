.PHONY: verify verify-cloud update-help build test test-race-local bench-local bench-local-ci test-scripts test-scripts-cover vet fmt fmt-check check-help check-help-docs docs-check changelog-context release-check release-check-ci release release-dry-run

build:
	go build -o pocketcastsctl ./cmd/pocketcastsctl
	@echo "built: ./pocketcastsctl"

verify:
	./scripts/verify.sh

verify-cloud:
	@echo "Fixture checks only. Verify Keychain, browser automation, native playback and releases on macOS."
	@unset POCKETCASTS_ACCESS_TOKEN POCKETCASTS_KEYCHAIN_LIVE POCKETCASTS_LIVE_BROWSER POCKETCASTS_SCOPE_LIVE_BROWSER; \
	unset POCKETCASTS_LOCAL_AUDIO_FIXTURE POCKETCASTS_LOCAL_M4A_FIXTURE POCKETCASTS_LOCAL_TAIL_M4A_FIXTURE POCKETCASTS_LOCAL_AAC_FIXTURE; \
	./scripts/verify.sh

update-help:
	./scripts/update-help.sh

test:
	go test ./...

test-race-local:
	go test -race ./internal/localplayback ./internal/app ./cmd/pocketcastsctl

bench-local:
	go test ./internal/localplayback -run '^$$' -bench 'BenchmarkSnapshot' -benchmem

bench-local-ci:
	go test ./internal/localplayback -run '^$$' -bench 'BenchmarkSnapshot' -benchmem -benchtime=100x

test-scripts:
	go test ./scripts

test-scripts-cover:
	go test -cover ./scripts

vet:
	go vet ./...

fmt:
	gofmt -w cmd internal scripts

fmt-check:
	@files="$$(gofmt -l cmd internal scripts)" || exit $$?; test -z "$$files"

check-help:
	./scripts/check-help.sh

check-help-docs:
	./scripts/check-help.sh

docs-check:
	./scripts/docs-check.sh

changelog-context:
	@if [ -z "$(VERSION)" ]; then echo "VERSION is required (e.g. make changelog-context VERSION=v0.1.0)"; exit 2; fi
	./scripts/changelog-context.sh "$(VERSION)"

release-check:
	@if [ -z "$(VERSION)" ]; then echo "VERSION is required (e.g. make release-check VERSION=v0.1.0)"; exit 2; fi
	./scripts/release-check.sh "$(VERSION)"

release-check-ci:
	./scripts/release-check.sh --ci

release:
	@if [ -z "$(VERSION)" ]; then echo "VERSION is required (e.g. make release VERSION=v0.1.0)"; exit 2; fi
	./scripts/release.sh "$(VERSION)"

release-dry-run:
	@if [ -z "$(VERSION)" ]; then echo "VERSION is required (e.g. make release-dry-run VERSION=v0.1.0)"; exit 2; fi
	./scripts/release.sh "$(VERSION)" --dry-run
