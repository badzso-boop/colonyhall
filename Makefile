GO      ?= go
COMPOSE  = docker compose -f deploy/compose.dev.yaml
TEST_DB ?= postgres://colony:colony@localhost:5433/colony_test?sslmode=disable
# Rootless Docker maps the container's root to the calling user, so files
# sqlc writes are ours only when it runs as root there; with ordinary Docker
# it runs as us (a self-hosted CI runner uses rootless Docker).
DOCKER_UID := $(shell docker info -f '{{range .SecurityOptions}}{{.}} {{end}}' 2>/dev/null | grep -q rootless && echo 0:0 || echo $$(id -u):$$(id -g))
SQLC     = docker run --rm -u $(DOCKER_UID) -v "$(CURDIR)":/src -w /src sqlc/sqlc:1.31.1

.PHONY: help deps-watch dev down logs run-mem fake-agent test test-web test-pg lint vet fmt build gen gen-check web release-local shellcheck test-install \
        check-migrations check-plans test-unit test-e2e test-race test-devpage web-typecheck web-lint web-vitest web-coverage vuln actionlint docker-image ci ci-quick ci-selftest privacy

help:            ## List targets
	@grep -E '^[a-z-]+:.*##' $(MAKEFILE_LIST) | awk -F':.*## ' '{printf "  %-12s %s\n", $$1, $$2}'

dev:             ## Start Postgres + server (http://localhost:8080, dev seed)
	$(COMPOSE) up -d --wait postgres
	$(COMPOSE) exec -T postgres psql -q -U colony -d colony < deploy/dev-app-role.sql
	$(COMPOSE) up --build -d
	@echo "UI: http://localhost:8080  admin token: col_dev_admin_token_do_not_use_in_production"

down:            ## Stop the dev stack (data is kept)
	$(COMPOSE) down

logs:            ## Follow server logs
	$(COMPOSE) logs -f server

run-mem:         ## Run the server in-process with in-memory stores (no Docker)
	COLONY_STORE=memory COLONY_DEV_SEED=1 COLONY_SECURE_COOKIES=0 $(GO) run ./cmd/colonyhall

fake-agent:      ## Run the fake agent against the local server
	$(GO) run ./cmd/fake-agent -token col_dev_agent_token_do_not_use_in_production -scenario scenarios/ping.yaml

test:            ## Unit, contract (memory) and end-to-end tests
	$(GO) test ./...

test-unit:       ## Go tests without the end-to-end tests (CI job go-test)
	$(GO) test $$($(GO) list ./... | grep -v /internal/e2e)

test-e2e:        ## Go end-to-end tests (CI job go-e2e)
	$(GO) test ./internal/e2e/

# e2e alone needs close to the default 10 minutes when every `make ci` job runs.
test-race:       ## Every Go test with the race detector (CI job go-race)
	$(GO) test -race -timeout 20m ./...

WEB_DEPS = web/node_modules/.package-lock.json

$(WEB_DEPS): web/package.json web/package-lock.json
	npm --prefix web ci --no-audit --no-fund

web: $(WEB_DEPS) ## Build the PWA into web/dist (embedded, served at /app/)
	npm --prefix web run build

test-web: test-devpage web-typecheck web-lint web-vitest ## Frontend tests: dev page (Node) and PWA (typecheck, lint, Vitest)

test-devpage:    ## The dev page's Node tests
	node --test internal/httpserver/web/*.test.mjs

web-typecheck: $(WEB_DEPS) ## PWA typecheck
	npm --prefix web run typecheck

web-lint: $(WEB_DEPS) ## PWA lint (eslint, the layer rules)
	npm --prefix web run lint

VITEST_ARGS ?=
web-vitest: $(WEB_DEPS) ## PWA Vitest (VITEST_ARGS="--shard=1/3" and the like)
	npm --prefix web test -- $(VITEST_ARGS)

web-coverage: $(WEB_DEPS) ## PWA Vitest with coverage; fails below the thresholds in web/vite.config.ts (web/RULES.md UI-T1)
	npm --prefix web test -- --coverage $(VITEST_ARGS)

test-pg:         ## Store contract, Postgres e2e, row-level security and cross-tenant tests (needs `make dev`); one package at a time, they share the database
	COLONY_TEST_DATABASE_URL='$(TEST_DB)' $(GO) test -p 1 ./internal/storetest/ ./internal/e2e/ -run '^TestPostgres' -v

gen: $(WEB_DEPS) ## Regenerate code from api/openapi.yaml (Go, TypeScript, docs/en/api.md) and SQL queries, and THIRD_PARTY_NOTICES.md
	$(GO) tool oapi-codegen -config api/oapi-codegen.yaml api/openapi.yaml
	npm --prefix web run gen:api
	$(SQLC) generate
	python3 -I scripts/third-party-notices.py
	$(GO) run ./scripts/apidoc

gen-check:       ## Fail if generated code is out of date
	$(MAKE) gen
	git diff --exit-code -- internal/apispec web/src/shared/api/schema.d.ts THIRD_PARTY_NOTICES.md docs/en/api.md $$(find internal -type d -name sqlcgen)

lint: check-migrations check-plans ## golangci-lint with the depguard layer rules, the migration and the plan file checks
	golangci-lint run ./...

check-plans: ## The Focus plan files (docs/plans) keep the append-only rule since origin/main (BASE=<ref> to compare with another)
	go run ./cmd/colony plan check --base $(or $(BASE),origin/main)

check-migrations: ## No migration of origin/main edited, renamed or deleted; new ones numbered above it (BASE=<commit> to compare with another)
	scripts/check-migrations.sh $(BASE)

vet:             ## go vet
	$(GO) vet ./...

fmt:             ## gofmt
	gofmt -w cmd internal migrations

build:           ## Build binaries into bin/
	$(GO) build -o bin/ ./cmd/...

VERSION    ?= v0.0.0-dev
# Pinned tool images: the same version on every machine and in CI.
SHELLCHECK  = docker run --rm -v "$(CURDIR)":/mnt -w /mnt koalaman/shellcheck:v0.11.0
ACTIONLINT  = docker run --rm -v "$(CURDIR)":/repo -w /repo rhysd/actionlint:1.7.12
GOVULNCHECK = $(GO) run golang.org/x/vuln/cmd/govulncheck@v1.9.0

release-local: $(WEB_DEPS) ## Build the release artifacts into dist/ (VERSION=v1.2.3)
	scripts/release.sh $(VERSION) dist

shellcheck:      ## shellcheck every shell script (pinned Docker image)
	$(SHELLCHECK) scripts/*.sh

test-install:    ## install.sh tests in Debian, Ubuntu and Fedora containers (needs Docker)
	scripts/test-install.sh

actionlint:      ## actionlint on every GitHub workflow (Docker image)
	$(ACTIONLINT) -color

privacy:         ## No secrets (gitleaks), no private infrastructure details, and an SPDX header on every source file
	python3 -I scripts/check-private-data.py
	python3 -I scripts/check-spdx.py
	git ls-files -z | tar --null --ignore-failed-read -T - -cf .cache-privacy.tar 2>/dev/null; \
	  docker run --rm -i -v "$(CURDIR)/.gitleaks.toml":/cfg.toml:ro --entrypoint sh zricethezav/gitleaks:v8.28.0 \
	    -c 'mkdir -p /tmp/scan && tar -xf - -C /tmp/scan && gitleaks dir /tmp/scan --config /cfg.toml --redact --no-banner' < .cache-privacy.tar; \
	  rc=$$?; rm -f .cache-privacy.tar; exit $$rc

vuln:            ## Known vulnerabilities: govulncheck and npm audit (needs network)
	$(GOVULNCHECK) ./...
	npm --prefix web audit --omit=dev

deps-watch:      ## Newer versions of the Workshop runner's young dependencies (round 56b; needs network). Update internal/extrunner/qjs.wasm with qjs
	$(GO) list -m -u github.com/fastschema/qjs github.com/tetratelabs/wazero github.com/evanw/esbuild

docker-image:    ## Build the server image without pushing it (CI job docker-image)
	docker build -f deploy/Dockerfile -t colonyhall:ci .

ci:              ## Every CI job that runs locally, in parallel, with a summary table
	scripts/ci.sh

ci-quick:        ## The fast subset while working: Go unit tests, lint, PWA typecheck and lint, changed Vitest files
	scripts/ci.sh --quick

ci-selftest:     ## Tests of the CI's own scripts (path filter, ci-ok gate)
	scripts/ci-selftest.sh
