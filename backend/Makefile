# Chạy từ thư mục backend/. DATABASE_URL trỏ Postgres dev (deploy/compose.dev.yaml), role gn_owner khi migrate.
DEV_DB_OWNER ?= postgres://gn_owner:dev_gn_owner_password_123@127.0.0.1:5432/goodneighbors?sslmode=disable
DEV_DB_APP   ?= postgres://gn_app:dev_gn_app_password_123@127.0.0.1:5432/goodneighbors?sslmode=disable
DEV_REDIS    ?= redis://:dev_redis_password_123@127.0.0.1:6379/0

.PHONY: gen lint fmt test test-unit check build run migrate migrate-status image

gen:         ; sqlc generate
lint:        ; golangci-lint run ./...
fmt:         ; golangci-lint fmt ./...
test:        ; CGO_ENABLED=1 go test -race -timeout 5m -count=1 ./...
test-unit:   ; CGO_ENABLED=1 go test -race -short -timeout 2m -count=1 ./...
# CI: không chạy gen trước để sqlc diff bắt được code sinh chưa cập nhật
check: lint test
	sqlc diff
	sqlc vet
build:       ; CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/server ./cmd/server
migrate:     ; DATABASE_URL="$(DEV_DB_OWNER)" go run ./cmd/server migrate up
migrate-status: ; DATABASE_URL="$(DEV_DB_OWNER)" go run ./cmd/server migrate status
run:         ; DATABASE_URL="$(DEV_DB_APP)" REDIS_URL="$(DEV_REDIS)" go run ./cmd/server serve --role=all
image:       ; docker build -t goodneighbors/server:latest .
