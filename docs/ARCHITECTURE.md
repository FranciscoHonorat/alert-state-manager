# Technology Architecture — Alert State Manager

## Architectural Principles

1. **Modular Monolith over Microservices:** One Go codebase (`cmd/api`, `internal/domain`, `internal/store`, `internal/httpapi`) deployable as a single container image (serving HTTP API and background outbox/escalation workers).
2. **PostgreSQL as the Single Source of Truth:** Relational 3NF modeling, ACID transactions, partial unique indexes for idempotent deduplication, and `FOR UPDATE SKIP LOCKED` for reliable asynchronous job processing — no Redis, Kafka, or RabbitMQ.
3. **Fail-Closed Domain Core:** Pure Go (`internal/domain`, stdlib-only) enforces all business invariants and the strict incident state machine before persistence is touched, backed by matching PostgreSQL `CHECK` and `UNIQUE` constraints.
4. **Cloud Native by Default:** Stateless application pods, 12-Factor environment configuration (fail-fast on startup), graceful `SIGTERM`/`SIGINT` shutdown, split `/healthz` and `/readyz` probes, OpenTelemetry tracing, and Prometheus `/metrics`.

---

## High-Level Component Architecture

```mermaid
flowchart LR
    Client["Monitoring / On-Call Client"] -->|HTTP JSON| API["internal/httpapi\n(REST Handlers, Middleware, Probes)"]
    API --> Domain["internal/domain\n(Entities, Invariants, State Machine)"]
    API --> Store["internal/store\n(ACID Transactions, pgx Pool)"]
    Store --> PG[("PostgreSQL\nOLTP Tables + Outbox")]
    Worker["Outbox & Escalation Worker\n(FOR UPDATE SKIP LOCKED)"] --> PG
    Worker -->|HTTP w/ Timeout & Backoff| Channel["External Notification Channel\n(Slack / Webhook)"]
    API -.->|OTel Traces & /metrics| Obs["Prometheus / OTel Collector"]
    Worker -.->|OTel Traces & Metrics| Obs
```

---

## Technology Architecture Comparison

### Table A-1. Technology Architecture

| Pattern, paradigm, or protocol considered | Pros | Cons | Selected? |
| --- | --- | --- | --- |
| **REST/JSON over HTTP** | Ubiquitous for monitoring webhooks (Alertmanager, Grafana, CloudWatch); easy to debug with `curl`; clean HTTP semantics (`201`, `400`, `404`, `409`). | Less compact than binary protocols; requires explicit schema validation. | **Yes** |
| **gRPC / Protobuf** | Strong contract typing, low serialization overhead, streaming support. | Poor native fit for third-party HTTP/JSON alert webhooks; requires gateway/transcoder for standard webhook sources. | No |
| **GraphQL** | Flexible client-driven queries for complex UIs. | Overkill for write-heavy OLTP state transitions; complicates HTTP caching, rate limiting, and error semantics. | No |
| **Modular Monolith (Go)** | Single binary, trivial local development, zero network hops between alert ingestion and incident state transitions, low latency and memory footprint. | Independent per-domain scaling requires extracting components later if ever needed. | **Yes** |
| **Microservices** | Independent deployments and team autonomy at large org scale. | Distributed transactions, network latency, operational overhead, and premature complexity for a single bounded context. | No |
| **PostgreSQL ACID + Partial Unique Index + Outbox (`FOR UPDATE SKIP LOCKED`)** | Atomic state + audit + outbox writes in one transaction; mathematically prevents duplicate active incidents under concurrency; zero extra infra to operate. | Throughput ceiling lower than dedicated brokers at tens of thousands of events/sec. | **Yes** |
| **Kafka / RabbitMQ + Redis** | High-throughput event streaming and distributed locking at massive scale. | Dual-write consistency problem (needs outbox anyway), extra cluster ops, failure modes, and cost for Phase 1–6 scale. | No |
| **Lean Kubernetes (`k3s`/minikube: Deployment, Migration Job, PDB, HPA, NetworkPolicy)** | Declarative rollouts with zero downtime, controlled schema migrations before rollout, basic HA and network isolation. | Requires manifest discipline and cluster setup. | **Yes** |
| **Service Mesh (Istio / Linkerd)** | Automated mTLS, traffic shaping across many services. | High CPU/memory and operational complexity for a single service. | No |

---

## Domain State Machine & Relational Invariants

The domain layer ([internal/domain](file:///home/honorato/Documents/projetos-futuros/alert-state-manager/internal/domain)) and PostgreSQL schema ([000001_init_schema.up.sql](file:///home/honorato/Documents/projetos-futuros/alert-state-manager/migrations/000001_init_schema.up.sql)) enforce the same strict lifecycle:

```mermaid
stateDiagram-v2
    [*] --> OPEN : FIRING alert (no active incident)
    OPEN --> OPEN : Duplicate FIRING alert (DEDUPLICATED event)
    OPEN --> ACKED : POST /v1/incidents/{id}/ack
    ACKED --> ACKED : Duplicate FIRING alert (DEDUPLICATED event)
    OPEN --> RESOLVED : POST /v1/incidents/{id}/resolve or RESOLVED alert
    ACKED --> RESOLVED : POST /v1/incidents/{id}/resolve or RESOLVED alert
    RESOLVED --> [*] : Immutable terminal state (reopening forbidden)
```

### Key Database Invariants (Defense in Depth)

- **Active Fingerprint Uniqueness:** `ux_incidents_active_fingerprint` (`UNIQUE (fingerprint) WHERE status IN ('OPEN', 'ACKED')`) guarantees at most one active incident per `fingerprint` even under race conditions. Once `RESOLVED`, a new `FIRING` alert with the same `fingerprint` opens a brand-new incident.
- **State-Timestamp Consistency (`chk_incidents_state_timestamps`):**
  - `OPEN`: `acked_at IS NULL AND resolved_at IS NULL`
  - `ACKED`: `acked_at IS NOT NULL AND resolved_at IS NULL`
  - `RESOLVED`: `resolved_at IS NOT NULL`
- **Immutable Audit Trail (`incident_events`):** Append-only table with `ON DELETE RESTRICT` referencing `incidents(id)`, capturing `OPENED`, `DEDUPLICATED`, `ACKED`, `ESCALATED`, and `RESOLVED`.
- **Schedule & Escalation Integrity:** `on_call_schedules` enforces `ends_at > starts_at`; `escalation_policies` enforces `step_order > 0`, `delay_seconds >= 0`, and `UNIQUE (team, step_order)`.

---

## Concurrency & Transactional Outbox Flow

```mermaid
sequenceDiagram
    participant W1 as Webhook 1 (t=0ms)
    participant W2 as Webhook 2 (t=0ms)
    participant API as Go API (internal/store)
    participant PG as PostgreSQL
    participant Worker as Outbox Worker

    par Concurrent identical FIRING alerts
        W1->>API: POST /v1/alerts (fp="db-cpu-high")
        W2->>API: POST /v1/alerts (fp="db-cpu-high")
    end

    API->>PG: TX1: INSERT alert + INSERT incident (OPEN) + INSERT event (OPENED) + INSERT outbox (PENDING)
    PG-->>API: TX1 Commit (wins ux_incidents_active_fingerprint)
    API-->>W1: 201 Created

    API->>PG: TX2: INSERT alert + INSERT incident (CONFLICT on ux_incidents_active_fingerprint)
    API->>PG: TX2: SELECT active incident + INSERT event (DEDUPLICATED)
    PG-->>API: TX2 Commit
    API-->>W2: 200 OK (deduplicated: true)

    loop Polling interval (safe across N worker replicas)
        Worker->>PG: SELECT ... FROM notification_outbox WHERE status='PENDING' AND next_attempt_at <= NOW() LIMIT 10 FOR UPDATE SKIP LOCKED
        Worker->>Worker: Send HTTP notification (short timeout)
        Worker->>PG: UPDATE status='SENT' (or increment attempts + exponential backoff w/ jitter)
    end
```

---

## Cloud Native & Operational Design

- **12-Factor Config:** All settings (`DATABASE_URL`, `HTTP_PORT`, timeouts, log level, webhook auth secret) loaded from environment variables and validated at startup (fail-fast).
- **Graceful Shutdown:** Intercepts `SIGTERM`/`SIGINT`, stops accepting new HTTP requests, drains in-flight transactions and background workers within `HTTP_SHUTDOWN_TIMEOUT`, and closes the PostgreSQL connection pool cleanly.
- **Probe Separation:**
  - `GET /healthz` (**Liveness**): Returns `200 OK` if the Go process is alive — intentionally **never** queries PostgreSQL to prevent cascading restart loops during transient DB hiccups.
  - `GET /readyz` (**Readiness**): Runs a bounded PostgreSQL `PING` (`DB_PING_TIMEOUT`) before allowing Kubernetes Service traffic.
- **Schema Rollout Safety:** Migrations execute via a dedicated pre-rollout Kubernetes `Job` (`golang-migrate`), never inside API pod startup.
- **Observability (Phase 5):** Structured JSON logs (`timestamp`, `level`, `msg`, `trace_id`, `incident_id`, `alert_fingerprint`, `severity`), OpenTelemetry trace propagation from HTTP → SQL → Outbox → Worker, and Prometheus `/metrics`.
