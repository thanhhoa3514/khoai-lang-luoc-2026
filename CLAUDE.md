# Good Neighbors — Claude (game design)

## Commands
- Dev stack: `make -C deploy up` · `make -C deploy ps` · `make -C deploy psql`
- Backend check: `make -C backend check` (needs Docker)
- Audit context files after editing: `python3 .agents/skills/context-file-author/scripts/audit_context_file.py CLAUDE.md --strict --min-score 85`

## Security guardrails
- Write game design docs in `design/NN-*.md` instead of editing `backend/`, because Gemini owns backend code. Edit `backend/` only when the user asks directly.
- Verify against `backend/migrations/` before claiming "no schema change", because `db/schema.sql` is reference-only and may drift.
- Reference `deploy/.env*` by name only instead of reading, printing, or committing it, because it holds DB/Redis passwords.
- Ask the user before deviating from `PRD — Good Neighbors (tên tạm).md`, because it is the product source of truth.

## Design invariants
- L1–60 must be solvable with zero items; `skip_level` starts at L61.
- Interstitials: only after L10, max 1 per 2 levels, ≥ 90s apart, never in Daily.
- Judge every L1–10 change against Gate A: D1 ≥ 38% and ≥ 70% of installs finish L1–10 (thresholds in `design/01-level-roadmap.md` §8).
- Use the 4 `item_type`s in `db/db-design.md` §9 instead of adding currency, lives, or energy (PRD forbids all three).
- Level gifts use ledger `reason = 'reward'` + `level_ref`; `signup_gift` is only for account creation.

## Doc conventions
- Write docs and chat in Vietnamese; keep rule IDs, `item_type`s and config keys in English.
- Put tunable numbers in remote config with an explicit key (e.g. `levels.curve`) and mark unvalidated numbers as hypotheses with the metric that tests them.
- End every `design/NN-*.md` with `## Câu hỏi cần bạn chốt` and `## Backend cần làm`.
- Update older docs (e.g. `design/01-level-roadmap.md` §2, `db/db-design.md` §9) in the same turn when a new doc contradicts them, because Gemini reads them as truth.

## Gotchas
- `gamer/` is not a git repo: copy a file to the scratchpad before a large edit.
