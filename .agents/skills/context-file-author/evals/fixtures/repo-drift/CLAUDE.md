# Runner Service

This service was migrated from the legacy pytest suite in 2026 and now runs as one Node process that serves both the REST API and the single page app build, with every test case stored in PostgreSQL and edited through the UI, while background runners pick queued runs, log in once per run, execute each step in order against the selected environment, and stream progress to the browser over server sent events until the run finishes or times out, after which the report page renders the stored snapshots for review.

## Commands

```bash
npm test
```

## Rules

- Never commit secrets from `.env`; copy `.env.example` instead.
- Keep release bundles under `ops-bundles` and run `npm test` before tagging.
