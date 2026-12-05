PROTO_FILE := ledger/v1/ledger.proto
GATEWAY_PROTO_PACKAGE := gateway/ledger/v1;ledgerv1

.PHONY: proto

proto:
	PATH="$$PATH:$$(go env GOPATH)/bin" protoc -I ./proto \
		--go_out=./ledger --go_opt=paths=source_relative \
		--go-grpc_out=./ledger --go-grpc_opt=paths=source_relative \
		proto/$(PROTO_FILE)
	PATH="$$PATH:$$(go env GOPATH)/bin" protoc -I ./proto \
		--go_out=./gateway --go_opt=paths=source_relative --go_opt='M$(PROTO_FILE)=$(GATEWAY_PROTO_PACKAGE)' \
		--go-grpc_out=./gateway --go-grpc_opt=paths=source_relative --go-grpc_opt='M$(PROTO_FILE)=$(GATEWAY_PROTO_PACKAGE)' \
		proto/$(PROTO_FILE)
