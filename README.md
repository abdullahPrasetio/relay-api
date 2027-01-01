# relay-api

[![CI](https://github.com/abdullahPrasetio/relay-api/actions/workflows/ci.yml/badge.svg)](https://github.com/abdullahPrasetio/relay-api/actions/workflows/ci.yml)

Backend for Relay, an API client with offline-first team collaboration. It owns
accounts and device sessions, team workspaces with role-based access, and
conflict-aware delta sync for collections, folders, requests, environments and
globals, per-request comments, scheduled monitors with webhook alerts, and
end-to-end encrypted workspace secrets.

## Stack

- **Go 1.25**, [Fiber v2](https://gofiber.io) HTTP server
- **PostgreSQL** via GORM, with embedded versioned SQL migrations
  ([golang-migrate](https://github.com/golang-migrate/migrate))
- **Auth**: HS256 access JWTs plus rotating opaque refresh tokens (per-device
  sessions); passwords hashed with bcrypt. Revoking a device or signing out ends
  its access tokens and open streams within about 10 seconds, and reusing any
  superseded refresh token revokes that session
- **Observability**: zerolog structured logs, Prometheus metrics, optional
  OpenTelemetry or Elastic APM
- Docker Compose for local Postgres

## Quick start

```bash
cp .env.example .env
# Edit .env: point DB_* at Postgres and add JWT_SECRET (at least 32 bytes).

make docker-up   # local Postgres 16 (skip if you already have one)
make migrate     # apply migrations/*.sql
make run         # http://localhost:8080
```

Generate a signing secret with `openssl rand -base64 48`.

```bash
curl http://localhost:8080/health
```

`GET /health` returns `200` while the database is reachable and `503` with
`"status": "degraded"` otherwise.

## Required environment

Configuration is environment-first (a `.env` file is loaded when present).
See `.env.example` for the common defaults; add `JWT_SECRET` yourself.

| Variable | Required | Notes |
|---|---|---|
| `DB_DRIVER` | yes | `postgres` (default) or `mysql` |
| `DB_HOST`, `DB_PORT`, `DB_NAME`, `DB_USER` | yes | Database connection |
| `DB_PASSWORD` | yes | May be empty when the server uses trust auth |
| `DB_SSL_MODE` | production | `disable` locally, `require` in production |
| `JWT_SECRET` | yes | At least 32 bytes; token signing fails below that |
| `APP_ENV`, `APP_PORT` | no | Default `development`, `8080`; `/metrics` is 404 in `production` |
| `JWT_ACCESS_TTL`, `JWT_REFRESH_TTL`, `JWT_REFRESH_GRACE` | no | Defaults `15m`, `720h`, `10m`. The refresh TTL restarts on every refresh, so only a device unused for that long has to sign in again. During the grace window the previous refresh token still returns the current one with a new access token, so a lost response does not sign anyone out; a longer window also delays stolen-token detection |
| `REGISTRATION_MODE` | no | Default `invite`: creating an account needs a workspace invite. `open` lets anyone register |
| `RATE_LIMIT_PER_MINUTE` | no | Default `100`; counted per signed-in user, otherwise per client IP. `/auth/refresh` has its own count per client IP |
| `RATE_LIMIT_AUTH_PER_MINUTE` | no | Default `10`; login and registration attempts per client IP |
| `TRUSTED_PROXIES` | behind a proxy | Comma-separated IPs/CIDRs of your reverse proxy. Without it every visitor shares the proxy's IP quota, and `X-Forwarded-*` is ignored |
| `REDIS_URL` | optional | Parsed by config; no Redis-backed feature is wired yet |
| `OBSERVABILITY_PROVIDER` | optional | `none` (default in `.env.example`), `otel`, `elastic_apm` |
| `LOG_LEVEL`, `LOG_DIR` | no | Structured logging controls |
| `LOG_HTTP_BODIES` | no | Default `false`. `true` writes request/response bodies to `api.log`; `/auth/*` and invite bodies are never logged and credential fields are masked |

`DB_AUTO_MIGRATE` exists for local development only; it is rejected when
`APP_ENV=production`. Use `cmd/migrate` for every real schema change.

## API overview

All product routes are under `/api/v1`; workspace and account routes require
the `Authorization: Bearer` header carrying the access token from login or
refresh.

| Area | Endpoints | Access |
|---|---|---|
| Health | `GET /health` | Public |
| Auth | `POST /api/v1/auth/register`, `/login`, `/refresh`, `/logout` | Public |
| Account | `GET /api/v1/auth/me`, `GET /api/v1/auth/devices`, `DELETE /api/v1/auth/devices/:id` | Bearer |
| Workspaces | `GET /api/v1/workspaces`, `POST /api/v1/workspaces`, `GET /api/v1/workspaces/:id`, `PATCH /api/v1/workspaces/:id`, `DELETE /api/v1/workspaces/:id` | Bearer; rename needs admin+, delete needs owner |
| Members | `GET /api/v1/workspaces/:id/members`, `POST /api/v1/workspaces/:id/members`, `PATCH /api/v1/workspaces/:id/members/:userId`, `DELETE /api/v1/workspaces/:id/members/:userId` | Bearer; members list, owner/admin manage |
| Changes | `GET /api/v1/workspaces/:id/changes?since=0&limit=500`, `POST /api/v1/workspaces/:id/changes` | Bearer; viewer+ pull, editor+ push |
| Comments | `GET /api/v1/workspaces/:id/comments?entityId=<id>&before=&limit=`, `POST /api/v1/workspaces/:id/comments`, `PATCH /api/v1/comments/:id`, `DELETE /api/v1/comments/:id` | Bearer; viewer+ read, any member posts, author/admin+ edit |
| Mentions | `GET /api/v1/workspaces/:id/mentions?before=&limit=` | Bearer; viewer+; comments mentioning the caller |
| Mocks | `GET`/`POST /api/v1/workspaces/:id/mocks`, `PATCH`/`DELETE /api/v1/mocks/:mockId`, `GET /api/v1/workspaces/:id/mock-logs?limit=` | Bearer; viewer+ read, editor+ write |
| Mock scenarios | `GET`/`POST /api/v1/mocks/:mockId/scenarios`, `PATCH`/`DELETE /api/v1/scenarios/:scenarioId` | Bearer; viewer+ read, editor+ write |
| Mocks from saved requests | `POST /api/v1/workspaces/:id/mocks/from-request/:requestId`, `POST /api/v1/workspaces/:id/mocks/from-collection/:collectionId` | Bearer; editor+ |
| Mock serving | `ANY /mock/:workspaceId/<path>` | Public (no bearer; 600 req/min per IP) |
| Metrics | `GET /metrics` | Public outside production |

Comment payloads accept `mentions: [userId]`; every id must be a current
workspace member (otherwise `422`) and duplicates are collapsed. Comment
responses carry `authorName` and `mentions: [{userId, name}]`, the mentions
feed returns `{comments, nextBefore}` newest-first, and the member listing
includes each member's `name` and `email`.

Workspace IDs are opaque `ws_…` strings. Roles are `owner`, `admin`, `editor`
and `viewer`; a workspace the caller cannot see is reported as `404`, not
`403`, so membership does not leak.

### Registration

`POST /api/v1/auth/register` takes `name`, `email`, `password` and, unless
`REGISTRATION_MODE=open`, an `inviteToken` from
`POST /api/v1/workspaces/:id/invites`. Registering consumes the invite and adds
the new account to its workspace, so do not call `/invites/:token/accept`
afterwards. A missing, unknown, expired or used token answers `403`.

A fresh server has no workspace to invite from: start it once with
`REGISTRATION_MODE=open`, create the first account, then remove the setting.

### Mock server

Mock endpoints are defined once on the server and served to *any* HTTP client,
so another machine can call a stub while the desktop app is closed.

```json
POST /api/v1/workspaces/ws_123/mocks
{
  "name": "List orders",
  "method": "GET",
  "path": "/orders/{id}",
  "statusCode": 200,
  "responseHeaders": {"X-Source": "relay"},
  "responseBody": "{\"id\":42,\"status\":\"paid\"}",
  "delayMs": 0,
  "enabled": true
}
```

```bash
curl http://relay.example.com:8080/mock/ws_123/orders/42
```

- The public URL is `<scheme>://<host>/mock/<workspaceId>` + the mock `path`;
  `GET` list responses return that base as `mockBaseUrl` plus a ready `url` per
  endpoint.
- Matching is per method and path. A literal path wins; `{name}` segments match
  exactly one non-empty segment, so `/orders/{id}` answers `/orders/42` but not
  `/orders` or `/orders/42/items`.
- One mock per method+path per workspace (unique index); a second one is `409`.
- `delayMs` (0-10000) is applied before the response, and every matched hit is
  appended to `mock_request_logs` with status and latency; read them with
  `GET /api/v1/workspaces/:id/mock-logs`.
- A miss answers `404` with `{"code":"MOCK_NOT_FOUND", ...}` and does not log.
- `HEAD` is answered by the `GET` mock of the same path. `Content-Type` defaults
  to `application/json`; framing headers (`Content-Length`, `Transfer-Encoding`,
  `Connection`, ...) cannot be set per mock.
- The public route is exempt from the global 100 req/min limiter and has its own
  600 req/min per IP limit. It requires no bearer token — treat the workspace id
  as the capability, exactly like an invite token.

#### Scenarios

A scenario overrides its endpoint's status, headers and body when its
conditions match; `delayMs` stays on the endpoint.

```json
POST /api/v1/mocks/<mockId>/scenarios
{
  "name": "already paid",
  "statusCode": 409,
  "conditions": [
    {"source": "query",  "key": "state",   "operator": "equals", "value": "paid"},
    {"source": "header", "key": "X-Tenant", "operator": "exists"},
    {"source": "body",   "key": "items.0.qty", "operator": "gt", "value": "10"}
  ]
}
```

- `evaluationMode` on the endpoint is `auto` (default) or `manual`. In `auto`,
  the first scenario whose conditions all hold answers; otherwise the scenario
  flagged `isDefault`, otherwise the endpoint itself. `manual` pins
  `activeScenarioId` regardless of conditions:
  `PATCH /api/v1/mocks/:mockId {"evaluationMode":"manual","activeScenarioId":"<id>"}`
  (`"activeScenarioId": null` clears the pin). A scenario-less endpoint keeps
  answering with its own response.
- Conditions are AND-ed. Sources are `query`, `header` (case-insensitive) and
  `body` (JSON, dotted path such as `items.0.qty`). Operators: `equals`,
  `not_equals`, `contains`, `not_contains`, `exists`, `not_exists`, `regex`,
  `gt`, `lt` (`gt`/`lt` compare numerically when both sides parse as numbers).
  A scenario with no conditions never auto-matches.
- Bodies and headers support request placeholders: `{{request.query.name}}`,
  `{{request.header.x-token}}`, `{{request.body.items.0.id}}`,
  `{{request.method}}`, `{{request.path}}`. Missing values render as an empty
  string. A response that renders past 2 MiB is replaced by `413` with
  `{"code":"MOCK_RESPONSE_TOO_LARGE", ...}`.
- Responses carry `X-Relay-Mock-Scenario: <name>` when a scenario answered.
- `mock_request_logs` grows until `go run ./cmd/prune` runs; the server never
  prunes on its own, so schedule it. Each run deletes hits older than 30 days;
  adjust with `-mock-logs-days <days>` (`-1` disables pruning).

#### Creating mocks from saved requests

```json
POST /api/v1/workspaces/ws_123/mocks/from-request/req_1
{}
```

The mock inherits the request's `method` and the path of its `url` (scheme,
host and query are dropped; `{{id}}` becomes `{id}`), so one request produces
`GET /orders/{id}` rather than a timestamped URL. Any field in the body —
`name`, `method`, `path`, `statusCode`, `responseHeaders`, `responseBody`,
`delayMs`, `delayMaxMs`, `errorRate`, `errorStatusCode` — overrides the parsed
value, which is how a client handles payloads this server does not understand.

`POST /api/v1/workspaces/:id/mocks/from-collection/:collectionId` runs the same
conversion for every request under a collection (folders included) and answers
`{created, skipped}`. A request whose method+path already has a mock, or whose
payload has no URL, is reported in `skipped` with a reason instead of failing
the batch — so the call is safe to repeat.

#### Fault injection and file responses

```json
PATCH /api/v1/mocks/<mockId>
{"delayMs": 50, "delayMaxMs": 400, "errorRate": 20, "errorStatusCode": 503}
```

- `delayMaxMs` (>= `delayMs`, or `0` for off) turns the delay into a uniform
  random range, so a caller's timeout handling actually gets exercised. Raising
  `delayMs` alone above the stored `delayMaxMs` is a `422`; send both.
- `errorRate` (0-100) answers that share of requests with `errorStatusCode`
  (400-599, default 500), body `{"error":"Simulated error","injected":true}`
  and header `X-Relay-Mock-Error: true`. File responses are replaced too.
- A scenario can return binary data instead of text:

  ```json
  POST /api/v1/mocks/<mockId>/scenarios
  {"name": "invoice", "responseType": "file",
   "fileName": "invoice.pdf", "fileBase64": "JVBERi0xLjQK..."}
  ```

  The body is decoded (2 MiB cap), `Content-Type` is guessed from the file
  extension (falling back to `application/octet-stream` unless the mock sets
  one) and the response carries `Content-Disposition: inline; filename="..."`.
  `fileName` must be a plain name — no path separators.

### Delta sync

Push a batch of at most 200 operations. `opId` makes retries idempotent: the
stored result is returned without appending a second change. `baseRev` is an
optimistic concurrency check (`0` means create); stale writes come back with
`"conflict": true` and the server's current `rev`/payload.

```json
{
  "changes": [
    {
      "opId": "op-1",
      "id": "req_1",
      "kind": "request",
      "baseRev": 0,
      "payload": {"name": "List users", "method": "GET"}
    }
  ]
}
```

```json
{"results":[{"opId":"op-1","applied":true}],"serverSeq":42}
```

Pull with the last applied cursor. The response contains `changes`, `nextSeq`
and `hasMore`; `limit` defaults to 500 and is capped at 1000. Entity kinds are
`collection`, `folder`, `request`, `environment` and `globals`. The pull log is
append-only and is never pruned; only the `entity_ops` idempotency log has a
retention window (`cmd/prune`, 90 days by default).

## Testing

```bash
go test ./...            # unit tests
go test -race ./...      # unit tests with the race detector
go vet ./...
```

Integration tests need a disposable PostgreSQL database. They drop and
recreate the `public` schema, so never point them at real data.

```bash
export TEST_DATABASE_URL="postgres://${DB_USER}:${DB_PASSWORD}@${DB_HOST}:${DB_PORT}/relay_test?sslmode=${DB_SSL_MODE:-disable}"
export MIGRATE_TEST_DSN="$TEST_DATABASE_URL"   # optional: migration test skips without it
go test -p 1 -count=1 -tags=integration ./...
```

`-p 1` is required because the integration packages reset the same schema and
would race under Go's default package parallelism.

CI (`.github/workflows/ci.yml`) runs `go build`, `go vet` and `go test -race`,
applies migrations and runs the integration suite against PostgreSQL 16, and
runs gosec plus golangci-lint on every push and pull request.

## Migrations

Migrations are embedded from `migrations/` and applied by a CLI, so the same
migration set runs locally and in a release pipeline.

```bash
make migrate                  # apply all pending
make migrate-down             # revert one step
make migrate-version          # current version + dirty flag
make migrate-force V=<n>      # clear a dirty state at version n
```

Add a change as `migrations/NNNNNN_name.up.sql` and the matching
`.down.sql`. Never edit an applied migration; add a new pair instead. In
production run `go run ./cmd/migrate -dir up` as a deploy step with
`DB_SSL_MODE=require`.

## Project layout

```text
cmd/api                    HTTP entrypoint and dependency wiring
cmd/migrate                embedded-migration CLI (up/down/version/force)
cmd/prune                  retention job for the entity_ops idempotency log
config                     environment-first configuration loading
internal/domain            entities, repository and service interfaces
internal/usecase           auth, users, workspaces and delta-sync logic
internal/repository/db     GORM implementations
internal/delivery/http     Fiber handlers, middleware and routes
internal/integration       PostgreSQL-backed integration tests
migrations                 embedded SQL migration pairs
pkg/auth                   JWT, token sealing, auth middleware
pkg/database               connection setup and pooling
pkg/httpclient             resilient, SSRF-safe outbound HTTP client
pkg/journal                request/response journal and redaction
pkg/logger                 zerolog setup and file sinks
pkg/observability          Prometheus, OpenTelemetry and Elastic APM
pkg/response               response envelope helpers
pkg/validator              request validation wrapper
```
