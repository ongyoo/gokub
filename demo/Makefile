SCORE_MIN ?= 80

.PHONY: run dev up down logs test build fmt vet lint docs tidy migrate migrate-down migrate-new doctor score graph graph-check

run:
	go run ./cmd/demo-service

## dev: start the database, then run the service locally
dev: up
	go run ./cmd/demo-service

## up: start dependencies (database) in the background
up:
	docker compose up -d postgres

## down: stop and remove containers
down:
	docker compose down

## logs: follow container logs
logs:
	docker compose logs -f

test:
	go test -race -cover ./...

build:
	go build ./...

fmt:
	gofmt -w $$(find cmd internal pkg config -name '*.go')

vet:
	go vet ./...

lint:
	golangci-lint run ./...

## docs: generate Swagger docs from the handler annotations (needs the swag CLI)
docs:
	swag init -g cmd/demo-service/main.go -o docs

tidy:
	go mod tidy

## migrate: apply SQL migrations (needs the golang-migrate CLI and DATABASE_URL)
migrate:
	migrate -path migrations -database "$(DATABASE_URL)" up

## migrate-down: roll back the last migration
migrate-down:
	migrate -path migrations -database "$(DATABASE_URL)" down 1

## migrate-new: create a new empty migration, e.g. make migrate-new name=add_orders
migrate-new:
	migrate create -ext sql -dir migrations -seq $(name)

doctor:
	gokub doctor

score:
	gokub score --fail-under $(SCORE_MIN)

graph:
	gokub graph

graph-check:
	gokub graph --check
