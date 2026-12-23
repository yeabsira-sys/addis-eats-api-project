# Addis Eats API

## 1. What this is

Addis Eats is a food-delivery REST API for Addis Ababa. It serves a public dish
catalogue, customer orders with a status lifecycle, JWT authentication with
rotating refresh tokens, dish image uploads, order notifications, a live
WebSocket status stream, structured logging, rate limiting, and operational
metrics. The code is a single Go module (`cmd/api` plus `internal/*`) with
in-memory stores behind interfaces so Module 5 can swap in PostgreSQL without
changing handlers.

### Inventory

| Area | What exists | Checked against |
|---|---|---|
| Endpoints | `/v1/health`, `/v1/metrics`, `/swagger/`, `/v1/auth/login`, `/v1/auth/refresh`, `GET/POST /v1/dishes`, `GET /v1/dishes/{id}`, `GET/POST /v1/dishes/{id}/image`, `POST/GET /v1/orders`, `GET/PATCH /v1/orders/{id}`, `POST /v1/stream/ticket`, `GET /v1/orders/{id}/stream` | Swagger (`/swagger/index.html`) and `postman/addis-eats.json` |
| Middleware | Six wrappers in order: `recoverPanic -> requestID -> logRequest -> secureHeaders -> enableCORS -> rateLimit -> mux` | The comment above `routes()` and the actual `chain(...)` call agree |
| Interfaces | `menu.DishReader`, `order.Store`, `user.Store`, `storage.Store`, `notify.Notifier` | Concrete memory/local/SMTP/log implementations; handlers depend on interfaces |
| Background | One bounded worker pool (`internal/jobs`, `WORKERS` × `QUEUE_SIZE`) for order notifications; `/v1/metrics` reports submitted/completed/dropped/panics | `app.pool.Metrics()` in `/v1/metrics`; drained on SIGTERM |
| Security | Nine static checks in `scripts/audit.sh` | Fresh `make audit` run |
| Config | `PORT`, `ENV`, `JWT_SECRET`, `ALLOWED_ORIGINS`, `UPLOAD_DIR`, `MAX_UPLOAD_BYTES`, `SMTP_*`, `AI_*`, `WORKERS`, `QUEUE_SIZE` | `.env.example` and the table below |
| Tests | Go unit tests (policy, order totals/transitions, config, jobs, middleware) and a Go contract suite covering routes, statuses and role matrix | `go test -race ./...` and `make api` |

### Seams left open (triaged on Day 70)

| Seam | Decision | Where recorded |
|---|---|---|
| Courier endpoints designed, never built | **Remove** from scope: courier work is covered by `GET /v1/orders` (scoped collection) and `PATCH /v1/orders/{id}`. No courier-only route is listed in Swagger or Postman. | Known limitations / `docs/design.md` |
| Image resizing deferred | **Document / defer**: uploads are validated and stored; background resizing is deferred to the Module 5 worker/outbox work. | Known limitations |
| Outbox sketched against memory | **Document / defer**: notification idempotency keys live in an in-memory `Deduplicator`; Module 5 replaces this with a real outbox table. | Known limitations |
| Hub is per-process | **Document**: WebSocket fan-out and stream tickets are in-process only; multi-instance delivery is out of scope. | Known limitations |
| Support assistant discussed, not built | **Document**: triage/classification only; no customer-facing assistant, so the API never invents an answer. | Decisions table |
| Courier permission rows in matrix | **Document**: staff/courier actions use the same authenticated order routes with role and ownership checks; no separate courier API. | Security table |

## 2. Running it

Requirements: Go 1.27+ (the module targets Go 1.27; any recent Go toolchain works).
Clone the repo, set one required variable, and run:

```bash
git clone <repo-url> addis-eats-api
cd addis-eats-api
export JWT_SECRET=0123456789abcdef   # required, no default, min 16 chars
go run ./cmd/api
```

The server listens on `:8080` by default. Check it:

```bash
curl -s http://localhost:8080/v1/health
curl -s http://localhost:8080/v1/dishes
```

Open Swagger at <http://localhost:8080/swagger/index.html>.

Other useful commands:

```bash
make verify     # fmt, vet, test, race, api contract, audit
make shutdown   # start, SIGTERM, assert a clean drain
```

Docker build: `docker build -t addis-eats-api .` (pass `JWT_SECRET` at runtime).

Seed accounts (development only):

| Role | Phone | Password |
|---|---|---|
| Customer | `0911223344` | `Customer123!` |
| Courier | `0922334455` | `Courier123!` |
| Restaurant | `0933445566` | `Restaurant123!` |

## 3. Configuration

Copy `.env.example` for reference; the process reads real environment variables
(`export VAR=value`). Required values fail startup loudly, naming the variable.

| Variable | Meaning | Required | Default |
|---|---|---|---|
| `JWT_SECRET` | HS256 signing secret for access tokens (min 16 chars) | **Yes** | none |
| `PORT` | HTTP listen port | No | `8080` |
| `ENV` | `development` (text logs) or other (JSON logs) | No | `development` |
| `ALLOWED_ORIGINS` | Comma-separated CORS allow-list and WebSocket origin patterns | No | `http://localhost:3000` |
| `UPLOAD_DIR` | Root directory for dish images | No | `./uploads` |
| `MAX_UPLOAD_BYTES` | Maximum image upload body size | No | `5242880` (5 MB) |
| `SMTP_HOST` | SMTP server host | No | `localhost` |
| `SMTP_PORT` | SMTP server port | No | `1025` |
| `SMTP_USER` | SMTP username (optional) | No | empty |
| `SMTP_PASS` | SMTP password (optional) | No | empty |
| `SMTP_SENDER` | From address for notifications | No | `no-reply@addiseats.et` |
| `AI_ENABLED` | Feature flag so reviewers can run without a provider key | No | `false` |
| `AI_API_KEY` | Provider key | Only if `AI_ENABLED=true` | none |
| `AI_MODEL` | Model name reserved for the classifier | No | `gpt-4o-mini` |
| `AI_DAILY_CAP_USD` | Daily spend cap reserved for the classifier | No | `5` |
| `WORKERS` | Background worker pool size | No | `8` |
| `QUEUE_SIZE` | Background queue capacity | No | `100` |

If SMTP initialisation fails the API logs a warning and falls back to the
`LogNotifier`, so local runs need no mail server. When `AI_ENABLED=false` no AI
provider is contacted; `AI_ENABLED=true` currently validates the key and records
the flag for the complaint classifier planned in the design document.

## 4. The API

- Interactive docs: **`/swagger/index.html`** (generated OpenAPI 2.0 in `docs/`).
- Machine-readable spec: `/swagger/doc.json`.
- Postman collection: `postman/addis-eats.json` with environment `postman/local.json`.
- Manual smoke file: `requests.http`.

Response contract:

- Success: `{ "data": ... }`; lists add `"meta"` (`page`, `limit`, `total`, `pages`, filters/sort).
- Errors leave through `cmd/api/errors.go`: `{ "error": { "message", "request_id", "fields"? } }`.
- Status codes: `200`/`201` success, `400` malformed, `401` unauthenticated,
  `403` wrong role for route, `404` missing **or not yours**, `422` validation or
  illegal state transition (with `fields`), `429` rate limited (`Retry-After`),
  `500` internal with no detail.

## 5. Architecture

Composition root: `cmd/api/main.go` constructs every dependency once (`config`,
logger, storage, notifier, stores, token service, limiter, hub, tickets, jobs
pool). Handlers are methods on `application`.

```
addis-eats-api/
  cmd/api/          # handlers, middleware, routes, errors, config, composition root
  internal/
    auth/           # HS256 access tokens + single-use refresh rotation
    delivery/       # served areas and delivery fee table
    jobs/           # bounded worker pool for background tasks
    menu/           # dish domain + in-memory store
    notify/         # email templates, SMTP/log notifiers, in-memory deduplicator
    order/          # order domain, pricing, transitions, in-memory store
    storage/        # file storage interface + local disk store
    stream/         # WebSocket hub + single-use ticket store
    upload/         # image sniffing, dimension checks, generated keys
    user/           # users, roles, bcrypt password hashes
    validator/      # field-level validation accumulator and predicates
  docs/             # generated OpenAPI/Swagger
  postman/          # collection + local environment
  scripts/          # audit.sh, shutdown_probe.sh
```

Package rules verified with `go list`:

- `internal/*` never imports `cmd/*`.
- No `internal` package imports `net/http` except `internal/stream`, which needs the WebSocket upgrade. (`internal/menu` uses `image`? no; `internal/upload` imports `net/http` only for `DetectContentType` — see `findings.txt` triage; it is a pure content-sniffing helper today and can move behind a small MIME helper if stricter layering is required.)
- Domain dependencies point inward: `order` depends on `menu` and `delivery`; `menu` depends on nothing.

Read a request from `cmd/api/routes.go`, through the middleware chain, to the
handler, store and back. Every error response goes through `errors.go`; every
JSON success goes through `writeJSON`.

## 6. Decisions

| Day | Decision | Reason |
|---|---|---|
| 52 | Integer santim, never float. | Binary floating point is wrong for money by design. |
| 55 | Envelope with `data` and `meta`; IDs from `crypto/rand`. | Room for metadata; IDs cannot be enumerated. |
| 57 | Versioned `/v1` path, stateless auth, clamped paging (`limit <= 100`). | Breaking changes have somewhere to go; bounded queries. |
| 58 | Collect every validation failure into `fields`; one error door. | A client fixes one form once, not five times; one error shape. |
| 61 | Bearer HS256 access tokens, bcrypt passwords, single-use refresh rotation. | Stateless requests with revocable refresh tokens. |
| 62 | `404` for objects (including not-yours), `403` for routes. | Existence is a disclosure; prevent ID enumeration. |
| 63 | Token bucket per client; degrade, never break. | The realistic failure is our own retry loop; 429 is not 500. |
| 64 | Generated filenames, storage behind an interface, content sniffing, no SVG. | Removes path traversal; S3 is one implementation swap. |
| 65 | At-least-once notification delivery with idempotency key dedup. | Exactly-once does not exist across a network. (In-memory today; real outbox in Module 5.) |
| 66 | Best-effort WebSocket stream, reconcilable with `GET /v1/orders/{id}`. | The socket is an optimisation, not the source of truth. |
| 67 | Complaint/classification triage only; no support assistant. | A misrouted ticket is survivable; a confident lie is not. |
| 68 | Bounded worker pool; drain on SIGTERM in reverse startup order. | A full queue is information; a deploy should lose nothing. |
| 70 | Illegal transitions return `422` with `fields.status`, not `409`/`403`. | Nobody has permission to make an illegal transition; it is a state rule, not a role rule. |

## 7. Security

Day 63 posture, verified by `scripts/audit.sh`:

| Check | Status |
|---|---|
| 1. No hardcoded JWT secret/default | Passing |
| 2. `JWT_SECRET` required at startup (min 16 chars) | Passing |
| 3. Security headers (`nosniff`, `X-Frame-Options: DENY`, `Referrer-Policy`) | Passing |
| 4. CORS explicit allow-list, no wildcard | Passing |
| 5. Global per-client token-bucket rate limit (`429` + `Retry-After`) | Passing |
| 6. Protected routes wrapped with `requireAuth`/`requireRole` | Passing |
| 7. Role allow-list fails closed | Passing |
| 8. Path ID validation + storage traversal guard | Passing |
| 9. Upload content sniffing, MIME allow-list, no SVG, configurable size cap | Passing |

Additional controls: login timing-equalised with a dummy bcrypt compare; login
throttle; `Cache-Control: no-store` on auth/order responses; `CostSantim` and
image keys hidden from JSON; request-ID header echoed and logged; panic recovery
returns a generic 500 with no trace to the client.

Not done (deliberately): per-user quota for AI (no AI call exists yet),
distributed rate limiting, refresh-token reuse detection across family,
content-security-policy header, and malware scanning of uploads.

## 8. Known limitations

- **Single instance:** WebSocket hub, stream tickets, rate limiter, refresh
  token store, notification deduplicator and all domain stores are per-process
  and in memory. Restarting loses data. Multi-instance delivery requires a
  shared store/backplane (Module 5).
- **In-memory outbox:** notifications use an in-memory deduplicator, not a
  transactional outbox. Module 5 makes the outbox a real table in the same
  transaction as the order write.
- **No real database:** memory stores implement the interfaces; Module 5 swaps
  in PostgreSQL with identical method signatures.
- **Image resizing deferred:** uploads are validated (JPEG/PNG/WebP, max
  4000×4000, configurable byte cap) and stored as-is. Thumbnail/resize jobs are
  deferred to the Module 5 worker/outbox work rather than wired here.
- **Dish write endpoints:** only image upload exists today; creating/editing
  dishes and complaint triage are designed in `docs/design.md` for Day 72.
- **Order lifecycle:** the current code has `placed/preparing/dispatched/
  delivered/cancelled`; `docs/design.md` specifies the six-state target
  (`pending/accepted/preparing/on_the_way/delivered/cancelled`) and the
  transition table for Day 72.
- **Notification recipient:** the customer email in order confirmations is a
  placeholder (`customer@example.com`) because users have no email field yet.
- **No support assistant:** triage only; the assistant is explicitly out of
  scope (see decision Day 67).
- **Payment:** TeleBirr is modelled in the domain, never called.
- **Upload MIME helper:** `internal/upload` imports `net/http` for
  `DetectContentType`; acceptable today, flagged in `findings.txt`.

## 9. Testing

```bash
make verify
```

One command runs:

- `make fmt` — fails if `gofmt` would change `cmd/`, `internal/` or `docs/`.
- `make vet` — `go vet ./...`.
- `make test` — unit and handler/contract tests with `go test ./...`.
- `make race` — `go test -race ./...` (protects the jobs pool, hub, limiter and memory stores).
- `make api` — runs Newman against `postman/addis-eats.json` when installed,
  otherwise runs the Go contract suite (`go test ./cmd/api -run TestContract`),
  which covers the status matrix, envelope, ownership and role cells.
- `make audit` — the nine security checks plus the four coherence greps
  (PathValue vs `app.can`, error statuses outside `errors.go`, log attribute
  vocabulary, hard-coded URLs).

Run `make shutdown` separately (it starts and stops its own server on a spare
port) to verify SIGTERM drains within 20 seconds with exit code 0.

The Day 70 audit findings and triage are in `findings.txt`. The Day 71 capstone
design document is in `docs/design.md`.
