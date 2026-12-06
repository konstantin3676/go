LEDGER_PROTO_FILE := ledger/v1/ledger.proto
AUTH_PROTO_FILE := auth/v1/auth.proto
GATEWAY_PROTO_PACKAGE := gateway/ledger/v1;ledgerv1
GATEWAY_AUTH_PROTO_PACKAGE := gateway/auth/v1;authv1
LEDGER_GO ?= go

.DEFAULT_GOAL := build
.PHONY: build test check-ledger-go migrate-up migrate-down compose-up compose-down logs proto

build: check-ledger-go
	mkdir -p bin
	go -C gateway build -o ../bin/gateway .
	GOTOOLCHAIN=local "$(LEDGER_GO)" -C ledger build -o ../bin/ledger ./cmd
	go -C auth build -o ../bin/auth ./cmd

test: check-ledger-go
	go -C gateway test ./...
	GOTOOLCHAIN=local "$(LEDGER_GO)" -C ledger test ./...
	go -C auth test ./...

check-ledger-go:
	@version=$$(GOTOOLCHAIN=local "$(LEDGER_GO)" env GOVERSION) || exit 1; \
	case "$$version" in \
		go1.25.*) ;; \
		*) printf 'Ledger requires Go 1.25.x; found %s. Set LEDGER_GO to a Go 1.25 executable.\n' "$$version" >&2; exit 1 ;; \
	esac

migrate-up: migration_order := ledger auth
migrate-down: migration_order := auth ledger
migrate-up migrate-down:
	@set -e; \
	ledger_dsn=$${LEDGER_MIGRATION_DATABASE_URL:-$$DATABASE_URL}; \
	auth_dsn=$${AUTH_MIGRATION_DATABASE_URL:-$$DATABASE_URL}; \
	if [ -z "$$ledger_dsn" ] || [ -z "$$auth_dsn" ]; then \
		if [ -f .env ]; then . ./.env; fi; \
		ledger_dsn=$${ledger_dsn:-$${LEDGER_MIGRATION_DATABASE_URL:-$$DATABASE_URL}}; \
		auth_dsn=$${auth_dsn:-$${AUTH_MIGRATION_DATABASE_URL:-$$DATABASE_URL}}; \
	fi; \
	: "$${ledger_dsn:?Set LEDGER_MIGRATION_DATABASE_URL or DATABASE_URL}"; \
	: "$${auth_dsn:?Set AUTH_MIGRATION_DATABASE_URL or DATABASE_URL}"; \
	export PATH="$$PATH:$$(go env GOPATH)/bin"; \
	for service in $(migration_order); do \
		case "$$service" in \
			ledger) dsn=$$ledger_dsn; journal=goose_db_version ;; \
			auth) dsn=$$auth_dsn; journal=goose_db_version_auth ;; \
		esac; \
		goose -dir "./$$service/migrations" -table "$$journal" postgres "$$dsn" $(patsubst migrate-%,%,$@); \
	done

compose-up:
	docker compose up -d --build --wait

compose-down:
	docker compose down

logs:
	docker compose logs -f gateway db

proto:
	PATH="$$PATH:$$(go env GOPATH)/bin" protoc -I ./proto \
		--go_out=./ledger --go_opt=paths=source_relative \
		--go-grpc_out=./ledger --go-grpc_opt=paths=source_relative \
		proto/$(LEDGER_PROTO_FILE)
	PATH="$$PATH:$$(go env GOPATH)/bin" protoc -I ./proto \
		--go_out=./auth --go_opt=paths=source_relative \
		--go-grpc_out=./auth --go-grpc_opt=paths=source_relative \
		proto/$(AUTH_PROTO_FILE)
	PATH="$$PATH:$$(go env GOPATH)/bin" protoc -I ./proto \
		--go_out=./gateway --go_opt=paths=source_relative \
		--go_opt='M$(LEDGER_PROTO_FILE)=$(GATEWAY_PROTO_PACKAGE)' \
		--go_opt='M$(AUTH_PROTO_FILE)=$(GATEWAY_AUTH_PROTO_PACKAGE)' \
		--go-grpc_out=./gateway --go-grpc_opt=paths=source_relative \
		--go-grpc_opt='M$(LEDGER_PROTO_FILE)=$(GATEWAY_PROTO_PACKAGE)' \
		--go-grpc_opt='M$(AUTH_PROTO_FILE)=$(GATEWAY_AUTH_PROTO_PACKAGE)' \
		proto/$(LEDGER_PROTO_FILE) proto/$(AUTH_PROTO_FILE)
