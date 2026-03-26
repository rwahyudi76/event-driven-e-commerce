# ---------------------------------------------------------------------------
# Event-Driven E-Commerce — Makefile
# ---------------------------------------------------------------------------
# Usage: make <target>
# Run `make help` for a full list of targets.
# ---------------------------------------------------------------------------

SHELL := /bin/bash
.DEFAULT_GOAL := help

COMPOSE      := docker compose
COMPOSE_FILE := -f docker-compose.yml
COMPOSE_DEV  := -f docker-compose.yml -f docker-compose.dev.yml

SERVICES := gateway user product order payment notification

# Colours
CYAN  := \033[0;36m
RESET := \033[0m

## ─── Infrastructure ────────────────────────────────────────────────────────

.PHONY: up
up: ## Start all services (production mode)
	$(COMPOSE) $(COMPOSE_FILE) up -d --build

.PHONY: down
down: ## Stop and remove all containers
	$(COMPOSE) $(COMPOSE_FILE) down

.PHONY: dev
dev: ## Start all services with hot-reload (dev mode)
	$(COMPOSE) $(COMPOSE_DEV) up --build

.PHONY: infra
infra: ## Start only infrastructure (postgres, redis, rabbitmq, prometheus, grafana)
	$(COMPOSE) $(COMPOSE_FILE) up -d \
		postgres-user postgres-product postgres-order postgres-payment \
		rabbitmq redis prometheus grafana

.PHONY: clean
clean: ## Stop containers and remove volumes
	$(COMPOSE) $(COMPOSE_FILE) down -v --remove-orphans

## ─── Build ─────────────────────────────────────────────────────────────────

.PHONY: build
build: ## Build all Docker images
	$(COMPOSE) $(COMPOSE_FILE) build --parallel

.PHONY: build-service
build-service: ## Build a single service image. Usage: make build-service SERVICE=gateway
	$(COMPOSE) $(COMPOSE_FILE) build $(SERVICE)

.PHONY: build-local
build-local: ## Build all Go binaries locally (no Docker)
	@for svc in $(SERVICES); do \
		echo "$(CYAN)Building $$svc...$(RESET)"; \
		(cd services/$$svc && go build -o /tmp/$$svc-bin ./cmd/main.go) && \
		echo "$(CYAN)$$svc: OK$(RESET)" || echo "$$svc: FAILED"; \
	done

## ─── Testing ───────────────────────────────────────────────────────────────

.PHONY: test
test: ## Run all unit tests
	@echo "$(CYAN)Running shared tests...$(RESET)"
	cd shared && go test ./... -v -count=1
	@for svc in $(SERVICES); do \
		echo "$(CYAN)Testing $$svc...$(RESET)"; \
		(cd services/$$svc && go test ./... -v -count=1) || true; \
	done

.PHONY: test-shared
test-shared: ## Run tests for the shared module only
	cd shared && go test ./... -v -count=1

.PHONY: test-coverage
test-coverage: ## Run tests with coverage report
	@for svc in $(SERVICES); do \
		echo "$(CYAN)Coverage for $$svc...$(RESET)"; \
		(cd services/$$svc && go test ./... -coverprofile=/tmp/$$svc-coverage.out) || true; \
		(cd services/$$svc && go tool cover -func=/tmp/$$svc-coverage.out 2>/dev/null | tail -1) || true; \
	done

## ─── Linting ───────────────────────────────────────────────────────────────

.PHONY: lint
lint: ## Run golangci-lint on all modules
	@which golangci-lint > /dev/null || (echo "Install golangci-lint: https://golangci-lint.run/usage/install/" && exit 1)
	cd shared && golangci-lint run ./...
	@for svc in $(SERVICES); do \
		echo "$(CYAN)Linting $$svc...$(RESET)"; \
		(cd services/$$svc && golangci-lint run ./...) || true; \
	done

.PHONY: vet
vet: ## Run go vet on all modules
	cd shared && go vet ./...
	@for svc in $(SERVICES); do \
		(cd services/$$svc && go vet ./...); \
	done

.PHONY: fmt
fmt: ## Run gofmt on all Go files
	gofmt -w shared/
	@for svc in $(SERVICES); do gofmt -w services/$$svc/; done

## ─── Database migrations ───────────────────────────────────────────────────

.PHONY: migrate
migrate: ## Apply all migrations (requires running postgres containers)
	@echo "$(CYAN)Applying user migrations...$(RESET)"
	docker exec -i $$(docker compose $(COMPOSE_FILE) ps -q postgres-user) \
		psql -U ecom -d userdb < services/user/migrations/001_init.sql
	@echo "$(CYAN)Applying product migrations...$(RESET)"
	docker exec -i $$(docker compose $(COMPOSE_FILE) ps -q postgres-product) \
		psql -U ecom -d productdb < services/product/migrations/001_init.sql
	@echo "$(CYAN)Applying order migrations...$(RESET)"
	docker exec -i $$(docker compose $(COMPOSE_FILE) ps -q postgres-order) \
		psql -U ecom -d orderdb < services/order/migrations/001_init.sql
	@echo "$(CYAN)Applying payment migrations...$(RESET)"
	docker exec -i $$(docker compose $(COMPOSE_FILE) ps -q postgres-payment) \
		psql -U ecom -d paymentdb < services/payment/migrations/001_init.sql
	@echo "$(CYAN)All migrations applied.$(RESET)"

## ─── Logs & Debug ──────────────────────────────────────────────────────────

.PHONY: logs
logs: ## Tail logs for all services
	$(COMPOSE) $(COMPOSE_FILE) logs -f

.PHONY: logs-service
logs-service: ## Tail logs for a single service. Usage: make logs-service SERVICE=gateway
	$(COMPOSE) $(COMPOSE_FILE) logs -f $(SERVICE)

.PHONY: ps
ps: ## Show running containers
	$(COMPOSE) $(COMPOSE_FILE) ps

.PHONY: shell
shell: ## Open a shell in a running service. Usage: make shell SERVICE=gateway
	$(COMPOSE) $(COMPOSE_FILE) exec $(SERVICE) sh

## ─── Tidy ──────────────────────────────────────────────────────────────────

.PHONY: tidy
tidy: ## Run go mod tidy on all modules
	cd shared && go mod tidy
	@for svc in $(SERVICES); do \
		echo "$(CYAN)Tidying $$svc...$(RESET)"; \
		(cd services/$$svc && go mod tidy) || true; \
	done

## ─── Help ──────────────────────────────────────────────────────────────────

.PHONY: help
help: ## Print this help
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) \
		| awk 'BEGIN {FS = ":.*?## "}; {printf "$(CYAN)%-22s$(RESET) %s\n", $$1, $$2}'
