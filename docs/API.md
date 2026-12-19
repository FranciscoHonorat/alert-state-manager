# API Specification — Alert State Manager (`v1`)

## Title

**Alert State Manager HTTP API (`v1`)**

## Authors

- Francisco Honorato (`FranciscoHonorat`)

## Problem

Monitoring systems emit bursts of alert webhooks during incidents, often delivering duplicate payloads concurrently across retries or multiple evaluators. Without a strict, idempotent OLTP API, teams end up with duplicate incidents, inconsistent state transitions (e.g., reopening closed incidents), missing audit histories, and failed alert ingestion whenever downstream notification systems are degraded.

## Solution

Provide a **fail-closed REST/JSON HTTP API (`/v1`)** backed by PostgreSQL ACID transactions that:

1. Persists every raw alert event (`alerts`) while atomically opening or deduplicating active incidents by `fingerprint` (`incidents`) via a partial unique index.
2. Enforces a strict incident state machine (`OPEN -> ACKED -> RESOLVED` and `OPEN -> RESOLVED`; reopening `RESOLVED` is forbidden).
3. Records an append-only audit trail (`incident_events`) for every lifecycle action.
4. Decouples external notification delivery from alert ingestion using a PostgreSQL **Transactional Outbox** (`notification_outbox`, Phase 3) processed by concurrent-safe workers (`FOR UPDATE SKIP LOCKED`).

## Implementation

The implementation follows the 6-phase plan defined in [ROADMAP.md](file:///home/honorato/Documents/projetos-futuros/alert-state-manager/ROADMAP.md):

| Phase | Scope | API / Operational Deliverables |
| --- | --- | --- |
| **Phase 1 — OLTP Core** | Relational 3NF schema, pure Go domain (`internal/domain`), transactional store (`internal/store`), HTTP handlers (`internal/httpapi`). | `POST /v1/alerts`, `GET /v1/incidents`, `GET /v1/incidents/{id}`, `POST /v1/incidents/{id}/ack`, `POST /v1/incidents/{id}/resolve`, race-condition integration tests. |
| **Phase 2 — 12-Factor & Resilience** | Env config validation (fail-fast), multi-stage non-root container, graceful shutdown (`SIGTERM`/`SIGINT`). | `GET /healthz`, `GET /readyz`, `Dockerfile`, production-ready `docker-compose.yml`. |
| **Phase 3 — Transactional Outbox & Escalation** | `notification_outbox` table written in the same ACID tx, `FOR UPDATE SKIP LOCKED` worker with backoff + jitter, periodic escalation job. | Async reliable notifications and `ESCALATED` audit events without blocking `POST /v1/alerts`. |
| **Phase 4 — Lean Kubernetes** | Manifests (Deployment ≥2 replicas, Service, ConfigMap, Secret, Migration Job, PDB, NetworkPolicy, HPA). | Zero-downtime rollouts and pod resilience on `k3s`/minikube. |
| **Phase 5 — Observability** | Structured JSON logs with `trace_id`, OpenTelemetry distributed tracing, Prometheus metrics. | `GET /metrics` (business, outbox, HTTP latency, DB pool metrics). |
| **Phase 6 — Hardening & CI/CD** | GitHub Actions CI/CD (lint, Postgres tests, Docker build, Trivy scan), webhook HMAC auth, ingestion rate limiting, ADRs. | `X-Webhook-Signature` / Bearer auth, `429 Too Many Requests` protection. |

## Authentication

- **Phase 1–5 (Local / Internal Cluster Network):** Operates inside trusted private networks (isolated via Kubernetes `NetworkPolicy` in Phase 4); health probes (`/healthz`, `/readyz`) remain unauthenticated for kubelet access.
- **Phase 6 (API Hardening):**
  - **Alert Ingestion (`POST /v1/alerts`):** HMAC-SHA256 webhook signature verification via `X-Webhook-Signature: sha256=<hex>` computed with a shared secret injected via environment variable / Kubernetes `Secret`, plus IP/client rate limiting to protect the PostgreSQL pool during alert storms.
  - **Incident Management (`/v1/incidents*`):** Bearer token authentication via `Authorization: Bearer <token>`.
  - **Fail-Closed Policy:** Missing or invalid credentials/signatures are rejected immediately with `401 Unauthorized` before parsing payloads or touching the database.

## Other Things We Considered

- **gRPC / Protobuf:** Rejected for the primary API because monitoring tools (Prometheus Alertmanager, Grafana, CloudWatch, custom monitors) natively emit HTTP/JSON webhooks; gRPC would add an unnecessary transcoding layer.
- **GraphQL:** Rejected because this API is an OLTP command/state-machine service with a small, fixed set of queries rather than a complex nested UI graph.
- **Kafka / SQS Front-Door Ingestion:** Rejected to avoid premature distributed infrastructure and eventual-consistency complexity; PostgreSQL handles ACID deduplication and outbox queueing directly at our target throughput.
- **Reopening `RESOLVED` Incidents via `UPDATE`:** Explicitly rejected to preserve clean MTTR/audit timelines; a new `FIRING` alert for a previously resolved `fingerprint` always creates a new incident.

---

## Inputs, Outputs (REST)

### Table A-2. REST API Endpoints

| URI | Inputs | Outputs |
| --- | --- | --- |
| `POST /v1/alerts` | **JSON body:** `fingerprint` (string, required, non-blank), `title` (string, required when `status=FIRING`), `severity` (`INFO` \| `WARNING` \| `CRITICAL`), `status` (`FIRING` \| `RESOLVED`), `payload` (JSON object, optional, defaults to `{}`). | **`201 Created`** when a new `OPEN` incident is opened; **`200 OK`** when deduplicated into an active incident or when resolving/no-op on `RESOLVED` alert. **JSON body:** `{ alert, incident, deduplicated }`. |
| `GET /v1/incidents` | **Query params (all optional):** `status` (`OPEN` \| `ACKED` \| `RESOLVED`), `severity` (`INFO` \| `WARNING` \| `CRITICAL`), `fingerprint` (string), `limit` (int, default `50`, max `200`), `offset` (int, default `0`). | **`200 OK`** — **JSON body:** `{ items: [Incident], limit, offset, total }`. |
| `GET /v1/incidents/{id}` | **Path param:** `id` (UUID). | **`200 OK`** — **JSON body:** `{ incident: Incident, events: [IncidentEvent] }`. |
| `POST /v1/incidents/{id}/ack` | **Path param:** `id` (UUID). **JSON body (optional):** `{ assigned_to?: string }`. | **`200 OK`** — **JSON body:** updated `Incident` (`status: "ACKED"`, `acked_at` populated). Returns `409 Conflict` if not `OPEN`. |
| `POST /v1/incidents/{id}/resolve` | **Path param:** `id` (UUID). **JSON body (optional):** `{ reason?: string }`. | **`200 OK`** — **JSON body:** updated `Incident` (`status: "RESOLVED"`, `resolved_at` populated). Returns `409 Conflict` if already `RESOLVED`. |
| `GET /healthz` | None (liveness probe — does not touch PostgreSQL). | **`200 OK`** — `{ status: "ok" }`. |
| `GET /readyz` | None (readiness probe — executes short PostgreSQL `PING`). | **`200 OK`** — `{ status: "ready" }` or **`503 Service Unavailable`** if DB ping fails. |
| `GET /metrics` | None (Phase 5 — Prometheus scrape endpoint). | **`200 OK`** — `text/plain; version=0.0.4` Prometheus exposition format. |

### Example Payloads

#### `POST /v1/alerts` — Request
```json
{
  "fingerprint": "prod-db-01:high-cpu",
  "title": "PostgreSQL primary CPU above 90%",
  "severity": "CRITICAL",
  "status": "FIRING",
  "payload": {
    "host": "prod-db-01",
    "cpu_percent": 94.2,
    "region": "us-east-1"
  }
}
```

#### `POST /v1/alerts` — Response (`201 Created`)
```json
{
  "alert": {
    "id": "8e3b9f10-4b27-4d1c-8c9a-2a1d6f89c101",
    "fingerprint": "prod-db-01:high-cpu",
    "severity": "CRITICAL",
    "status": "FIRING",
    "payload": {
      "host": "prod-db-01",
      "cpu_percent": 94.2,
      "region": "us-east-1"
    },
    "received_at": "2026-12-19T18:00:00Z"
  },
  "incident": {
    "id": "5c1d2e3f-9a8b-4c7d-8e6f-1a2b3c4d5e6f",
    "fingerprint": "prod-db-01:high-cpu",
    "title": "PostgreSQL primary CPU above 90%",
    "status": "OPEN",
    "severity": "CRITICAL",
    "assigned_to": null,
    "opened_at": "2026-12-19T18:00:00Z",
    "acked_at": null,
    "resolved_at": null
  },
  "deduplicated": false
}
```

---

## Events, Payloads (Audit Trail & Outbox Events)

### Table A-3. Domain Audit & Outbox Events

| Events | Payload |
| --- | --- |
| `OPENED` | Recorded in `incident_events` (and enqueued in `notification_outbox` in Phase 3) when a `FIRING` alert opens a new incident. **Metadata:** `{ "alert_id": "<uuid>", "fingerprint": "<fp>", "severity": "CRITICAL" }`. |
| `DEDUPLICATED` | Recorded in `incident_events` when a `FIRING` alert matches an already active (`OPEN` or `ACKED`) incident for the same `fingerprint`. **Metadata:** `{ "alert_id": "<uuid>", "severity": "CRITICAL" }`. |
| `ACKED` | Recorded in `incident_events` when an `OPEN` incident transitions to `ACKED`. **Metadata:** `{ "assigned_to": "alice" }`. |
| `ESCALATED` | Recorded in `incident_events` (and enqueued in `notification_outbox` in Phase 3) when an `OPEN` incident exceeds `delay_seconds` in `escalation_policies`. **Metadata:** `{ "team": "platform", "step_order": 2, "target_user_id": "bob" }`. |
| `RESOLVED` | Recorded in `incident_events` when an `OPEN` or `ACKED` incident transitions to `RESOLVED` (manually or via `RESOLVED` alert). **Metadata:** `{ "source": "manual" \| "alert", "alert_id": "<uuid-if-alert>", "reason": "<optional>" }`. |

#### Outbox Notification Delivery Payload (Phase 3 Worker → External Webhook)
```json
{
  "outbox_id": "c7b8e111-1234-4a5b-9c6d-7e8f9a0b1c2d",
  "event_type": "OPENED",
  "incident_id": "5c1d2e3f-9a8b-4c7d-8e6f-1a2b3c4d5e6f",
  "fingerprint": "prod-db-01:high-cpu",
  "title": "PostgreSQL primary CPU above 90%",
  "severity": "CRITICAL",
  "status": "OPEN",
  "assigned_to": null,
  "occurred_at": "2026-12-19T18:00:00Z",
  "trace_id": "4bf92f3577b34da6a3ce929d0e0e4736"
}
```

---

## Errors

All error responses use a consistent JSON envelope:

```json
{
  "error": {
    "code": "INVALID_STATE_TRANSITION",
    "message": "invalid state transition: RESOLVED -> ACKED"
  }
}
```

### Table A-4. API Error Catalog

| HTTP status code | Error code | Verbose error | Description |
| --- | --- | --- | --- |
| `400` | `INVALID_JSON` | `request body must be valid JSON` | The request payload could not be decoded as valid JSON or exceeded the maximum body size. |
| `400` | `VALIDATION_ERROR` | `validation error: fingerprint must not be empty` | One or more domain invariants failed (blank `fingerprint` or `title`, invalid `severity`, invalid `status`, non-object `payload`, invalid UUID path param). |
| `401` | `UNAUTHORIZED` | `missing or invalid authentication credentials` | Missing or invalid `Authorization` bearer token on protected endpoints (Phase 6). |
| `401` | `INVALID_SIGNATURE` | `invalid webhook HMAC signature` | Missing or mismatched `X-Webhook-Signature` header on `POST /v1/alerts` (Phase 6). |
| `404` | `INCIDENT_NOT_FOUND` | `incident not found` | No incident exists with the provided UUID. |
| `409` | `INVALID_STATE_TRANSITION` | `invalid state transition: RESOLVED -> ACKED` | Requested action violates the incident state machine (e.g., acking an `ACKED`/`RESOLVED` incident or resolving an already `RESOLVED` incident). |
| `409` | `CONFLICT` | `state conflict while updating resource` | Unresolvable concurrency or uniqueness conflict in PostgreSQL. |
| `429` | `RATE_LIMIT_EXCEEDED` | `too many alert ingestion requests; retry later` | Alert storm rate limit triggered on `POST /v1/alerts` to protect database connections (Phase 6). |
| `500` | `INTERNAL_ERROR` | `internal server error` | Unexpected server or unhandled persistence error; details logged server-side with `trace_id`, never leaked to clients. |
| `503` | `DATABASE_UNAVAILABLE` | `database readiness check failed` | Returned by `GET /readyz` (or during DB outage) when PostgreSQL does not respond within `DB_PING_TIMEOUT`. |
