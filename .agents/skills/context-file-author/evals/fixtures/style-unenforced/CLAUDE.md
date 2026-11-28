# Billing API Agent Instructions

## Commands
- Test: `npm test`
- Lint: `npm run lint`

## Code Style
- No trailing commas after the last argument or object key.

## Hard Boundaries
- Write compensating rows instead of updating `billing_ledger` because the ledger is append-only.
