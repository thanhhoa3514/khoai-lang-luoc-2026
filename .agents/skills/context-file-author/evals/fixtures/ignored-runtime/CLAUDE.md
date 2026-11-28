# Runner Service

Codex reads AGENTS.md; this file is canonical.

## Commands

```bash
npm test
```

## Rules

- Never commit secrets from `.env`; copy `.env.example` instead.
- Read failures in `out/results.csv` after each run because the console only shows totals.
