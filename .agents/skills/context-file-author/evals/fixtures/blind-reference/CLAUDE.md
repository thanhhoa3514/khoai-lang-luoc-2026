# Billing API Agent Instructions

## Commands
- Test: `npm run test`
- Build: `npm run build`

## Hard Boundaries
- Edit `src/schema.ts` and regenerate instead of editing `src/generated.ts` because CI overwrites it.
- Never log tokens; redact through `src/redact.ts`.
