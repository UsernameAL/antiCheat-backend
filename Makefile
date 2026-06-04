APP_BIN := bin/drafttrace-api.exe

.PHONY: setup run test tidy sqlc migrate-up docker-up docker-down

setup:
	go mod download

run:
	go run ./cmd/api

test:
	go test ./...

tidy:
	go mod tidy

sqlc:
	sqlc generate

migrate-up:
	goose -dir migrations postgres "$$DATABASE_URL" up

docker-up:
	docker compose up -d postgres redis

docker-down:
	docker compose down
