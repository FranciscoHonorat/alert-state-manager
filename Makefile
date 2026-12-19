-include .env
export

SHELL := /usr/bin/env bash
.DEFAULT_GOAL := help

MIGRATIONS_DIR := migrations
BIN_DIR        := bin
APP_BIN        := $(BIN_DIR)/api

.PHONY: help test test-domain test-cover vet lint fmt check run build clean \
	db-up db-down db-reset db-psql \
	migrate-up migrate-down migrate-status migrate-create

help: ## Mostra os comandos disponíveis
	@grep -h -E '^[a-zA-Z0-9_-]+:.*?## .*$$' $(MAKEFILE_LIST) | \
		awk 'BEGIN {FS = ":.*?## "}; {printf "\033[36m%-18s\033[0m %s\n", $$1, $$2}'

## --- Testes & Qualidade ---

test: ## Roda todos os testes com detector de race
	go test -race -count=1 ./...

test-domain: ## Roda os testes de internal/domain em modo verboso (TDD)
	go test -v -race -count=1 ./internal/domain/...

test-cover: ## Gera relatório de cobertura de testes
	go test -race -count=1 -coverprofile=coverage.out ./...
	go tool cover -func=coverage.out

vet: ## Executa análise estática com go vet
	go vet ./...

lint: ## Executa golangci-lint
	golangci-lint run ./...

fmt: ## Formata o código Go (gofmt + goimports via golangci-lint)
	golangci-lint fmt ./...

check: vet lint test ## Executa vet, lint e testes

## --- Build & Execução ---

run: ## Executa a API localmente
	go run ./cmd/api

build: ## Compila o binário da API em bin/api
	@mkdir -p $(BIN_DIR)
	go build -o $(APP_BIN) ./cmd/api

clean: ## Remove artefatos de build e cobertura
	rm -rf $(BIN_DIR) coverage.out coverage.html

## --- Banco de Dados (Docker Compose) ---

db-up: ## Sobe o PostgreSQL local
	docker compose up -d postgres

db-down: ## Para os containers locais
	docker compose down

db-reset: ## Recria o PostgreSQL local apagando volumes
	docker compose down -v
	docker compose up -d postgres

db-psql: ## Abre o psql dentro do container PostgreSQL
	@test -n "$(POSTGRES_USER)" || (echo "POSTGRES_USER não definido"; exit 1)
	@test -n "$(POSTGRES_DB)" || (echo "POSTGRES_DB não definido"; exit 1)
	docker compose exec postgres psql -U "$(POSTGRES_USER)" -d "$(POSTGRES_DB)"

## --- Migrations (golang-migrate) ---

migrate-up: ## Aplica todas as migrations pendentes
	@test -n "$(DATABASE_URL)" || (echo "DATABASE_URL não definida"; exit 1)
	migrate -path $(MIGRATIONS_DIR) -database "$(DATABASE_URL)" up

migrate-down: ## Reverte a última migration aplicada
	@test -n "$(DATABASE_URL)" || (echo "DATABASE_URL não definida"; exit 1)
	migrate -path $(MIGRATIONS_DIR) -database "$(DATABASE_URL)" down 1

migrate-status: ## Mostra a versão atual da migration
	@test -n "$(DATABASE_URL)" || (echo "DATABASE_URL não definida"; exit 1)
	migrate -path $(MIGRATIONS_DIR) -database "$(DATABASE_URL)" version

migrate-create: ## Cria nova migration (uso: make migrate-create NAME=add_outbox)
	@test -n "$(NAME)" || (echo "Informe NAME, ex.: make migrate-create NAME=add_outbox"; exit 1)
	migrate create -ext sql -dir $(MIGRATIONS_DIR) -seq $(NAME)
