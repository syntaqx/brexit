# Brexit Makefile

SHELL := bash
.SHELLFLAGS := -eu -o pipefail -c

GO          ?= go
PNPM        ?= pnpm
SQLC        ?= go run github.com/sqlc-dev/sqlc/cmd/sqlc
DB_URL      ?= postgres://brexit:brexit@localhost:5432/brexit?sslmode=disable

BINS := api webhooks worker migrate

.PHONY: help
help: ## Show this help.
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | awk 'BEGIN{FS=":.*?## "}{printf "  %-22s %s\n", $$1, $$2}'

# -------- infra --------

.PHONY: dev
dev: .env ## Start local Docker services (Postgres) and apply migrations.
	docker compose up -d
	@echo "Waiting for Postgres..."
	@for i in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15; do \
	  docker compose exec -T postgres pg_isready -U brexit -d brexit >/dev/null 2>&1 && break || sleep 1; \
	done
	@$(MAKE) migrate

# Bootstrap a local .env from the committed example. `.env.example` is
# the canonical default for local dev — no credentials, all-local
# adapters, points at the Docker Compose Postgres. Vendor sandboxes
# get layered in via `.env.local` (gitignored) when you need them.
.env:
	@test -f .env || (cp .env.example .env && echo "==> created .env from .env.example")

.PHONY: dev-down
dev-down: ## Stop local Docker services.
	docker compose down

.PHONY: dev-reset
dev-reset: ## Tear down local infra and volumes, then bring back up clean.
	docker compose down -v
	$(MAKE) dev

# -------- run --------

.PHONY: run
run: .env ## Run the API binary locally (foreground).
	$(GO) run ./cmd/api

.PHONY: run-webhooks
run-webhooks: .env ## Run the webhook receiver.
	$(GO) run ./cmd/webhooks

.PHONY: run-worker
run-worker: .env ## Run the River (Postgres-backed) worker.
	$(GO) run ./cmd/worker

.PHONY: play
play: .env ## Boot api + webhooks + worker + apps/web + apps/sudo concurrently. Ctrl-C stops all.
	@echo "==> brexit play: api :8080  webhooks :8081  worker (-)  web :3000  sudo :3001"
	@echo "==> seed first if you haven't: make seed"
	@trap 'kill 0' INT TERM EXIT; \
	  $(GO) run ./cmd/api          2>&1 | sed -u 's/^/[api]      /' & \
	  $(GO) run ./cmd/webhooks     2>&1 | sed -u 's/^/[webhooks] /' & \
	  $(GO) run ./cmd/worker       2>&1 | sed -u 's/^/[worker]   /' & \
	  (cd apps/web  && $(PNPM) dev) 2>&1 | sed -u 's/^/[web]      /' & \
	  (cd apps/sudo && $(PNPM) dev) 2>&1 | sed -u 's/^/[sudo]     /' & \
	  wait

.PHONY: stop
stop: ## Kill anything bound to local dev ports (8080 8081 3000 3001). Use when Ctrl-C left orphans.
	@for port in 8080 8081 3000 3001; do \
	  if command -v lsof >/dev/null 2>&1; then \
	    pids=$$(lsof -ti :$$port 2>/dev/null || true); \
	  else \
	    pids=$$(netstat -ano 2>/dev/null | awk -v p=:$$port '$$2 ~ p"$$" && $$4 == "LISTENING" {print $$5}' | sort -u); \
	  fi; \
	  if [ -n "$$pids" ]; then \
	    echo "killing port $$port -> $$pids"; \
	    for pid in $$pids; do \
	      if command -v taskkill >/dev/null 2>&1; then taskkill //F //PID $$pid >/dev/null 2>&1 || true; \
	      else kill -9 $$pid 2>/dev/null || true; fi; \
	    done; \
	  fi; \
	done
	@echo "==> brexit stop: done"

# -------- build --------

.PHONY: build
build: ## Build all Go binaries into ./bin.
	@mkdir -p bin
	@for b in $(BINS); do \
	  echo "build $$b"; \
	  CGO_ENABLED=0 $(GO) build -o bin/$$b ./cmd/$$b; \
	done

# -------- codegen --------

.PHONY: generate
generate: openapi ## Regenerate OpenAPI spec from Huma handlers.

.PHONY: openapi
openapi: ## Regenerate openapi/openapi.yaml from huma handlers.
	$(GO) run ./cmd/dump-openapi -output openapi/openapi.yaml

# SDK generation (TypeScript client from openapi.yaml) is a roadmap
# item. The `sdk/` workspace doesn't exist yet; once it does, wire it
# back into `make generate`.

.PHONY: sqlc
sqlc: ## Regenerate sqlc query bindings.
	$(SQLC) -f sqlc/sqlc.yaml generate

# -------- migrate / seed --------

.PHONY: migrate
migrate: ## Apply pending DB migrations.
	DATABASE_URL="$(DB_URL)" $(GO) run ./cmd/migrate

.PHONY: migrate-new
migrate-new: ## Create a new migration: make migrate-new NAME=description
	@test -n "$(NAME)" || (echo "NAME is required: make migrate-new NAME=create_widgets" && exit 1)
	@next=$$(ls internal/migrations/sql 2>/dev/null | grep -oE '^[0-9]+' | sort -n | tail -1); \
	  next=$$(printf "%04d" $$((10#$${next:-0} + 1))); \
	  touch internal/migrations/sql/$${next}_$(NAME).up.sql internal/migrations/sql/$${next}_$(NAME).down.sql; \
	  echo "Created internal/migrations/sql/$${next}_$(NAME).{up,down}.sql"

.PHONY: seed
seed: ## Seed local DB with demo data (idempotent).
	DATABASE_URL="$(DB_URL)" $(GO) run ./scripts/seed

# -------- quality --------

.PHONY: test
test: ## Run all tests.
	$(GO) test ./... -race -count=1

.PHONY: test-short
test-short: ## Run fast tests only.
	$(GO) test ./... -short

.PHONY: lint
lint: ## Run golangci-lint.
	golangci-lint run ./...

.PHONY: tidy
tidy: ## go mod tidy.
	$(GO) mod tidy

.PHONY: fmt
fmt: ## go fmt.
	$(GO) fmt ./...

# -------- fly.io --------

# Brexit ships a Postgres+River workflow engine as the default
# (internal/adapters/workflows/postgres); the Temporal-backed adapter is a
# documented stub (internal/adapters/workflows/temporal/doc.go). If/when it
# ships, add brexit-temporal-worker here, restore the deploy target below,
# and re-add the matrix entry in .github/workflows/deploy.yml.
FLY_APPS := brexit-api brexit-webhooks brexit-worker

.PHONY: fly-bootstrap
fly-bootstrap: ## One-time: create the Fly apps. Run once per Fly org.
	@for app in $(FLY_APPS); do \
	  echo "creating $$app (no-op if exists)..."; \
	  flyctl apps create $$app --org personal 2>/dev/null || true; \
	done
	@echo
	@echo "Next: set per-app secrets (DATABASE_URL is required on brexit-api for migrations):"
	@echo "  flyctl secrets set --app brexit-api DATABASE_URL=..."
	@echo "  flyctl secrets set --app brexit-webhooks DATABASE_URL=... LITHIC_WEBHOOK_SECRET=... PLAID_WEBHOOK_SECRET=... INCREASE_WEBHOOK_SECRET=... PERSONA_WEBHOOK_SECRET=..."
	@echo "  flyctl secrets set --app brexit-worker  DATABASE_URL=... NATS_URL=..."

.PHONY: fly-deploy-api
fly-deploy-api: ## Deploy the API app from the local checkout (uses release_command to migrate).
	flyctl deploy . --config cmd/api/fly.toml --app brexit-api --dockerfile Dockerfile --remote-only

.PHONY: fly-deploy-webhooks
fly-deploy-webhooks: ## Deploy the webhooks app.
	flyctl deploy . --config cmd/webhooks/fly.toml --app brexit-webhooks --dockerfile Dockerfile --remote-only

.PHONY: fly-deploy-worker
fly-deploy-worker: ## Deploy the NATS worker.
	flyctl deploy . --config cmd/worker/fly.toml --app brexit-worker --dockerfile Dockerfile --remote-only

.PHONY: fly-deploy-all
fly-deploy-all: fly-deploy-api fly-deploy-webhooks fly-deploy-worker ## Deploy every Fly app sequentially.

.PHONY: fly-migrate
fly-migrate: ## Manually run pending migrations against the brexit-api Fly app.
	MSYS_NO_PATHCONV=1 MSYS2_ARG_CONV_EXCL='*' flyctl ssh console --app brexit-api -C /usr/local/bin/migrate

.PHONY: fly-seed
fly-seed: ## Seed production via the deployed brexit-api image (idempotent).
	MSYS_NO_PATHCONV=1 MSYS2_ARG_CONV_EXCL='*' flyctl ssh console --app brexit-api -C /usr/local/bin/seed
