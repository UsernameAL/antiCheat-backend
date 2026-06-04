# DraftTrace Backend

DraftTrace is a writing-process evidence backend for assignments, drafts, trusted session capture, review reports, exports, notifications, and audit oversight.

This project follows:

- `docs/backend-prd.md` for product scope
- `docs/api-contract.md` for `/api/v1` HTTP and realtime contracts
- `docs/production-principles.md` for execution discipline

## Confirmed Stack

- Go + Gin HTTP API
- PostgreSQL with sqlc query generation
- Redis for live session fanout, queues, and transient coordination
- Docker Compose for local Postgres and Redis
- Go module target: 1.23+

## Local Setup

1. Copy `.env.example` to `.env`.
2. Start dependencies:

```powershell
docker compose up -d postgres redis
```

3. Run migrations with your preferred Postgres migration tool. The `Makefile` target assumes `goose`:

```powershell
$env:DATABASE_URL="postgres://drafttrace:drafttrace@localhost:5432/drafttrace?sslmode=disable"
goose -dir migrations postgres $env:DATABASE_URL up
```

4. Generate sqlc code:

```powershell
sqlc generate
```

5. Run the API:

```powershell
go run ./cmd/api
```

## Current Implementation Defaults

- Auth supports the email/password and passwordless API shapes first; SSO is represented in the schema for later providers.
- Realtime uses WebSocket endpoints with Redis pub/sub as the production direction.
- Rich text content is stored as `prosemirror_json`.
- Upload sessions return backend-hosted PUT URLs for local MVP storage while preserving the direct-upload API shape.
- Report generation starts with deterministic rule-based analysis and provenance-tagged sections; no automated misconduct verdict is emitted.
- Default retention is 365 days.

## Validation

Expected checks after Go/sqlc/migration tools are installed:

```powershell
sqlc generate
go test ./...
docker compose build api
```
