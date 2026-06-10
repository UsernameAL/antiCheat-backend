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
2. Update the container service hostnames in `.env`:

```env
DATABASE_URL=postgres://drafttrace:drafttrace@postgres:5432/drafttrace?sslmode=disable
REDIS_ADDR=redis:6379
```

3. Pull and start dependencies:

```powershell
docker compose pull
docker compose up -d postgres redis
```

4. Apply the migration `Up` section:

```bash
sed '/-- +goose Down/,$d' migrations/0001_init.sql |
  docker compose exec -T postgres psql -v ON_ERROR_STOP=1 -U drafttrace -d drafttrace
```

Do not pipe the complete migration file directly into `psql`; it also contains the Goose `Down` section that removes the tables.

5. Seed development accounts if needed:

```bash
docker compose exec -T postgres psql -v ON_ERROR_STOP=1 -U drafttrace -d drafttrace < scripts/seed_dev.sql
```

6. Start the published backend image:

```bash
docker compose up -d api
curl http://127.0.0.1:8080/healthz
```

The `api` service pulls `h3ll0thre/anticheat-backend:latest` from Docker Hub. Use `docker compose pull api` before restarting when a new image is published.

## Source Development

Generate sqlc code and run the API directly:

```powershell
sqlc generate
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
docker build -t drafttrace-backend .
```
