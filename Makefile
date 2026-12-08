GO ?= go
GOFMT ?= gofmt
CGO_ENABLED ?= 1

.PHONY: fmt vet lint test run sqlc sqlc-check migrate-check

fmt:
	$(GOFMT) -w $$(find . -name '*.go' -not -path './internal/repo/sqlc/*')

vet:
	$(GO) vet ./...

lint:
	golangci-lint run

test:
	CGO_ENABLED=$(CGO_ENABLED) $(GO) test -race -count=1 ./...

run:
	$(GO) run ./cmd/api

sqlc:
	sqlc generate

sqlc-check:
	sqlc diff

migrate-check:
	$(GO) test -count=1 ./e2e -run TestMigrations
