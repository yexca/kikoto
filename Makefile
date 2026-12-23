.PHONY: backend-format backend-lint backend-verify backend-vuln backend-test backend-test-container backend-coverage backend-vet backend-race backend-build backend-run frontend-install frontend-dev frontend-build frontend-coverage frontend-format frontend-lint frontend-docs frontend-i18n frontend-audit frontend-audit-signatures dependency-audit frontend-playwright-install frontend-e2e-smoke frontend-e2e android-sync android-test android-build ios-sync ios-test ios-build docker-build docker-up docker-down docker-status docker-logs smoke smoke-api smoke-up smoke-down smoke-status smoke-logs sensitive-check sensitive-check-test privacy-check ci-style ci-backend ci-frontend ci-local ci
.PHONY: ci-plan ci-plan-test ci-results ci-backend-static ci-backend-coverage ci-backend-race ci-production production-smoke production-e2e
.PHONY: backend-race-shard backend-race-parallel backend-race-durations go-test-shard-test
.PHONY: frontend-e2e-container frontend-e2e-linux playwright-image-check
.PHONY: pr-description-check pr-description-test
.PHONY: actionlint ci-metrics ci-metrics-test
.PHONY: browse-performance browse-production-performance playback-performance recommendation-performance

GO ?= go
DOCKER_BUILD ?= $(DOCKER) build
DOCKER_BUILD_ARGS ?=
E2E_ARGS ?=
RACE_SHARD ?= 1/1
# The slices of make backend-race-parallel, the race slice count of CI.
RACE_SLICES ?= 6
# Packages each of those slices tests at once. Every package links a race test
# binary, so the slices together keep about RACE_SLICES times this many alive.
RACE_SLICE_PARALLELISM ?= 2
# Parallel tests each of those packages runs at once, the default of a 4-CPU CI
# runner. Media tests spawn ffprobe under a 5 s probe timeout, which more
# concurrent tests across every slice can starve.
RACE_TEST_PARALLELISM ?= 4
RACE_EVENTS ?=
RACE_RUN ?=
RECOMMENDATION_PERF_ARGS ?=
MUTATION_PACKAGES ?=
MUTATION_BASE ?=
MUTATION_SECONDS ?= 60
GOLANGCI_LINT_VERSION ?= v2.13.1
GOLANGCI_LINT_TIMEOUT ?= 5m
GOLANGCI_LINT_PACKAGE := github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)
GOLANGCI_LINT_CONFIG := ../scripts/golangci-lint.yml
NPM ?= npm
NPX ?= npx
NODE ?= node
DOCKER ?= docker
DOCKER_IMAGE ?= kikoto:dev
GO_IMAGE ?= golang:1.26.12@sha256:805f66418d40714e1e2d270cf9f67d6e5e058bb059f0a39d3e51e924b27e33a8
# Its tag follows @playwright/test in frontend/package-lock.json; make
# playwright-image-check enforces that.
PLAYWRIGHT_IMAGE ?= mcr.microsoft.com/playwright:v1.66.0-noble@sha256:34fd38488e4367bb217f88795119f8f07eb2822ee8684d7f24d3430945319bbe
# Keep build contexts, .env lookup, mounts, and the project name rooted here.
DOCKER_COMPOSE_DEV = $(DOCKER) compose --project-directory "$(CURDIR)" -f deploy/compose/dev.yml
SMOKE_COMPOSE_PROJECT := kikoto-smoke
SMOKE_CONFIG_DIR := ./.smoke/config
SMOKE_CACHE_DIR := ./.smoke/cache
SMOKE_DATA_DIR := ./.smoke/data
SMOKE_RECORD_DIR := ./.smoke/record
SMOKE_BACKEND_PORT := 17659
SMOKE_FRONTEND_PORT := 17655
SMOKE_HEALTH_URL := http://127.0.0.1:$(SMOKE_BACKEND_PORT)/health
SMOKE_BASE_URL := http://127.0.0.1:$(SMOKE_FRONTEND_PORT)
SMOKE_TARGETS := smoke smoke-api smoke-up smoke-down smoke-status smoke-logs
DOCKER_COMPOSE_SMOKE = $(DOCKER) compose --project-directory "$(CURDIR)" -p $(SMOKE_COMPOSE_PROJECT) -f deploy/compose/dev.yml
# Hosted CI runners ship Google Chrome and with it every library Chromium
# needs, so no target installs system packages for the browser.
PLAYWRIGHT_INSTALL_ARGS ?= chromium

# Smoke always runs against disposable mounts, non-development ports, and fixed runtime inputs.
$(SMOKE_TARGETS): export KIKOTO_MODE := development
$(SMOKE_TARGETS): export KIKOTO_ROOT_USERNAME := root
$(SMOKE_TARGETS): export KIKOTO_ROOT_PASSWORD :=
$(SMOKE_TARGETS): export KIKOTO_ROOT_PASSWORD_RESET := false
$(SMOKE_TARGETS): export KIKOTO_ROOT_ACCOUNT_MODE := setup
$(SMOKE_TARGETS): export KIKOTO_HTTP_ADDR := 0.0.0.0:7659
$(SMOKE_TARGETS): export KIKOTO_DB_PATH := /config/kikoto.db
$(SMOKE_TARGETS): export KIKOTO_DATA_ROOT := /data
$(SMOKE_TARGETS): export KIKOTO_RECORD_ROOT := /record
$(SMOKE_TARGETS): export KIKOTO_CACHE_ROOT := /cache
$(SMOKE_TARGETS): export KIKOTO_LOCAL_SCAN_DEPTH := 3
$(SMOKE_TARGETS): export KIKOTO_SESSION_COOKIE_SECURE := false
$(SMOKE_TARGETS): export KIKOTO_ALLOWED_ORIGINS :=
$(SMOKE_TARGETS): export KIKOTO_REMOTE_SOURCES_ENABLED := false
$(SMOKE_TARGETS): export KIKOTO_DEV_CONFIG_DIR := $(SMOKE_CONFIG_DIR)
$(SMOKE_TARGETS): export KIKOTO_DEV_CACHE_DIR := $(SMOKE_CACHE_DIR)
$(SMOKE_TARGETS): export KIKOTO_DEV_DATA_DIR := $(SMOKE_DATA_DIR)
$(SMOKE_TARGETS): export KIKOTO_DEV_RECORD_DIR := $(SMOKE_RECORD_DIR)
$(SMOKE_TARGETS): export KIKOTO_DEV_BACKEND_PORT := $(SMOKE_BACKEND_PORT)
$(SMOKE_TARGETS): export KIKOTO_DEV_FRONTEND_PORT := $(SMOKE_FRONTEND_PORT)
$(SMOKE_TARGETS): export KIKOTO_SMOKE_HEALTH_URL := $(SMOKE_HEALTH_URL)
$(SMOKE_TARGETS): export PLAYWRIGHT_BASE_URL := $(SMOKE_BASE_URL)

ifeq ($(OS),Windows_NT)
APP_VERSION := $(shell powershell -NoProfile -Command "(Get-Content -Raw VERSION).Trim()")
else
APP_VERSION := $(shell tr -d '\r\n' < VERSION)
endif

# Go targets run the toolchain that backend/go.mod pins, the one CI installs: a
# newer installed Go never switches down to it on its own. The go line stands in
# when go.mod has no toolchain line. Set GOTOOLCHAIN on the command line or in
# the environment to override it. The PowerShell commands contain no `$`, so
# they read the same whether make runs them through sh, as from Git Bash, or
# through cmd.
ifeq ($(OS),Windows_NT)
GO_MOD_MATCH = $(shell powershell -NoProfile -Command "Select-String -Path backend/go.mod -Pattern '$(1)' | Select-Object -First 1 | ForEach-Object Matches | ForEach-Object Groups | Select-Object -Last 1 | ForEach-Object Value")
GO_MOD_TOOLCHAIN := $(call GO_MOD_MATCH,^toolchain\s+(go\S+))
ifeq ($(GO_MOD_TOOLCHAIN),)
GO_MOD_GO_VERSION := $(call GO_MOD_MATCH,^go\s+(\d\S*))
GO_MOD_TOOLCHAIN := $(if $(GO_MOD_GO_VERSION),go$(GO_MOD_GO_VERSION))
endif
else
GO_MOD_TOOLCHAIN := $(shell sed -n -e 's/^toolchain[[:space:]][[:space:]]*\(go[^[:space:]]*\).*/\1/p' backend/go.mod)
ifeq ($(GO_MOD_TOOLCHAIN),)
GO_MOD_TOOLCHAIN := $(shell sed -n -e 's/^go[[:space:]][[:space:]]*\([0-9][^[:space:]]*\).*/go\1/p' backend/go.mod)
endif
endif
ifeq ($(GO_MOD_TOOLCHAIN),)
$(error backend/go.mod declares neither a toolchain nor a go version)
endif
GOTOOLCHAIN ?= $(GO_MOD_TOOLCHAIN)
export GOTOOLCHAIN

backend-format:
	cd backend && $(GO) run ../scripts/check-go-format.go . ../scripts

# The whole backend is linted, and every issue is listed rather than the first
# few of each kind.
backend-lint:
	cd backend && $(GO) run ../scripts/check-go-dropped-errors.go .
	cd backend && $(GO) run $(GOLANGCI_LINT_PACKAGE) run --config=$(GOLANGCI_LINT_CONFIG) --max-issues-per-linter=0 --max-same-issues=0 --timeout=$(GOLANGCI_LINT_TIMEOUT) --color=never ./...

backend-verify:
	cd backend && $(GO) mod verify

backend-vuln:
	cd backend && $(GO) run golang.org/x/vuln/cmd/govulncheck@v1.7.0 ./...

backend-test:
	cd backend && $(GO) test ./...

# Opt-in synthetic experiments; run these sequentially on an otherwise idle host.
browse-performance:
	$(NODE) scripts/run-browse-performance.mjs sql

recommendation-performance:
	$(NODE) scripts/run-recommendation-performance.mjs $(RECOMMENDATION_PERF_ARGS)

browse-production-performance: frontend-build
	$(NODE) scripts/run-browse-performance.mjs browser

playback-performance: frontend-build
	$(NODE) scripts/run-browse-performance.mjs playback

backend-test-container:
	$(DOCKER) run --rm -v "$(CURDIR):/src" -w /src/backend $(GO_IMAGE) $(GO) test ./...

backend-coverage:
	cd backend && $(GO) test -count=1 -covermode atomic -coverpkg ./... -coverprofile coverage.out ./...
	cd backend && $(GO) tool cover -func coverage.out

backend-vet:
	cd backend && $(GO) vet ./...
	cd backend && $(GO) run ../scripts/check-api-errors.go internal/httpapi

backend-race:
	cd backend && $(GO) test -race -timeout=20m ./...

backend-build:
	cd backend && $(GO) build -ldflags "-X github.com/yexca/kikoto/backend/internal/buildinfo.Version=$(APP_VERSION)" -o bin/kikoto ./cmd/kikoto

backend-run:
	cd backend && $(GO) run -ldflags "-X github.com/yexca/kikoto/backend/internal/buildinfo.Version=$(APP_VERSION)" ./cmd/kikoto

frontend-install:
	cd frontend && $(NPM) ci --strict-allow-scripts

frontend-dev: frontend-install
	cd frontend && $(NPM) run dev

frontend-build: frontend-install
	cd frontend && $(NPM) run build

frontend-coverage: frontend-install
	cd frontend && $(NPM) run test:unit:coverage

frontend-format: frontend-install
	cd frontend && $(NPM) run format:check

frontend-lint: frontend-install
	cd frontend && $(NPM) run lint && $(NPM) run typecheck:e2e
	$(NODE) --test scripts/check-e2e-locators.test.mjs
	$(NODE) scripts/check-e2e-locators.mjs
	$(NODE) --test scripts/check-hook-deps-suppressions.test.mjs
	$(NODE) scripts/check-hook-deps-suppressions.mjs

frontend-docs: frontend-install
	$(NODE) --test scripts/check-doc-links.test.mjs
	cd frontend && $(NPM) run docs:check-links && $(NPM) run docs:check-locales

frontend-i18n:
	$(NODE) --test scripts/check-ui-copy.test.mjs
	$(NODE) scripts/check-ui-copy.mjs

.PHONY: duplicate-helper-check
duplicate-helper-check:
	$(NODE) --test scripts/check-duplicate-helpers.test.mjs
	$(NODE) scripts/check-duplicate-helpers.mjs

# The app-local Capacitor plugins of both shells and the web app against
# contract/native-plugins.json.
.PHONY: native-plugins-check
native-plugins-check:
	$(NODE) --test scripts/check-native-plugins.test.mjs
	$(NODE) scripts/check-native-plugins.mjs

.PHONY: file-size-ratchet file-size-ratchet-lower

# Production source files stay under 800 lines unless the baseline records
# them, and a recorded file may only shrink. The lower target records smaller
# sizes and drops files that fell under the limit.
file-size-ratchet:
	$(NODE) --test scripts/check-file-size.test.mjs
	$(NODE) scripts/check-file-size.mjs

file-size-ratchet-lower:
	$(NODE) scripts/check-file-size.mjs --lower

frontend-audit: frontend-install
	cd frontend && $(NPM) audit --audit-level=moderate

frontend-audit-signatures: frontend-install
	cd frontend && $(NPM) audit signatures

# The advisory checks alone, as the daily Dependency Audit workflow runs them.
dependency-audit: backend-vuln frontend-audit frontend-audit-signatures

frontend-playwright-install: frontend-install
	cd frontend && $(NPX) playwright install $(PLAYWRIGHT_INSTALL_ARGS)

frontend-e2e-smoke: frontend-playwright-install
	cd frontend && $(NPM) run test:e2e:smoke

frontend-e2e: frontend-playwright-install
	cd frontend && $(NPM) run test:e2e -- $(E2E_ARGS)

# The browser suite inside the pinned Playwright image, which carries the
# browsers, system libraries, and fonts, so CI downloads no browser or system
# package. It runs the host's node_modules, so the host must be Linux.
frontend-e2e-container: frontend-install
	$(DOCKER) run --rm --ipc=host --user "$$(id -u):$$(id -g)" -e CI -e HOME=/tmp -v "$(CURDIR):/src" -w /src/frontend $(PLAYWRIGHT_IMAGE) npm run test:e2e -- $(E2E_ARGS)

# The browser suite in the pinned Playwright image with DejaVu Sans, the
# default sans font of the hosted ubuntu runners, as the only Latin sans font,
# so text that wraps or overflows only with its wider metrics fails locally. It
# streams VERSION and frontend/ into the container instead of mounting them,
# runs npm ci there, and copies test-results back, so it also works from Git
# Bash on Windows.
# It needs a POSIX shell and network access for apt-get and npm.
E2E_LINUX_CONTAINER ?= kikoto-e2e-linux
E2E_LINUX_EXCLUDES := node_modules test-results playwright-report .vite dist coverage android ios
frontend-e2e-linux: export MSYS_NO_PATHCONV := 1
frontend-e2e-linux:
	@$(DOCKER) rm -f $(E2E_LINUX_CONTAINER) >/dev/null 2>&1 || true
	@rm -rf frontend/test-results
	tar $(addprefix --exclude=frontend/,$(E2E_LINUX_EXCLUDES)) -cf - VERSION frontend | \
	$(DOCKER) run -i --ipc=host --name $(E2E_LINUX_CONTAINER) -e CI=1 -v kikoto-e2e-linux-npm:/root/.npm $(PLAYWRIGHT_IMAGE) \
	  bash -euc 'mkdir /work && tar -xf - -C /work && cd /work/frontend; \
	    apt-get update -qq && apt-get install -y -qq --no-install-recommends fonts-dejavu-core >/dev/null; \
	    rm -rf /usr/share/fonts/truetype/liberation* /usr/share/fonts/truetype/freefont; \
	    fc-cache -f; fc-match sans-serif | grep -q "DejaVu Sans" || { echo "sans-serif is not DejaVu Sans: $$(fc-match sans-serif)" >&2; exit 1; }; \
	    npm ci --engine-strict=false --no-audit; \
	    npm run test:e2e -- "$$@"' frontend-e2e-linux $(E2E_ARGS); \
	status=$$?; \
	$(DOCKER) cp $(E2E_LINUX_CONTAINER):/work/frontend/test-results frontend/test-results >/dev/null 2>&1 || true; \
	$(DOCKER) rm -f $(E2E_LINUX_CONTAINER) >/dev/null; \
	exit $$status

android-sync: frontend-build
	cd frontend && $(NPX) cap sync android

ifeq ($(OS),Windows_NT)
android-test: android-sync
	cd frontend/android && gradlew.bat --dependency-verification strict testDebugUnitTest

android-build: android-sync
	cd frontend/android && gradlew.bat --dependency-verification strict assembleDebug
else
android-test: android-sync
	cd frontend/android && chmod +x ./gradlew && ./gradlew --dependency-verification strict testDebugUnitTest

android-build: android-sync
	cd frontend/android && chmod +x ./gradlew && ./gradlew --dependency-verification strict assembleDebug
endif

IOS_VERSION_NAME := $(APP_VERSION:v%=%)
IOS_BUILD_DIR := frontend/ios/App/build

ios-sync: frontend-build
	cd frontend && $(NPX) cap sync ios

# Checks the iOS route policies against contract/native-routes.json. They need
# only Foundation, so the check builds for macOS and starts no simulator.
IOS_CONTRACT_TESTS := $(IOS_BUILD_DIR)/contract-tests
IOS_CONTRACT_SOURCES := $(addprefix frontend/ios/App/App/,KikotoAssetRequestPolicy.swift KikotoOfflineRoots.swift KikotoOfflineTypes.swift) frontend/ios/ContractTests/main.swift
ios-test:
	mkdir -p $(IOS_BUILD_DIR)
	xcrun swiftc -o $(IOS_CONTRACT_TESTS) $(IOS_CONTRACT_SOURCES)
	$(IOS_CONTRACT_TESTS) contract/native-routes.json

# Builds an unsigned device IPA on macOS with Xcode. Sideloading tools re-sign
# it with the installing user's identity.
ios-build: ios-sync
	rm -rf $(IOS_BUILD_DIR)
	cd frontend/ios/App && xcodebuild -project App.xcodeproj -scheme App -configuration Release -destination generic/platform=iOS -derivedDataPath build/DerivedData MARKETING_VERSION=$(IOS_VERSION_NAME) CURRENT_PROJECT_VERSION=$(IOS_VERSION_NAME) CODE_SIGNING_ALLOWED=NO CODE_SIGNING_REQUIRED=NO CODE_SIGN_IDENTITY= build
	mkdir -p $(IOS_BUILD_DIR)/Payload
	cp -R $(IOS_BUILD_DIR)/DerivedData/Build/Products/Release-iphoneos/App.app $(IOS_BUILD_DIR)/Payload/
	cd $(IOS_BUILD_DIR) && zip -qry kikoto-$(APP_VERSION)-unsigned.ipa Payload

docker-build:
	$(DOCKER_BUILD) $(DOCKER_BUILD_ARGS) -t $(DOCKER_IMAGE) .

production-smoke:
	$(NODE) scripts/production-smoke.mjs $(DOCKER_IMAGE)

production-e2e: frontend-playwright-install
	$(NODE) scripts/production-smoke.mjs $(DOCKER_IMAGE) --browser

docker-up:
	$(DOCKER_COMPOSE_DEV) up -d --build

docker-down:
	$(DOCKER_COMPOSE_DEV) down

docker-status:
	$(DOCKER_COMPOSE_DEV) ps

docker-logs:
	$(DOCKER_COMPOSE_DEV) logs --no-color backend

smoke:
	$(NODE) scripts/smoke.mjs run

smoke-api:
	$(NODE) scripts/smoke.mjs wait-for-health

smoke-up:
	$(DOCKER_COMPOSE_SMOKE) up -d --build

smoke-down:
	$(DOCKER_COMPOSE_SMOKE) down --volumes

smoke-status:
	$(DOCKER_COMPOSE_SMOKE) ps

smoke-logs:
	$(DOCKER_COMPOSE_SMOKE) logs --no-color backend

sensitive-check:
	$(NODE) scripts/check-sensitive.mjs

# The checks every commit runs, in seconds: the formatting of the changed
# files, the file-size budget, untranslated UI copy, and the privacy scan.
# It installs nothing, so a running Vite server does not get in its way.
.PHONY: commit-check commit-check-test
commit-check:
	GO="$(GO)" $(NODE) scripts/check-changed-format.mjs
	$(NODE) scripts/check-file-size.mjs
	$(NODE) scripts/check-ui-copy.mjs
	$(NODE) scripts/check-sensitive.mjs

commit-check-test:
	$(NODE) --test scripts/check-changed-format.test.mjs

.PHONY: helper-test
helper-test:
	powershell.exe -NoProfile -File scripts/test-kikoto-helper.ps1

sensitive-check-test:
	$(NODE) --test scripts/check-sensitive.test.mjs

privacy-check: sensitive-check

# CI_TIER=pr plans from the changed paths; CI_TIER=full plans every job.
ci-plan:
	$(NODE) scripts/ci-plan.mjs plan

ci-results:
	$(NODE) scripts/ci-plan.mjs check

ci-plan-test:
	$(NODE) --test scripts/ci-plan.test.mjs

go-test-shard-test:
	$(NODE) --test scripts/go-test-shard.test.mjs

playwright-image-check:
	$(NODE) scripts/check-playwright-image.mjs

pr-description-check:
	$(NODE) scripts/check-pr-description.mjs

pr-description-test:
	$(NODE) --test scripts/check-pr-description.test.mjs

# Shell snippets are additionally checked wherever shellcheck is installed.
actionlint:
	$(GO) run github.com/rhysd/actionlint/cmd/actionlint@v1.7.12

ci-metrics:
	$(NODE) scripts/ci-metrics.mjs

ci-metrics-test:
	$(NODE) --test scripts/ci-metrics.test.mjs

ci-style: frontend-format frontend-lint frontend-docs frontend-i18n duplicate-helper-check native-plugins-check file-size-ratchet sensitive-check-test commit-check-test ci-plan-test go-test-shard-test backend-mutation-test playwright-image-check pr-description-test ci-metrics-test actionlint

.PHONY: backend-sql-ratchet backend-sql-ratchet-lower

# The SQL that internal/httpapi runs directly may only shrink; see
# backend/AGENTS.md#layering. The lower target records a smaller count.
backend-sql-ratchet:
	cd backend && $(GO) test ../scripts/check-httpapi-sql.go ../scripts/check-httpapi-sql_test.go
	cd backend && $(GO) run ../scripts/check-httpapi-sql.go

backend-sql-ratchet-lower:
	cd backend && $(GO) run ../scripts/check-httpapi-sql.go -lower

# Coverage executes the full suite; retain the separate race-instrumented run.
ci-backend-static: backend-format backend-lint backend-verify backend-vuln backend-vet backend-sql-ratchet

ci-backend-coverage: backend-coverage

ci-backend-race: backend-race

# One slice of the race suite, as CI runs it on parallel runners; the slices
# of a total together run every test once: make RACE_SHARD=1/4 backend-race-shard
# RACE_EVENTS names a file that keeps the slice's `go test -json` events.
backend-race-shard: export GO_TEST_JSON := $(if $(RACE_EVENTS),$(abspath $(RACE_EVENTS)))
backend-race-shard:
	cd backend && $(NODE) ../scripts/go-test-shard.mjs $(RACE_SHARD) -race -timeout=20m

# Every slice of the race suite at once in this checkout, for a workstation
# with several cores; backend-race runs the suite in one process, where a
# package whose tests run one after another keeps the run going on one core.
# It builds the test binaries once first, so the slices do not compile the
# same packages side by side, and holds each slice to RACE_SLICE_PARALLELISM
# packages at a time, so the slices together stay within a workstation's
# memory. Each slice's output appears when it ends: make backend-race-parallel
backend-race-parallel:
	cd backend && $(GO) test -race -run '^$$' ./... > /dev/null
	$(MAKE) --no-print-directory -j$(RACE_SLICES) --output-sync=target $(addprefix backend-race-slice-,$(shell seq 1 $(RACE_SLICES)))

backend-race-slice-%:
	cd backend && $(NODE) ../scripts/go-test-shard.mjs $*/$(RACE_SLICES) -race -p=$(RACE_SLICE_PARALLELISM) -parallel=$(RACE_TEST_PARALLELISM) -timeout=20m

# Records each test's race-detector duration, which the slices balance by, from
# the events that the race slices of a successful CI run uploaded. Refresh it
# when the slices report many unrecorded tests or finish far apart; it needs
# the GitHub CLI: make RACE_RUN=<run id> backend-race-durations
backend-race-durations:
	$(NODE) scripts/go-test-shard.mjs record "$(RACE_RUN)" scripts/go-test-durations.json

# Opt-in: the changes to a condition that the named packages' own tests do not
# notice; survivors do not fail it. MUTATION_BASE keeps to the lines that differ
# from a branch: make MUTATION_PACKAGES=./internal/storagepool backend-mutation
.PHONY: backend-mutation backend-mutation-test
backend-mutation:
	GO="$(GO)" $(NODE) scripts/run-mutations.mjs --seconds=$(MUTATION_SECONDS) $(if $(MUTATION_BASE),--base=$(MUTATION_BASE)) $(MUTATION_PACKAGES)

backend-mutation-test:
	$(NODE) --test scripts/run-mutations.test.mjs

ci-backend: ci-backend-static ci-backend-coverage ci-backend-race

ci-frontend: frontend-audit frontend-audit-signatures frontend-coverage frontend-build

ci-production: docker-build frontend-playwright-install
	$(NODE) scripts/production-smoke.mjs $(DOCKER_IMAGE) --browser

# ci-local follows every GitHub Actions validation phase available without an Android SDK.
ci-local: DOCKER_IMAGE := kikoto:ci
ci-local: ci-style ci-backend ci-frontend smoke frontend-e2e ci-production

ci: ci-local android-test android-build
