# Risk Matrix — Alert State Manager

## Purpose

This document identifies the primary technical, concurrency, security, and operational risks of the **Alert State Manager** across Phases 1–6 and maps each risk to concrete architectural mitigations and verification tests.

---

## Risk Scoring Scale

- **Likelihood (L):** `1` Rare · `2` Unlikely · `3` Possible · `4` Likely · `5` Almost Certain
- **Impact (I):** `1` Negligible · `2` Minor · `3` Moderate · `4` Major · `5` Critical
- **Risk Score (`L × I`):**
  - `1–4` **Low**
  - `5–9` **Medium**
  - `10–15` **High**
  - `16–25` **Critical**

---

## Risk Register

| ID | Category | Risk Description | L | I | Score | Severity | Concrete Mitigation | Verification |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| **R-01** | Concurrency / Data Integrity | **Simultaneous duplicate alerts create 2 active incidents** for the same `fingerprint` during a race condition. | 4 | 5 | **20** | **Critical** | Enforce PostgreSQL partial unique index `ux_incidents_active_fingerprint` (`WHERE status IN ('OPEN', 'ACKED')`) + handle conflict atomically in a single ACID transaction to emit `DEDUPLICATED`. | Integration test firing N concurrent identical `POST /v1/alerts` requests against real PostgreSQL asserting exactly 1 incident + `N-1` `DEDUPLICATED` events. |
| **R-02** | Availability / Performance | **Alert storm floods `POST /v1/alerts`**, exhausting PostgreSQL connections and starving `ack`/`resolve` endpoints. | 4 | 4 | **16** | **Critical** | Enforce strict HTTP body size limits, request timeouts, bounded `pgxpool` max connections, fail-closed domain validation before DB access, and ingestion rate limiting (`429`, Phase 6). | Load test simulating burst webhooks + verify DB pool saturation metrics and `429` responses while `/healthz` stays healthy. |
| **R-03** | Domain Integrity | **Illegal state transition or lost update** (e.g., concurrent `ack` and `resolve`, or reopening a `RESOLVED` incident). | 3 | 5 | **15** | **High** | Enforce strict state machine in `internal/domain` (`CanTransitionTo`), conditional SQL `UPDATE` / row locking (`SELECT ... FOR UPDATE`), and PostgreSQL `CHECK` constraint `chk_incidents_state_timestamps`. | Unit tests covering full 3×3 state matrix + concurrent `ack`/`resolve` PostgreSQL integration tests. |
| **R-04** | External Dependency | **Notification channel outage (Slack/webhook down or slow)** blocks or fails alert ingestion. | 4 | 4 | **16** | **Critical** | Write notifications into `notification_outbox` inside the same ACID transaction as the incident; deliver asynchronously via worker with short HTTP timeouts, exponential backoff + jitter, and max retry cap (`FAILED`). | Integration test with simulated failing webhook confirming `POST /v1/alerts` succeeds and pending notifications deliver automatically once endpoint recovers. |
| **R-05** | Concurrency / Worker | **Multiple worker replicas send duplicate notifications** for the same outbox entry. | 3 | 4 | **12** | **High** | Worker polls with `SELECT ... FROM notification_outbox WHERE status = 'PENDING' AND next_attempt_at <= NOW() ORDER BY id LIMIT 10 FOR UPDATE SKIP LOCKED` and updates state inside the transaction. | Integration test running ≥2 worker instances in parallel against shared PostgreSQL asserting zero duplicate deliveries. |
| **R-06** | Security | **Spoofed or malformed webhooks** inject fake critical incidents or malformed JSON payloads. | 3 | 4 | **12** | **High** | Fail-closed validation in `internal/domain` (non-blank `fingerprint`, allowlisted enums, valid JSON object), body size limits, and HMAC-SHA256 signature verification (`X-Webhook-Signature`, Phase 6). | Unit & HTTP handler tests for invalid signatures (`401`), malformed JSON (`400`), oversized payloads, and blank fingerprints. |
| **R-07** | Deployment / DB | **Schema migration race condition** when multiple Kubernetes pods start simultaneously with a new release. | 3 | 4 | **12** | **High** | Never run migrations in API startup; run `golang-migrate` in a dedicated pre-rollout Kubernetes `Job` and verify reversible `up -> down -> up` migrations in CI on every PR. | Automated CI job (`Tests & Migrations`) + clean Kubernetes rollout test. |
| **R-08** | Resilience / K8s | **Abrupt pod termination (`SIGTERM`) drops in-flight HTTP requests or mid-flight transactions**, causing `500` errors or half-finished work. | 3 | 4 | **12** | **High** | Implement graceful shutdown catching `SIGTERM`/`SIGINT`, draining HTTP server and outbox workers before closing the PostgreSQL pool, plus Kubernetes `PodDisruptionBudget` (`minAvailable: 1`). | Send `SIGTERM` during light load test (Phase 2) and delete a pod manually under load in `k3s`/minikube (Phase 4) with zero `500`s and zero lost alerts. |
| **R-09** | Resilience / K8s | **Liveness probe queries PostgreSQL**, triggering cascading pod restart storms during brief DB latency spikes. | 2 | 5 | **10** | **High** | Strictly separate `GET /healthz` (process liveness only, zero DB calls) from `GET /readyz` (short `PING` to PostgreSQL to remove pod from Service endpoints without restarting it). | Unit/integration test verifying `/healthz` returns `200` and `/readyz` returns `503` when PostgreSQL is stopped. |
| **R-10** | Security / Supply Chain | **Vulnerable base images, root containers, or leaked secrets** in repo/CI/images. | 2 | 5 | **10** | **High** | Multi-stage minimal image (`distroless`/`alpine`), non-root user, `readOnlyRootFilesystem: true`, `.env` gitignored, least-privilege GitHub Actions permissions, and Trivy scan blocking `CRITICAL` CVEs before push. | Automated CI (`Docker Build & Trivy Scan`) and CD (`release.yml` scans candidate image *before* pushing to GHCR). |
| **R-11** | Observability | **Blind spots during production incidents** (inability to correlate webhook ingestion with SQL latency and outbox delivery failures). | 3 | 3 | **9** | **Medium** | Structured JSON logs with `trace_id`, `incident_id`, `alert_fingerprint`, `severity`; OpenTelemetry propagation across HTTP → SQL → Outbox → Worker; Prometheus `/metrics` including `outbox_pending_count`. | End-to-end trace verification using a single `trace_id` from `POST /v1/alerts` to worker delivery (Phase 5). |

---

## Priority Action Summary

1. **Phase 1 (Immediate):** Mitigate **R-01**, **R-03**, and **R-07** via domain invariants, PostgreSQL constraints/partial unique index, CI migration validation, and concurrency integration tests.
2. **Phase 2:** Mitigate **R-08** and **R-09** via graceful shutdown, split `/healthz` & `/readyz`, and hardened minimal container image (**R-10**).
3. **Phase 3:** Mitigate **R-04** and **R-05** via Transactional Outbox + `FOR UPDATE SKIP LOCKED` worker.
4. **Phases 4–6:** Complete **R-02**, **R-06**, **R-10**, and **R-11** via Kubernetes PDB/NetworkPolicy, OpenTelemetry/Prometheus, HMAC auth, and rate limiting.
