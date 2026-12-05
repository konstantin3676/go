PROTO_FILE := ledger/v1/ledger.proto
GATEWAY_PROTO_PACKAGE := gateway/ledger/v1;ledgerv1

.DEFAULT_GOAL := build
.PHONY: build test migrate-up migrate-down compose-up compose-down logs proto

build:
	mkdir -p bin
	go -C gateway build -o ../bin/gateway .
	go -C ledger build -o ../bin/ledger ./cmd

test:
	go -C gateway test ./...
	go -C ledger test ./...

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
