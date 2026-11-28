# Minimal Context File Template (`CLAUDE.md` / `AGENTS.md`)

Target: **25–100 lines** (hard cap: **150 lines**).
**No Template-Filling Rule:** Omit any section below that has no verified, repo-specific facts. A 20-line factual file outperforms a 90-line padded file.

```markdown
# <Project Name> Agent Instructions

## Commands
- Build: `<exact build command>`
- Test (single package/file): `<exact fast targeted test command>`
- Test (full): `<exact full test command>`
- Lint & Typecheck: `<exact lint + typecheck command>`
- Codegen: `<exact codegen command, if applicable>`

## Hard Boundaries & Security Guardrails
- Edit `<source-schema>` and run `<codegen command>` instead of editing `<path/to/generated/>`, because CI overwrites manual edits.
- Add a new timestamped migration under `<migrations/>` instead of changing a committed one, because applied migrations are not re-run.
- Wrap domain errors via `<ErrorHelper>` instead of returning raw SQL errors, and redact PII and access tokens from logs.
- Run `<targeted test command>` before finishing every code change.

## Repo-Specific Gotchas
- Use `<specific library/helper>` instead of `<tempting standard alternative>` because `<concrete production reason>`.
- Keep `<Module A>` decoupled from `<Module B>`; cross-module communication goes through `<Interface/Event>`.
- Set `<ENV_VAR=value>` when running integration tests locally because `<concrete failure consequence>`.

## Task Runbooks (Read Only When Relevant)
- Database migrations & backfills: `docs/runbooks/migrations.md`
- Release & deployment checklist: `docs/runbooks/release.md`
```

---

## Human Scar-Tissue Notes vs. AI-Slop Rewrites

Every rule bullet should name a **real repo artifact** (path, command, symbol, env var, or numeric bound) and, when non-obvious, **why violating it hurts**. Phrase it as *"Do Y instead of X because Z"* rather than a bare *"Never X"*.

| Ungrounded AI-Slop (Delete or Rewrite) | Grounded Human Engineer Note (Keep) |
| :--- | :--- |
| *Be mindful of timezone edge cases in date calculations.* | *Set `TZ=UTC` when running `go test ./internal/scoring/...` because `TestDailyExpiry` flakes after 17:00 ICT.* |
| *Keep modules loosely coupled and respect clean architecture.* | *Keep `internal/scoring` decoupled from `internal/redemption`; share read types only through `internal/domain`.* |
| *Ensure database queries are performant and handle errors cleanly.* | *Read checkout balances from the primary DB (`db.Primary()`) instead of replicas because replication lag causes double-redemptions.* |
| *Always keep API contracts synchronized between backend and frontend.* | *Run `make openapi` after every handler change because `web/src/api/generated.ts` is generated from `api/openapi.yaml`.* |
| *Follow strict security practices when handling user data.* | *Redact `Authorization`, `Cookie`, and `customer_tax_id` via `httpx.SafeFields` before logging any request.* |
