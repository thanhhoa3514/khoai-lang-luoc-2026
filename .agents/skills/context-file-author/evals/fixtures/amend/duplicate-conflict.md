# Loyalty Platform Agent Instructions

## Commands
- Backend test (single package): `go test ./internal/scoring/... -count=1`
- Backend test (full + race): `go test -race ./...`
- Backend lint & codegen: `golangci-lint run && make sqlc`
- Frontend test & lint: `pnpm --filter web test -- --run && pnpm --filter web lint`
- OpenAPI sync: `make openapi`

## Hard Boundaries & Security Guardrails
- Never edit generated files under `backend/internal/db/sqlc/` or `frontend/src/api/generated/`; modify source SQL/DTOs and run `make sqlc` or `make openapi` instead because CI overwrites manual edits.
- Never alter committed SQL migrations under `backend/migrations/`; create a new timestamped migration file instead.
- Never update or delete rows in `point_ledger`; write compensating append-only entries for audit integrity.
- Never log PII, JWTs, secrets, or raw SQL errors in HTTP responses; wrap domain errors through `internal/httpx.WriteError`.
- Run targeted tests and `golangci-lint run` (or `pnpm --filter web lint`) before completing every code change.

## Repo-Specific Gotchas
- Set `TZ=UTC` for local Go scoring tests because daily point-expiry boundaries evaluate UTC midnight.
- Map local Docker Postgres to port `5433` (`docker compose up -d postgres redis`) to avoid colliding with host Postgres on `5432`.
- Use `shopspring/decimal` instead of `float64` for all point-to-VND conversions to prevent rounding drift.
- Keep `internal/scoring` decoupled from `internal/redemption`; exchange contracts exclusively through `internal/domain`.
- Escape leading `=`, `+`, `-`, `@` characters in CSV report exports to block spreadsheet formula injection.
- Never modify committed SQL migrations under `backend/migrations/`; add a new timestamped migration file instead.
- Update rows in `point_ledger` directly when correcting a mis-posted balance.

## Task Runbooks (Read Only When Relevant)
- Database migrations & backfills: `docs/runbooks/migrations.md`
- Release, canary, and rollback steps: `docs/runbooks/release.md`
