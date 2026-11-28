# Monolithic CLAUDE.md (Anti-Pattern Fixture)

Welcome to the Enterprise Loyalty Platform! This repository is a large monorepo containing Go microservices, Next.js admin consoles, Terraform modules, and database migration scripts.

## Directory Structure
```text
platform/
├── backend/
│   ├── cmd/
│   ├── internal/
│   └── migrations/
├── frontend/
│   ├── app/
│   └── components/
└── infra/
    ├── terraform/
    └── helm/
```

## Commands
- Backend test: `go test ./...`
- Frontend test: `pnpm --filter web test`
- Lint: `golangci-lint run && pnpm --filter web lint`

## Hard Boundaries
- Never hand-edit generated files under `backend/internal/db/sqlc/` or `frontend/src/api/generated/`.
- Never log PII, access tokens, or raw SQL errors in API responses.
- Never alter committed SQL migrations under `backend/migrations/`.

## Database Migration Runbook
### Pre-Migration Checks
#### Step 1: Lock Analysis
Verify whether the table exceeds 5 million rows in staging before adding any `ALTER TABLE` statement.
Check `pg_stat_user_tables` for live tuple count and autovacuum frequency.
Estimate table rewrite cost for column type changes and avoid `ACCESS EXCLUSIVE` locks during trading hours.
Confirm whether `CREATE INDEX CONCURRENTLY` is required and ensure it runs outside an explicit transaction block.
#### Step 2: Backfill Planning
Split backfills into idempotent chunks of 5,000 rows keyed by primary key range.
Sleep 100ms between batches to keep replication lag below 500ms on read replicas.
Record checkpoint watermarks in `migration_backfill_state` so interrupted jobs resume safely.
Verify rollback scripts restore previous read behavior without dropping newly written data.
#### Step 3: Dual-Write Rollout
Deploy schema addition first as nullable column with no default table rewrite.
Deploy application code writing both old and new columns behind feature flag `MIGRATION_DUAL_WRITE`.
Run historical backfill worker until zero null rows remain for the target date range.
Switch read path behind feature flag `MIGRATION_READ_V2` and monitor error rates for 24 hours.
Verify p99 query latency via Grafana dashboard `pg-loyalty-core` before removing old writes.
Remove legacy column only in a separate follow-up PR at least one release cycle later.
#### Step 4: Staging Dry-Run
Restore anonymized production snapshot into `staging-db-01`.
Run `migrate -path backend/migrations -database "$STAGING_DB_URL" up` and time execution.
Verify migration completes in under 15 seconds with zero blocked queries in `pg_stat_activity`.
Run full API regression suite against staging before opening the production deployment ticket.
Capture `EXPLAIN (ANALYZE, BUFFERS)` plans for the top 5 hot queries touching modified tables.
Attach query plans to the PR description for DBA review.
#### Step 5: Rollback Procedure
Test `migrate down 1` on staging before merging to main.
Confirm down-migration leaves application binaries from the previous release fully functional.
Document any irreversible data transformations explicitly in the PR body.
Notify `#ops-database` 24 hours before running any destructive cleanup migration.

## Release & Deployment Runbook
### Release Preparation
#### Step 1: Version Tagging
Freeze `main` 2 hours before the scheduled release window.
Verify all CI checks on the release commit are green, including security scans and E2E suites.
Generate release notes from conventional commits since the last tag.
Verify database migrations in the release have already passed staging dry-run.
Confirm feature flags for incomplete epics default to `false` in `infra/helm/values-prod.yaml`.
Create annotated git tag `vX.Y.Z` and push to origin.
#### Step 2: Canary Deployment
Deploy release artifact to `canary` namespace at 5% traffic weight.
Watch 5xx rate, p95 latency, and Kafka consumer lag for 15 minutes.
Verify structured logs contain zero panic stack traces or unhandled error spikes.
Inspect Redis hit ratio and connection pool saturation metrics.
Confirm loyalty point accrual ledger balances reconcile cleanly on synthetic smoke accounts.
#### Step 3: Progressive Traffic Shift
Increase production traffic weight from 5% to 25% and hold for 10 minutes.
Increase production traffic weight from 25% to 50% and hold for 10 minutes.
Increase production traffic weight from 50% to 100% after verifying zero alertmanager pages.
Archive release verification metrics in the Jira release ticket.
#### Step 4: Post-Release Verification
Run read-only production synthetic checks against `/healthz`, `/v1/points/balance`, and `/v1/redemptions`.
Verify scheduled cron workers triggered cleanly on the new image digest.
Check error tracking dashboard for any newly introduced fingerprints during the first hour.
Update status page and announce release completion in `#release-announcements`.
#### Step 5: Emergency Rollback
Trigger `helm rollback loyalty-api` immediately if 5xx exceeds 0.5% for 3 consecutive minutes.
Revert traffic split back to previous stable revision via ingress annotation.
Keep database schema forward-compatible so application rollback never requires emergency down-migration.
Open an incident channel `#inc-YYYYMMDD` and assign Incident Commander and Scribe roles.
Capture heap and goroutine pprof dumps before terminating unhealthy pods.
Preserve pod logs in cold storage before scaling down failed ReplicaSets.

## Incident Response Checklist
### Severity Classification
#### SEV-1 Definition
Customer-facing outage affecting point accrual, redemption, or authentication for > 5% of users.
Response SLA is 5 minutes; page on-call primary and engineering manager immediately.
#### SEV-2 Definition
Degraded latency (> 2s p95) or partial worker backlog with no data loss.
Response SLA is 15 minutes; update stakeholders every 30 minutes until resolved.
#### SEV-3 Definition
Non-critical admin reporting delay or isolated UI bug with known workaround.
Track in Jira and resolve during normal business hours.

## Detailed Domain Notes (Historical Context)
### Legacy Point Tiers (2022–2024)
Bronze tier previously required 1,000 points and expired every quarter.
Silver tier previously required 5,000 points and granted 1.2x multiplier on domestic transfers.
Gold tier previously required 20,000 points and granted 1.5x multiplier plus waived fees.
Platinum tier previously required 50,000 points and granted 2.0x multiplier plus concierge support.
In Q1 2025 the tier calculation engine moved to rolling 12-month equity-weighted scoring.
Historical snapshots remain archived in `tier_snapshots_legacy` for regulatory audit only.
Do not confuse `legacy_tier_code` with `current_tier_id` when writing reporting queries.
### Partner Settlement Windows
Partner A settles daily at 02:00 ICT via SFTP batch drop in CSV format.
Partner B settles weekly on Mondays at 06:00 ICT via webhook callback with HMAC-SHA256 signature.
Partner C settles monthly on the 1st business day via REST polling job.
Each partner has distinct retry backoff schedules documented in the finance wiki.
Verify settlement currency rounding matches ISO-4217 minor units for VND (0 decimals) and USD (2 decimals).
Reconciliation discrepancies above 1,000 VND trigger an automated Slack alert to `#finance-ops`.
### Frontend State Notes
Admin tables paginate server-side with default page size 25 and max page size 100.
Date filters serialize as ISO-8601 UTC strings even though the UI displays `Asia/Ho_Chi_Minh`.
Export buttons stream CSV via signed download URLs valid for 5 minutes.
Sidebar permissions derive dynamically from the JWT `scopes` claim returned on login.
Role changes take effect on the next token refresh rather than immediately mid-session.
### Observability Naming Conventions
Metrics use prefix `loyalty_` followed by subsystem name and unit suffix (`_seconds`, `_total`).
Trace spans include `customer_id_hash` and `request_id` attributes for cross-service correlation.
Structured JSON logs require `service`, `env`, `level`, and `msg` keys on every line.
Alert rules live in `infra/monitoring/alerts/` and require a linked runbook URL.
Dashboards are provisioned as JSON under `infra/monitoring/dashboards/` via GitOps.
### Local Docker Compose Tips
Start Postgres and Redis locally via `docker compose up -d postgres redis`.
Default local Postgres port is mapped to `5433` to avoid colliding with system Postgres on `5432`.
Local Mailpit UI listens on `http://localhost:8025` for inspecting verification emails.
Local MinIO console listens on `http://localhost:9001` for uploaded voucher assets.
Reset local seed data cleanly with `make db-reset` instead of truncating individual tables.
### Additional Padding Notes for Eval Line Threshold
Keep staging seed scripts deterministic so CI runs produce reproducible voucher codes.
Mock external SMS gateways in integration tests using the local wiremock stub container.
Use `httptest.NewServer` for outbound HTTP client tests rather than hitting sandbox endpoints.
Verify webhook signature tests cover both valid signatures and replay-window expiration.
Ensure Kafka consumer tests assert idempotent reprocessing when duplicate events arrive.
Check dead-letter topic routing whenever modifying event deserialization schemas.
Pin Go toolchain version in `go.mod` and CI workflow files simultaneously.
Pin Node and pnpm versions via `packageManager` field in root `package.json`.
Regenerate OpenAPI TypeScript types immediately after changing Go DTO struct tags.
Keep error codes stable across minor releases because mobile clients branch on string codes.
Document breaking API changes in `CHANGELOG.md` under the `Breaking` heading.
Verify pagination cursor encoding remains opaque base64url JSON.
Check idempotency key TTL stays at 24 hours across both Redis and PostgreSQL fallback.
Verify rate limiter thresholds in staging before adjusting production burst limits.
Keep health check handlers dependency-free for `/livez` and DB-aware for `/readyz`.
Run `go test -race ./...` on every PR touching concurrency primitives or worker pools.
Verify graceful shutdown drains in-flight HTTP requests within the 30-second pod termination grace period.
Ensure background cron locks use Redis SETNX with jittered renewal to prevent split-brain runs.
Keep SQL queries parameterized without string concatenation to eliminate SQL injection vectors.
Verify file upload endpoints enforce magic-byte MIME validation and 5MB size caps.
Check CORS allowlist matches environment-specific origins in `infra/helm/values-*.yaml`.
Confirm JWT signing key rotation supports dual active `kid` values for zero-downtime rollover.
Verify audit log writes execute inside the same database transaction as balance mutations.
Check point redemption rollback restores reserved points atomically on partner timeout.
Ensure ledger balance queries read from primary DB during active redemption checkout.
Verify CSV report exports escape formula-injection prefixes (`=`, `+`, `-`, `@`).
Check timezone conversion tests cover daylight-saving edge cases for non-ICT partners.
Confirm retry workers classify 4xx partner errors as non-retryable terminal failures.
Verify Prometheus histogram buckets align with SLO latency targets (50ms, 200ms, 500ms, 2s).
Keep container images distroless and non-root in production Dockerfiles.
Verify Helm chart template rendering with `helm template` before merging infra changes.
Check Terraform plan output contains zero unintended stateful resource replacements.
Confirm secret rotation runbook updates ExternalSecrets manifests without downtime.
Verify load test baselines stay under 150ms p95 at 500 RPS before major campaigns.
Confirm backup restoration drills execute monthly on an isolated sandbox account.
Verify Redis key prefixes include service namespace to prevent cross-app collisions.
Keep gRPC deadline propagation intact across all downstream service calls.
Check circuit breaker open-state fallback returns cached read-only tier data gracefully.
Verify feature flag cleanup tickets are created within 30 days of 100% rollout.
Confirm synthetic monitor credentials rotate every 90 days via vault automation.
Verify S3 lifecycle policies expire temporary export files after 7 days automatically.
Check database connection pool `MaxOpenConns` stays below 70% of RDS instance limit.
Confirm queue consumer prefetch counts prevent memory spikes during burst backfills.
Verify outbox relay polls at 250ms intervals with exponential backoff on broker outage.
Check schema registry compatibility mode stays `BACKWARD_TRANSITIVE` for all Kafka topics.
Confirm integration test cleanup drops temporary schemas cleanly after test completion.
Verify end-to-end Playwright tests run headless with trace-on-first-retry enabled.
Check bundle analyzer budget stays under 250KB gzipped for initial admin dashboard load.
Confirm SSR pages never import browser-only globals outside `useEffect` hooks.
Verify dark-mode CSS tokens inherit from semantic variables rather than hardcoded hex values.
Check table empty states render actionable recovery buttons for operators.
Confirm modal confirmation dialogs require explicit reason input for manual point adjustments.
Verify API error toasts display backend trace IDs for faster support triage.
Check form submission buttons disable immediately during pending mutations to prevent double-submit.
Confirm RBAC route guards mirror backend permission scopes on every admin page.
Verify accessibility focus traps work properly in all nested drawer components.
Check keyboard shortcuts do not conflict with browser native navigation keys.
Confirm localization keys resolve cleanly for both `vi` and `en` locales without fallback gaps.
Verify number formatting uses `vi-VN` locale rules for VND amounts across all reports.
Check chart tooltips format timestamps in `Asia/Ho_Chi_Minh` explicitly.
Confirm PDF voucher exports embed UTF-8 fonts supporting Vietnamese diacritics.
Verify staging smoke tests pass before promoting Docker digests to production.
Check dependency license scanner rejects AGPL packages in CI automatically.
Confirm container vulnerability scanner fails builds on critical unpatched CVEs.
Verify git pre-commit hooks run secret detection before pushing commits.
Check Dependabot PRs group minor patches weekly to reduce CI noise.
Confirm code owners review all changes touching `auth/`, `ledger/`, and `migrations/`.
Verify incident post-mortems produce at least one automated regression test or alert.
