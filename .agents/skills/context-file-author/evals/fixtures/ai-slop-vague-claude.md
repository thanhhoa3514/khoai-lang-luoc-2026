# Payments Service Agent Instructions

## Commands
- Build: `go build ./...`
- Test: `go test ./...`
- Lint: `golangci-lint run`

## Architecture & Conventions
- Keep modules loosely coupled and respect clear boundaries between domain and infrastructure layers.
- Be mindful of timezone edge cases when performing settlement date calculations.
- Ensure database queries remain efficient and avoid unnecessary latency during peak checkout traffic.
- Maintain backward compatibility across service contracts whenever evolving request payloads.
- Validate all incoming payloads carefully at service boundaries before persisting state.
- Ensure sensitive customer data is handled securely and never exposed improperly.
- Keep background workers resilient with sensible retry behavior on transient upstream failures.
- Keep tests deterministic so continuous integration remains reliable across environments.
