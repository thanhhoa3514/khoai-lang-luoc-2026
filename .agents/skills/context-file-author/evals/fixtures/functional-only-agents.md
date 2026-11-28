# Loyalty Core Agent Instructions

## Commands
- Build: `go build ./...`
- Test single package: `go test ./internal/scoring/... -count=1`
- Test full: `go test ./...`
- Lint: `golangci-lint run`

## Architecture & Gotchas
- Run `make sqlc` after modifying SQL files under `internal/db/queries/` because repositories depend on generated types.
- Pass `TZ=UTC` when running local scoring tests because daily point-expiry buckets compare UTC midnight boundaries.
- Use `decimal.Decimal` from `shopspring/decimal` for point-to-cash conversion instead of `float64` to avoid rounding drift.
- Keep `internal/scoring` decoupled from `internal/redemption`; share read contracts through `internal/domain`.
