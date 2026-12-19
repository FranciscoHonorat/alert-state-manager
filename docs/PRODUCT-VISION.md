# Product Vision — Alert State Manager

## Define Business Objectives

### The Problem

Modern engineering teams rely on multiple monitoring tools (Prometheus/Alertmanager, CloudWatch, Datadog, custom health probes) that fire noisy, repetitive webhooks during infrastructure degradations. Without a dedicated, transactionally consistent alert state manager, teams suffer from:

- **Alert Fatigue & Duplicate Incidents:** Concurrent or repeated firing webhooks for the same underlying fault open multiple duplicate incidents, fracturing responder coordination and inflating operational noise.
- **Broken Incident Lifecycles:** Ad-hoc or loosely validated updates allow illegal state transitions (such as silently reopening an already `RESOLVED` incident or acknowledging an incident without preserving timestamps), corrupting SLA/MTTR metrics.
- **Fragile Notification Coupling:** Tightly coupling alert ingestion to external notification providers (Slack, email, webhooks) causes alert ingestion to fail or time out whenever a downstream channel experiences latency or downtime.
- **Lack of Auditable History:** Overwriting incident rows in place without an immutable audit trail makes post-mortems, escalation verification, and compliance auditing unreliable.
- **Premature Operational Complexity:** Many alerting backends introduce heavy distributed stacks (Kafka, Redis, multiple microservices) before the core OLTP workload requires them, increasing failure modes and maintenance cost.

### The Impact

Success for the **Alert State Manager** means providing a single, rock-solid OLTP source of truth for alert ingestion and incident lifecycle management with **strict ACID guarantees and minimal operational footprint**.

After releasing this API, engineering teams will experience:

- **Zero Duplicate Active Incidents:** Even if identical webhooks arrive in the same millisecond, PostgreSQL enforces exactly **1 active incident (`OPEN` or `ACKED`) per `fingerprint`** and records subsequent duplicates as immutable `DEDUPLICATED` audit events.
- **Fail-Closed Data Integrity:** Invalid webhooks, blank fingerprints, malformed JSON payloads, and illegal state transitions are rejected immediately at the domain boundary before touching persistence.
- **Resilient Alert Ingestion Under External Outages:** Ingesting alerts remains fast and reliable (`201 Created` / `200 OK`) even when downstream notification webhooks are unreachable, via a PostgreSQL-backed **Transactional Outbox**.
- **Complete Post-Mortem Visibility:** Every state change (`OPENED`, `DEDUPLICATED`, `ACKED`, `ESCALATED`, `RESOLVED`) is captured in an append-only audit log (`incident_events`) correlated end-to-end by OpenTelemetry `trace_id`.
- **Predictable Cloud Native Operations:** A single stateless Go binary + PostgreSQL running with clean 12-Factor configuration, graceful shutdown, separate `/healthz` and `/readyz` probes, and Prometheus business/infra metrics.

---

## Key User Stories

1. **As a monitoring system (e.g., Alertmanager),** I want to send alert webhooks with a deterministic `fingerprint` and `severity` to `POST /v1/alerts`, **so that** a new `OPEN` incident is created on first occurrence and concurrent/repeated alerts are safely deduplicated without creating duplicate incidents.
2. **As an on-call engineer,** I want to acknowledge an active incident via `POST /v1/incidents/{id}/ack` and assign myself, **so that** my team knows someone is actively investigating and automatic escalation stops.
3. **As an on-call engineer,** I want to resolve an `OPEN` or `ACKED` incident via `POST /v1/incidents/{id}/resolve` (or automatically via a `RESOLVED` alert webhook), **so that** the incident lifecycle closes cleanly and any future recurrence opens a fresh incident with its own timeline.
4. **As an SRE lead / incident commander,** I want to query active and historical incidents via `GET /v1/incidents` (filtering by `status`, `severity`, and `fingerprint`) and inspect their immutable `incident_events` timeline, **so that** I can coordinate active responses and run accurate post-mortems.
5. **As a platform engineer,** I want unacknowledged `OPEN` incidents to escalate automatically according to `on_call_schedules` and `escalation_policies` with guaranteed at-least-once delivery via a transactional outbox, **so that** critical production issues are never silently missed even if Slack or a webhook endpoint is temporarily down.
6. **As a cluster operator,** I want separate liveness (`/healthz`) and readiness (`/readyz`) probes, structured JSON logs with `trace_id`, and Prometheus `/metrics`, **so that** I can deploy, scale, and roll out new versions on Kubernetes with zero downtime and full observability.

---

## Scope & Deliberate Non-Goals (Anti-Overengineering)

To keep the system simple, reliable, and deeply engineered at its OLTP core, the following are explicitly **out of scope**:

- Separate microservices for alerts, incidents, on-call schedules, and notifications.
- External message brokers or caches (Kafka, RabbitMQ, Redis) while PostgreSQL (`UNIQUE` partial indexes + `FOR UPDATE SKIP LOCKED`) handles the workload cleanly.
- Service meshes (Istio/Linkerd) for a single-service deployment.
- Complex web frontend before the OLTP domain, API, worker, and observability layers are solid.
- Multi-region active-active replication or NewSQL databases outside a real global-scale requirement.
