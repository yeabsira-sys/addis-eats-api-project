# Addis Eats — Backend Capstone Design (Day 71)

Status: design of record for Days 72–75. Current implementation notes are
called out where the repo is still on the pre-Day-72 shape.

## 1. Scope

Addis Eats is a food-delivery API for Addis Ababa serving customers,
restaurants and couriers. It exposes a dish catalogue, ordering with a
role-aware lifecycle, authentication and authorisation, dish images, order
notifications, a live status stream and complaint triage.

**In scope**

- Public dish catalogue (filter, sort, page) and dish images.
- Customer ordering, server-computed pricing in integer santim, scoped order
  lists, status transitions across three roles.
- JWT access tokens, rotating refresh tokens, role-restricted routes, object
  ownership returning 404 for not-yours.
- Validation with field errors, one error envelope, request IDs, structured
  logs, rate limiting, audit script, metrics, graceful shutdown.
- Advanced features: image upload, email notifications, WebSocket order
  stream, complaint classification (triage only).

**Out of scope (deliberate omissions)**

| Omission | Reason |
|---|---|
| Payment (TeleBirr) | Modelled in pricing, never called; a capstone must not move real money. |
| Real database | Module 5 replaces in-memory stores behind interfaces; keeping handlers store-agnostic is the point. |
| Multi-instance deployment | Hub, limiter, tickets and token store are per-process; single instance is adequate for the demonstration and documented. |
| Support assistant | Triage only — a misrouted complaint is survivable, a confident wrong answer is not (decision Day 67). |
| Dedicated courier endpoints | Courier actions are a scope on the same orders collection plus PATCH; no courier-only resource. |
| Image resizing | Deferred to Module 5 worker/outbox work; uploads are validated and stored as-is. |

**Seams from Day 70 classified**

| Seam | Class | Treatment |
|---|---|---|
| Courier endpoints | Will not | Covered by `GET /v1/orders` + `PATCH /v1/orders/{id}`; removed from docs. |
| Courier permission rows | Must (via shared routes) | Role + ownership checks on existing order routes. |
| Image resizing | Should / deferred | Documented in known limitations; not wired in Day 72. |
| Outbox | Will not (this module) | In-memory dedup today; real outbox in Module 5. |
| Per-process hub | Will not | One README sentence and known limitation. |
| Support assistant | Will not | Decision record Day 67. |

## 2. Users and the transition table

| Role | Needs to | Implies |
|---|---|---|
| Almaz, customer | Browse, order, watch, cancel while pending. | Public catalogue; authenticated write with phone/identity from token; scoped list; state rule. |
| Dawit, courier | See available/assigned orders, pick up, deliver. | Scoped collection on `courier_id`/unassigned; transition rule; assigned to order on pickup. |
| Kategna, restaurant | Manage its dishes, accept/reject orders, prepare. | Ownership on dishes and orders; transition rule. |
| Operator | Know it is running; find one request in a log. | Healthcheck, structured logs, request ID, metrics. |

### Order lifecycle

States: `pending`, `accepted`, `preparing`, `on_the_way`, `delivered`,
`cancelled`. "Refused" below is an HTTP refusal; object/route permission
refusals happen first (404 for not-yours, 403 for wrong role route).

| From \ Action | Customer (owner) | Restaurant (owner) | Courier | Other roles / non-owner |
|---|---|---|---|---|
| `pending` → `accepted` | Refused 422 | **Allowed** | Refused 422 | 404 if not owner, else 422 |
| `pending` → `cancelled` | **Allowed** | **Allowed** (reject) | Refused 422 | 404 if not owner, else 422 |
| `accepted` → `preparing` | Refused 422 | **Allowed** | Refused 422 | 404 if not owner, else 422 |
| `accepted` → `cancelled` | Refused 422 | Refused 422 | Refused 422 | 422 (state rule) |
| `preparing` → `on_the_way` | Refused 422 | Refused 422 | **Allowed** (assigns courier) | 422 |
| `preparing` → `cancelled` | Refused 422 | Refused 422 | Refused 422 | 422 |
| `on_the_way` → `delivered` | Refused 422 | Refused 422 | **Allowed** (assigned courier) | 422 |
| `delivered` → any | Refused 422 | Refused 422 | Refused 422 | 422 (terminal) |
| `cancelled` → any | Refused 422 | Refused 422 | Refused 422 | 422 (terminal) |

Three hardest cells, defended:

1. **Restaurant `pending → cancelled`**: "reject" is not a separate endpoint;
   the same PATCH with `cancelled` models rejection, and only from `pending`.
   After acceptance the restaurant cannot unilaterally cancel, so a customer's
   expectation of preparation is protected.
2. **Courier `preparing → on_the_way` (not `accepted → on_the_way`)**: moving
   to `on_the_way` is the pickup event. It must happen after the restaurant
   has started preparing; otherwise a courier could take an order the kitchen
   has not seen. A courier may claim an unassigned order at pickup, at which
   point `courier_id` is set.
3. **Customer `accepted → cancelled`**: customers may cancel only from
   `pending` because an accepted order may already consume ingredients.
   Refusal is 422 about state, not 403 about permission, because nobody has
   permission to cancel an accepted order.

Reconciliation with the Day 62 matrix: route roles (`403`) are checked by
`requireRole`; object ownership (`404`) by policy (`canView`/`canModify`); the
transition rule (`422`) by the domain after ownership passes. A non-owner
trying a legal transition gets 404, never 422, so state is not leaked.

## 3. The endpoint contract

| Endpoint | Who | Purpose |
|---|---|---|
| `GET /v1/healthcheck` | public | Readiness for pipeline/platform (current route is `/v1/health`; Day 72 aliases/renames). |
| `POST /v1/auth/login` | public | Exchange phone + password for token pair. |
| `POST /v1/auth/refresh` | public | Rotate a single-use refresh token for a new pair. |
| `GET /v1/dishes` | public | Catalogue, filtered and paged. |
| `GET /v1/dishes/{id}` | public | One dish. |
| `POST /v1/dishes` | restaurant | Add a dish to its own menu (Day 72). |
| `PATCH /v1/dishes/{id}` | restaurant | Edit its own dish (Day 72). |
| `POST /v1/dishes/{id}/image` | restaurant | Upload an image for its own dish. |
| `GET /v1/dishes/{id}/image` | public | Serve dish image (resource sub-path, not envelope). |
| `POST /v1/orders` | customer | Place an order. |
| `GET /v1/orders` | authed | Own orders, scoped by role. |
| `GET /v1/orders/{id}` | authed | One order, if it is yours. |
| `PATCH /v1/orders/{id}` | authed | A status transition, if permitted. |
| `POST /v1/complaints` | customer | Complaint, classified in background (Day 72/73). |
| `GET /v1/orders/{id}/stream` | authed (ticket) | Live status over WebSocket. |

Helper endpoints: `POST /v1/stream/ticket` (single-use 30s WebSocket ticket),
`GET /v1/metrics`, `GET /swagger/`. The ticket is an authentication helper,
not a resource; the stream and dish image break the resource pattern
deliberately because they have distinct transport/upload semantics.

### POST /v1/orders — fully specified

```
Auth:     customer (401 no/bad token; 403 courier/restaurant)
Request:  { "area": "Bole",
            "items": [{ "dish_id": "d2", "quantity": 2 }] }
Notes:    phone/owner come from the verified token, never the body.
          prices and total are computed server-side, never accepted.
          service = subtotal * 5 / 100 (integer); delivery fee from area
          table, free when subtotal >= 50000 santim.

Success:  201 { "data": { order } } + Location: /v1/orders/{id}
          order carries subtotal_santim, delivery_santim, service_santim,
          total_santim, unit_santim copied onto each item.

Failures: 400 malformed JSON / unknown field
          401 missing, malformed or expired token
          403 authenticated but not a customer
          422 bad area, empty items, quantity out of range, duplicate dish,
              unknown dish_id -> error.fields with field-keyed messages
          429 rate limit -> Retry-After header
          500 store failure -> generic message, request_id only
```

Current implementation note: Day 70 code still accepts
`{area, phone, dish_ids}` and stores `[]menu.Dish`; Day 72 migrates the
request/order shape to the contract above without changing the failure codes
or envelope.

### PATCH /v1/orders/{id} — fully specified

```
Auth:     any authenticated role; ownership enforced by policy
Request:  { "status": "cancelled" }   (one of the six state names)
Notes:    ownership passes first (404), then the transition table decides
          stated legality (422). Courier pickup sets courier_id when empty.

Success:  200 { "data": { order } } with updated status and updated_at
          Best-effort side effects after write: stream event to owner,
          notification enqueued (failure never changes the response).

Failures: 400 malformed JSON / unknown field / missing status field
          401 no or invalid token
          404 order does not exist, or exists and is not yours (including
              wrong restaurant/courier scope) -> indistinguishable
          422 illegal transition or unknown status -> error.fields.status
              explaining state; also validation errors with fields
          429 rate limit -> Retry-After header
          500 store failure -> generic message, request_id only
```

Current implementation note: Day 70 maps illegal transitions to 422 with
`fields.status`; the state names remain `placed/preparing/dispatched/delivered/
cancelled` until the Day 72 migration listed in the plan.

## 4. Data model

```
User        id, phone, role, password_hash
Dish        id, restaurant_id, name, price_santim, is_fasting, is_available,
            image_key, image_type
Order       id, user_id, courier_id?, restaurant_id, area, phone, status,
            subtotal_santim, delivery_santim, service_santim, total_santim,
            created_at, updated_at
OrderItem   order_id, dish_id, quantity, unit_santim
Complaint   id, order_id, user_id, text, category, created_at

// storage/session rather than domain
RefreshToken  hash, user_id, expires_at
StreamTicket  hash, user_id, expires_at
```

Relationships:

| Relationship | Cardinality | API consequence |
|---|---|---|
| User places Order | 1–many | `GET /v1/orders` scopes on `user_id` for customer. |
| Courier carries Order | 1–many optional | Same collection scopes on `courier_id` / unassigned. |
| Restaurant owns Dish | 1–many | Ownership check on every dish write/upload. |
| Order contains OrderItem | 1–many owned | Items have no endpoint; modified only with order. |
| OrderItem references Dish | many–1 | Dish is hidden via `is_available=false`, never deleted while referenced. |
| Order has Complaint | 1–many | Complaint without an existing order is refused. |

Invariants and enforcing layer:

| Must always be true | Enforced by | Violation |
|---|---|---|
| An order has at least one item, quantities 1–20. | Validator | 422 with `fields.items` |
| `total = subtotal + delivery + service` | Domain, on construction | Structurally impossible — computed, not validated |
| Money is a non-negative integer in santim | Go type + validator | Compile error or 422 |
| Courier pickup assigns exactly one courier | Domain/store under write lock | 422 if not legal |
| Status change follows transition table | Domain | 422 about state with `fields.status` |
| Only owner (or role scope) may read/modify order | Policy layer | 404 indistinguishable |
| Phone is a valid Ethiopian mobile after normalising | Validator | 422 with `fields.phone` |
| An image key belongs to exactly one dish | Upload handler | Old key deleted after swap |
| Historical item price never changes | OrderItem `unit_santim` copy | Structurally impossible after creation |

Two invariants are made structurally impossible rather than merely validated:
the total is computed on the domain object (no field accepted from a client),
and item prices are copied onto the order so a later menu price change cannot
rewrite history. Attachment/aggregate rule: order items are owned by the
order, which is also what Module 5 will model with a foreign key.

Store contract (Module 5 swap): every method takes `context.Context`, filters
are a struct (`order.Filter`), `Page` returns rows and total together, and
stores return domain sentinel errors (`ErrNotFound`, `ErrIllegalTransition`),
never database-specific errors.

## 5. Architecture and plan

| Layer | Lives in | Knows about |
|---|---|---|
| Transport | `cmd/api` routes, middleware, handlers | HTTP, JSON, status codes; no business rules |
| Policy | `cmd/api/policy.go` | Claims and domain objects; answers may-this-person |
| Domain | `internal/order`, `internal/menu`, `internal/user`, `internal/delivery`, `internal/validator` | Rules and pricing; nothing about HTTP |
| Store | `Store`/`DishReader` interfaces + memory implementations | Persistence; returns domain types and sentinel errors |
| Services | `internal/storage`, `internal/notify`, `internal/jobs`, `internal/stream`, `internal/upload`, `internal/auth` | Outside world behind interfaces |

Dependency rule: domain packages never import `cmd`; no `internal` package
imports `net/http` except `upload` (pure `DetectContentType` helper, noted in
`findings.txt`); `stream` uses the WebSocket library type directly. `internal` is enforced by
the Go compiler, so domain types can change freely without a public API.

### One request traced: `PATCH /v1/orders/{id}` → `{ "status": "cancelled" }`

1. `recoverPanic` wraps the chain; a panic becomes a generic 500.
2. `requestID` attaches `request_id` and a derived logger to context.
3. `logRequest` records start time and wraps the writer for status/bytes.
4. `secureHeaders` sets nosniff, frame deny, referrer policy.
5. `enableCORS` checks the allow-list / answers preflight.
6. `rateLimit` consumes a token; exhausted → 429 + `Retry-After`.
7. `requireAuth` verifies HS256 bearer token; failure → 401.
8. Handler `readID` validates path ID and decodes/validates JSON; malformed → 400, missing status → 422.
9. `store.ByID` loads the order; missing → 404.
10. `policy.canModify(claims, order)` checks ownership/scope; not yours → 404.
11. `store.SetStatus` calls the domain transition table under lock; illegal → 422 with `fields.status`.
12. Handler pushes `hub.ToUser` (best effort), writes 200 envelope via `writeJSON`, and `logRequest` emits one structured line with status and duration.

Notifications go through the bounded pool; steps after the write cannot fail
the request (Day 65/68 rule). Shared path: 11 of these steps are the same for
every write endpoint.

### Non-functional requirements

| Property | Target | How checked |
|---|---|---|
| Latency | Read under 50 ms locally | Postman response-time assertion on `GET /v1/dishes` |
| Throughput | 200 requests, 20 concurrent, zero 500s | Day 70 load sanity loop (`xargs -P 20 curl`), expect 200/429 only |
| Recovery | Panic never kills the process | Middleware panic test and pool panic test |
| Shutdown | Clean exit within 20 s, no lost accepted work | `make shutdown` (`scripts/shutdown_probe.sh`) |
| Security | Nine checks passing | `make audit` |
| Observability | One structured line per request with request id | Log reading during demo; audit log-attribute grep |

### Three-day plan (Days 72–74)

| Day | Build | Done when (command) |
|---|---|---|
| 72 | Core resources: migrate order shape to six states + items/quantities/fees, add dish create/edit, complaint endpoint, align `/v1/healthcheck`, keep envelope/error door. | `make verify` green and every row of the endpoint table implemented and covered by `make api`. |
| 73 | Auth/security hardening and one advanced feature end-to-end (complaint classifier behind `AI_ENABLED` with daily cap, or image resize if time allows), complete Postman role matrix. | `make audit` passes; `make api` covers the authorisation matrix. |
| 74 | Swagger regeneration, README/design refresh, known limitations, rehearse 10-minute demo from fresh clone. | Fresh clone runs from README; `make verify && make shutdown` green; demo rehearsed once, timed. |

Day 75 is reading and demonstrating, not typing. Freeze after Day 74.

## Review note

Self-review against the Day 71 checklist:
- Caught and fixed: transition table initially allowed restaurant cancel after
  acceptance (removed; only `pending`) and was ambiguous on courier pickup
  (clarified `preparing → on_the_way`, courier assigns at pickup).
- Reconciled the Day 62 matrix: illegal transition is 422 (state), not 403
  (route permission) or 409 (conflict); Day 70 code updated to match.
- Made the total invariant structural (computed) rather than validated.
- Added explicit current-implementation notes where Day 70 code still differs
  from the target contract, so Day 72 knows exactly which files to change.
