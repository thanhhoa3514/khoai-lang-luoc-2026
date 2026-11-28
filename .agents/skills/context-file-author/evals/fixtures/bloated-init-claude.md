# CLAUDE.md

Welcome to the Acme Billing Platform! This repository is a modern full-stack web application built with TypeScript, React, Node.js, and PostgreSQL to manage customer subscriptions, invoices, and usage metering.

## Tech Stack
- Frontend: React 19, Vite, Tailwind CSS, Zustand
- Backend: Node.js 22, Fastify, Drizzle ORM, PostgreSQL 16
- Testing: Vitest, Playwright
- CI/CD: GitHub Actions, Docker

## Directory Structure
```text
acme-billing/
├── apps/
│   ├── api/
│   │   ├── src/
│   │   │   ├── routes/
│   │   │   ├── services/
│   │   │   └── db/
│   │   └── test/
│   └── web/
│       ├── src/
│       │   ├── components/
│       │   └── pages/
│       └── e2e/
├── packages/
│   ├── proto/
│   └── shared/
└── scripts/
```

## General Coding Guidelines
- Always write clean, readable, maintainable code.
- Follow SOLID principles and DRY principles across all modules.
- Use meaningful variable names and keep functions small and focused.
- Add proper error handling in every async function.
- Write comprehensive unit tests for all new features.
- Document all public functions with JSDoc comments.

## Formatting & Style Rules
- Use 2 spaces for indentation in all TypeScript and JSON files.
- Always use single quotes for strings.
- Always use semicolons at the end of statements.
- Include trailing commas in multi-line objects and arrays.
- Limit line length to 100 characters per line.
- Sort imports alphabetically with external packages first.
- Use camelCase for variables and PascalCase for components.

## Workflows & Conditional Rules
- If you modify any `.proto` file under `packages/proto/`, make sure to run `pnpm proto:gen` and never hand-edit `packages/proto/gen/`.
- If you add a new database table, make sure to generate a Drizzle migration rather than editing old migration files.
- When modifying billing invoice date math, remember the legacy settlement cutover uses `Asia/Ho_Chi_Minh` (`UTC+7`) rather than UTC.
- If you change API routes, update the OpenAPI schema with `pnpm openapi:gen`.
- When editing integration tests, set `BILLING_TEST_SEED=fixed` or snapshot assertions fail on invoice numbers.

## Development Commands
- Install dependencies: `npm install`
- Run dev server: `pnpm dev`
- Run unit tests: `npm run test`
- Run linting: `pnpm lint`
- Build production bundle: `yarn build`
