# Quizzivy -- developer entry points.
# See CONTRIBUTING.md for the branch model; the task list is in Quizzivy/docs.

SHELL := /bin/bash
.DEFAULT_GOAL := help

.PHONY: import-worker
import-worker: ## Run the separately configured private Word worker
	cd server && GOMAXPROCS=2 go run ./cmd/import-worker

# Loaded from .env if present; every value has a dev default in docker-compose.
-include .env
export

# Generator versions are PINNED. A floating version makes the CI drift check
# meaningless: regenerated output would differ for reasons unrelated to the
# contract. oapi-codegen is pinned by the `tool` directive in server/go.mod.
# Same pin as .github/workflows/ci.yml's golangci-lint step.
GOLANGCI_VERSION ?= v2.14.0

MIGRATE_DSN ?= postgres://quizzivy_migrate:$(or $(QUIZZIVY_MIGRATE_PASSWORD),migrate)@localhost:5432/quizzivy?sslmode=disable
APP_DSN     ?= postgres://quizzivy_app:$(or $(QUIZZIVY_APP_PASSWORD),app)@localhost:5432/quizzivy?sslmode=disable
MAINTENANCE_DSN ?= postgres://quizzivy_maintenance:$(or $(QUIZZIVY_MAINTENANCE_PASSWORD),maintenance)@localhost:5432/quizzivy?sslmode=disable
SUPERUSER_DSN ?= postgres://postgres:$(or $(POSTGRES_SUPERUSER_PASSWORD),postgres)@localhost:5432/postgres?sslmode=disable

.PHONY: help doctor up down reset db-shell migrate migrate-down migrate-redo \
        seed seed-volume gen gen-check contract verify-google verify-r2 verify-r2-imports dev dev-api test test-api \
        test-api-unit test-api-integration test-api-e2e test-api-all lint

help: ## Show this help
	@grep -hE '^[a-zA-Z0-9_-]+:.*?## ' $(MAKEFILE_LIST) \
		| awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-14s\033[0m %s\n", $$1, $$2}'

doctor: ## Check prerequisites (T-0.2 .. T-0.4 blockers)
	@echo "== required =="
	@command -v docker  >/dev/null && echo "  docker   $$(docker --version | cut -d' ' -f3 | tr -d ,)" || echo "  docker   MISSING"
	@command -v node    >/dev/null && echo "  node     $$(node --version)"  || echo "  node     MISSING"
	@command -v go      >/dev/null && echo "  go       $$(go version | cut -d' ' -f3)" || echo "  go       MISSING"
	@command -v psql    >/dev/null && echo "  psql     $$(psql --version | cut -d' ' -f3)" || echo "  psql     MISSING  -> T-0.4 (install postgresql-client-18)"
	@command -v goose   >/dev/null && echo "  goose    $$(goose --version 2>&1 | head -1)" || echo "  goose    MISSING  -> T-0.4"
	@echo "== credentials =="
	@test -f .env && echo "  .env     present" || echo "  .env     MISSING  -> cp .env.example .env"
	@grep -q '^VITE_GOOGLE_CLIENT_ID=.\+' .env 2>/dev/null && echo "  google   set      -> verify with: make verify-google" || echo "  google   NOT SET  -> T-0.2  docs/setup/google-oauth.md"
	@grep -q '^R2_ACCESS_KEY_ID=.\+'      .env 2>/dev/null && echo "  r2       set      -> verify with: make verify-r2" || echo "  r2       NOT SET  -> T-0.3  docs/setup/r2.md (MinIO covers local dev)"

verify-google: ## T-0.2 -- check the Google OAuth client works
	@./scripts/verify-google.sh

verify-r2: ## T-0.3 -- check the R2 bucket, credentials and privacy
	@./scripts/verify-r2.sh

R2_IMPORT_BUCKET ?= quizzivy-imports

verify-r2-imports: ## check the private Word import bucket on R2 (R2_IMPORT_BUCKET, the same as IMPORT_S3_BUCKET in deploy/production.env)
	@cd server && go run ./cmd/verify-import-storage -bucket "$(R2_IMPORT_BUCKET)"

up: ## Start postgres:18 + MinIO
	docker compose up -d --build --wait db minio
	docker compose up minio-init

down: ## Stop the stack (keeps volumes)
	docker compose down

reset: ## Destroy the stack AND its data, then start clean
	docker compose down -v
	$(MAKE) up
	$(MAKE) migrate

db-shell: ## psql as the migrate role
	psql "$(MIGRATE_DSN)"

migrate: ## Apply all migrations
	goose -dir migrations postgres "$(MIGRATE_DSN)" up

migrate-down: ## Roll back one migration
	goose -dir migrations postgres "$(MIGRATE_DSN)" down

migrate-redo: ## up -> down -> up, proving every Down works (what CI runs)
	goose -dir migrations postgres "$(MIGRATE_DSN)" up
	goose -dir migrations postgres "$(MIGRATE_DSN)" reset
	goose -dir migrations postgres "$(MIGRATE_DSN)" up

seed: ## Load seed/ (never in a migration -- spec §13.7)
	@for f in seed/*.sql; do echo "  $$f"; psql -v ON_ERROR_STOP=1 "$(MIGRATE_DSN)" -f "$$f"; done

# The volume seed (T-R9.10, seed/README.md) writes a centre's three years into a database that
# has just been migrated. It is never part of `seed`, whose glob does not reach seed/volume/, and
# it refuses any host but a local one or a CI service, so a DSN left pointing at a shared or
# production database cannot receive it. The recipe is silent (@), so only the host is printed,
# never the DSN and its password.
SEED_VOLUME_HOSTS := localhost 127.0.0.1 ::1 postgres db

seed-volume: ## Load seed/volume/volume.sql (a three-year centre) into a fresh, local, migrated database
	@host=$$(printf '%s' "$(MIGRATE_DSN)" | sed -nE 's#^postgres(ql)?://([^@/?]*@)?(\[([^]]*)\]|([^:/?]*)).*$$#\4\5#p'); \
	case " $(SEED_VOLUME_HOSTS) " in \
	  *" $$host "*) ;; \
	  *) echo "seed-volume: refused: MIGRATE_DSN's host is '$${host:-(none)}'. The volume seed loads only into a local database" >&2; \
	     echo "seed-volume: or a CI service ($(SEED_VOLUME_HOSTS)), given as a postgres:// URL." >&2; \
	     exit 1 ;; \
	esac; \
	if [ "$${QUIZZIVY_MANAGED:-}" = 1 ]; then \
	  echo "seed-volume: refused: QUIZZIVY_MANAGED=1 says $$host is a tunnel to a managed database." >&2; exit 1; \
	fi; \
	echo "  seed/volume/volume.sql -> $$host"; \
	psql -v ON_ERROR_STOP=1 "$(MIGRATE_DSN)" -f seed/volume/volume.sql

contract: ## Write the pinned contract into api/ (api/sdk-version; CONTRACT=../sdk/api for a local sdk checkout)
	scripts/contract/sync.sh

gen: contract ## Regenerate the Go server code from the pinned contract
	cd server && go tool oapi-codegen --config ../api/oapi-codegen.yaml ../api/openapi.yaml
	cd server && go run ./cmd/gencontract ../api/openapi.yaml gen/contract
	cd server && go build ./... && go test ./gen/...
	@echo "generated: api/ (pinned contract), server/gen/openapi/openapi.gen.go, server/gen/contract/"

gen-check: gen ## Fail if api/ or the generated code drifts from the pinned SDK (what CI runs)
	@git diff --exit-code -- api server/gen \
		|| (echo ""; \
		    echo "api/ or server/gen is not what the pinned SDK generates. Run 'make gen' and commit the result;"; \
		    echo "a contract change is made in Quizzivy/sdk, never in api/ (README.md)."; \
		    exit 1)
	@untracked=$$(git ls-files --others --exclude-standard -- api server/gen); \
		[ -z "$$untracked" ] || { echo "Generated files not committed: $$untracked"; exit 1; }
	@if [ -n "$(CONTRACT)" ]; then echo "api/ and server/gen match the local contract in $(CONTRACT), not the pin"; \
		else echo "api/ and server/gen match @quizzivy/sdk@$$(cat api/sdk-version)"; fi

dev: ## Run the API, plus the Word import worker when imports are configured (the web runs from Quizzivy/web)
	$(MAKE) -j2 dev-api $(if $(IMPORT_S3_BUCKET),dev-worker IMPORT_PROCESSING_ENABLED=true IMPORT_WORKER_WAKE_URL=http://localhost:8091/wake)

# Where the API and the worker write email outside production, and where the
# web's live E2E (playwright.config.ts in Quizzivy/web) reads set-password links: EMAIL_SINK_DIR,
# or tmp/email-sink when it is unset or empty, and a relative value, as
# .env.example's, taken from the repository root, as Playwright takes it.
EMAIL_SINK_PATH := $(abspath $(or $(EMAIL_SINK_DIR),tmp/email-sink))

dev-api: ## Go API on :8080
	cd server && DATABASE_URL="$(APP_DSN)" EMAIL_SINK_DIR="$(EMAIL_SINK_PATH)" go run ./cmd/api

dev-worker: ## Word import worker against the local database and bucket
	cd server && DATABASE_URL="$(APP_DSN)" EMAIL_SINK_DIR="$(EMAIL_SINK_PATH)" GOMAXPROCS=2 go run ./cmd/import-worker

test: test-api ## Run all tests

test-api-unit: ## Go unit tests: domain rules, transports with fakes, platform helpers -- no database
	cd server && go test ./...

test-api-integration: migrate ## Go integration tests: repositories and use cases against Postgres
	cd server && TEST_DATABASE_URL="$(MIGRATE_DSN)" APP_DATABASE_URL="$(APP_DSN)" TEST_MAINTENANCE_DATABASE_URL="$(MAINTENANCE_DSN)" TEST_SUPERUSER_DATABASE_URL="$(SUPERUSER_DSN)" go test -tags integration ./internal/... -count=1

test-api-e2e: migrate ## Go end-to-end tests: the whole application in-process, over HTTP, against Postgres
	cd server && TEST_DATABASE_URL="$(MIGRATE_DSN)" go test -tags e2e ./tests/... -count=1

test-api: test-api-unit test-api-integration test-api-e2e ## Every Go test, in the order the taxonomy names them

test-api-all: migrate ## The old single run, kept for the habit
	# The DB tests skip themselves when TEST_DATABASE_URL is unset, so a bare
	# `go test ./...` passes without ever touching Postgres. The Makefile knows
	# the DSN, so wire it up -- a green run here means the DB tests really ran.
	# TEST_DESTRUCTIVE stays off: `make test` must not wipe a seeded database.
	#
	# Depends on `migrate` because only internal/db applies migrations, and
	# `go test ./...` runs packages in parallel -- so every other DB-backed
	# package was relying on winning a race it does not control. CI applies them
	# in its own step for the same reason.
	#
	# Packages run in parallel against one database. Tests that diff a global
	# aggregate (the dashboard) do so inside a REPEATABLE READ transaction, so
	# another package's inserts cannot move the number between two readings.
	#
	# -count=1, as CI runs it: a DB-backed test's result depends on the schema
	# and rows behind it, which the test cache cannot see, so a cached "ok" can
	# hide a test that would fail against the database as it is now.
	cd server && TEST_DATABASE_URL="$(MIGRATE_DSN)" go test ./... -count=1

lint: ## Lint the server
	cd server && go vet ./...
	# staticcheck's SA1019 is what enforces "never use a deprecated identifier".
	cd server && go tool staticcheck ./...
	# server/.golangci.yml carries the Sonar-shaped rules (cognitive complexity,
	# nesting, duplication, unused parameters), so a finding fails here before
	# it reaches SonarLint or SonarCloud.
	cd server && go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_VERSION) run --build-tags integration,e2e
	# The query review (tests/perf_flow_test.go) builds only under tag perf.
	cd server && go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_VERSION) run --build-tags perf ./tests/...
