PROTO_FILE := ledger/v1/ledger.proto
GATEWAY_PROTO_PACKAGE := gateway/ledger/v1;ledgerv1
LEDGER_GO ?= go

.DEFAULT_GOAL := build
.PHONY: build test check-ledger-go migrate-up migrate-down compose-up compose-down logs proto

build: check-ledger-go
	mkdir -p bin
	go -C gateway build -o ../bin/gateway .
	GOTOOLCHAIN=local "$(LEDGER_GO)" -C ledger build -o ../bin/ledger ./cmd

test: check-ledger-go
	go -C gateway test ./...
	GOTOOLCHAIN=local "$(LEDGER_GO)" -C ledger test ./...

check-ledger-go:
	@version=$$(GOTOOLCHAIN=local "$(LEDGER_GO)" env GOVERSION) || exit 1; \
	case "$$version" in \
		go1.25.*) ;; \
		*) printf 'Ledger requires Go 1.25.x; found %s. Set LEDGER_GO to a Go 1.25 executable.\n' "$$version" >&2; exit 1 ;; \
	esac

migrate-up migrate-down:
	@if [ -z "$$DATABASE_URL" ] && [ -f .env ]; then . ./.env; fi; \
		: "$${DATABASE_URL:?Set DATABASE_URL in .env or in the environment}"; \
		PATH="$$PATH:$$(go env GOPATH)/bin" goose -dir ./ledger/migrations postgres "$$DATABASE_URL" $(patsubst migrate-%,%,$@)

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
		proto/$(PROTO_FILE)
	PATH="$$PATH:$$(go env GOPATH)/bin" protoc -I ./proto \
		--go_out=./gateway --go_opt=paths=source_relative --go_opt='M$(PROTO_FILE)=$(GATEWAY_PROTO_PACKAGE)' \
		--go-grpc_out=./gateway --go-grpc_opt=paths=source_relative --go-grpc_opt='M$(PROTO_FILE)=$(GATEWAY_PROTO_PACKAGE)' \
		proto/$(PROTO_FILE)
