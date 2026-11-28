# Good Neighbors backend — agent rules

## Commands
- Dev DB + Redis: `cd ../deploy && docker compose -f compose.yaml -f compose.dev.yaml --env-file .env.dev up -d postgres redis`
- Migrate: `make migrate` · status: `make migrate-status` · run: `make run`
- Run `make gen` after every change to `migrations/` or `internal/store/queries/`
- Fast tests (no Docker): `make test-unit`
- Run `make check` before reporting done or committing (lint + `go test -race` + integration via Docker + `sqlc diff`/`vet`)

## Security guardrails
- Change schema only via a new `migrations/0000N_<name>.sql` (goose Up/Down, wrap `$$` bodies in `StatementBegin/End`) instead of editing an applied one, because goose never re-runs it. `../db/schema.sql` is reference-only.
- Write SQL only in `internal/store/queries/*.sql` instead of hand-editing `internal/store/dbgen/`, because `sqlc diff` fails `make check`. Always use `$1` params, never string concatenation.
- Read config from env (`DATABASE_URL`, `REDIS_URL`) instead of hard-coding, and never commit `../deploy/.env*`, because they hold real passwords.
- Never log tokens, JWS, or push tokens; log via `slog` with `request_id`.
- Update `../backend-architecture.md` or `../db/db-design.md` in the same change when you alter an API, table, or business rule, because the design side reads them as truth.

## Invariants
- Lock order: wallet (`ORDER BY item_type`) → ledger → progress → daily_record, because other orders deadlock (`40P01`).
- Always wrap transactions in `platform.InTx`; never call HTTP/Redis/Apple inside one (session `lock_timeout` 1000ms, `statement_timeout` 3000ms).
- Idempotency only via UNIQUE + `ON CONFLICT DO NOTHING`, never Redis, because Redis is fail-open.
- Invalidate Redis cache after commit, not before, because a pre-commit delete lets readers refill stale data.
- Insert river jobs with `deps.River.InsertTx` in the same transaction as the data.
- Return errors via `httpx.WriteError` with a stable `code` string, because iOS switches on it.
- Always run tests with `-race`; add `goleak` to concurrent tests.

Task list: `docs/roadmap.md`.
