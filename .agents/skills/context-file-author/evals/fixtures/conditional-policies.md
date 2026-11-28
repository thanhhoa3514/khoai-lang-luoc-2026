# Orders Service Agent Instructions

## Commands
- Test: `go test ./...`
- Lint: `golangci-lint run`
- Codegen: `make sqlc && make openapi`

## Repository Policies
- If you modify any SQL file in `internal/db/queries/`, regenerate typed Go queries with `make sqlc`.
- If you add or modify an HTTP handler, regenerate `api/openapi.yaml` via `make openapi`.
- When editing repository methods, accept `context.Context` as the first parameter.
- If you touch `internal/ledger/`, never update or delete existing ledger rows because entries are append-only for audit compliance.
- When adding a new environment variable, register it in `internal/config/config.go` and `.env.example`.
- If you create a background worker, bound concurrency with `errgroup.SetLimit` instead of spawning unbounded goroutines.
- Whenever you log HTTP requests, redact `Authorization`, `Cookie`, and `customer_tax_id` fields.
