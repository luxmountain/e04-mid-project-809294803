# Deep Dive Spec: Design & Architecture Fixes

**Interview ID:** dd-arch-001  
**Generated:** 2026-04-09  
**Ambiguity at crystallization:** 16%

---

## Goal

Fix all identified gaps in the design and architecture documentation so that the docs are internally consistent, DDD-correct, and complete enough to serve as the authoritative guide for implementation. All changes are doc-only — no implementation code.

---

## Constraints

- **Docs only** — no changes to service source code
- **All gaps must be fixed** — user selected all 4 remaining gap categories in addition to the 3 critical items
- Files in scope: `docs/analysis-and-design-ddd.md`, `docs/architecture.md`, `docs/api-specs/ordering.yaml`, `docs/api-specs/payment.yaml`, `docs/api-specs/inventory.yaml`, `docs/api-specs/events/order-cancelled.schema.json` (new file)

---

## Non-Goals

- Implementation of any service (all services remain stubs)
- Changes to `docker-compose.yml`, `gateway/kong.yml`, or any Dockerfile
- Adding Loki, CQRS, or any new architectural pattern not already selected

---

## Acceptance Criteria

### AC1 — PaymentSaga reclassified as Process Manager
- [ ] The aggregates table row for `PaymentSaga` is relabelled "PaymentSaga (Process Manager)" with a note explaining the distinction from Aggregate
- [ ] A new Mermaid state machine diagram is added to DDD §2.3 or §4 showing step-level states: `STARTED → RESERVING_STOCK → PROCESSING_PAYMENT → ISSUING_INVOICE → COMMITTING_STOCK → COMPLETED` with compensation branches: `RELEASING_STOCK → CANCELLED` and `COMPENSATING_PAYMENT → RELEASING_STOCK → CANCELLED`
- [ ] The crash-recovery protocol is documented: recovery worker reads last persisted saga state and resumes from the current step using the same idempotency key

### AC2 — Circuit breaker design section added
- [ ] A "Circuit Breaker Design" subsection is added to `architecture.md` §3 (Communication) or §1 (Pattern Selection expanded)
- [ ] Specifies: Go library `gobreaker` wraps Ordering's HTTP client calls to Payment and Inventory (the two blocking services)
- [ ] Specifies thresholds: 5 consecutive failures → OPEN; 30-second timeout → HALF-OPEN; 1 success → CLOSED
- [ ] Specifies saga behaviour when breaker is OPEN: treat as immediate failure → trigger compensation (release stock if reserved, cancel order) → return 503 to client. No waiting.

### AC3 — F4 PaymentRefunded full path designed
- [ ] `POST /payments/{paymentId}/refund` added to `payment.yaml` with: required `Idempotency-Key` header, request body (`orderId`, `amount`, `currency`), response codes 200 (refunded), 404 (payment not found), 409 (already refunded), 422 (validation error)
- [ ] A new Mermaid sequence diagram added to `architecture.md` §4 for the Billing-failure compensation path: Ordering detects Billing 4xx/5xx → calls `POST /payments/{id}/refund` → calls `POST /reservations/{id}/release` → updates Order to CANCELLED
- [ ] Refund-failure handling documented: if refund call fails, Ordering logs a `COMPENSATION_FAILED` saga state, does NOT commit the Kafka offset, retries with same idempotency key on next recovery poll. A `COMPENSATION_FAILED` saga state requires manual intervention (logged at ERROR level with sagaId, orderId, amount).

### AC4 — DDD event table gaps fixed
- [ ] `StockReservationFailed` added to the domain events table (§2.1) as failure event Fx: "Triggered By: Inventory context (on insufficient stock). Description: Requested items could not be reserved; saga triggers order cancellation."
- [ ] `BillingFailed` added to the domain events table as failure event Fy: "Triggered By: Billing context. Description: Invoice could not be issued; saga triggers payment refund and stock release."
- [ ] `CustomerProfileRead` (event #0) is either removed from the events table or relabelled as "(Query step — not a domain event)" with an explanatory note
- [ ] A note is added to `PaymentAuthorized` (event #4) clarifying it is an internal Payment aggregate state; the external HTTP response collapses authorization and capture into a single 201, so this event is not emitted as a separate observable event

### AC5 — Context map table corrected
- [ ] The context map table row for Customer/Ordering is corrected: Upstream = Customer, Downstream = Ordering, Relationship = Conformist

### AC6 — Port aligned
- [ ] `ordering.yaml` server URL updated from `http://ordering:5000` to `http://ordering:5001` to match `architecture.md` §2 and `docker-compose.yml`

### AC7 — OrderCancelled schema added
- [ ] `docs/api-specs/events/order-cancelled.schema.json` created with the same structure as `order-confirmed.schema.json`: `eventId` (UUID), `eventType` (enum: "OrderCancelled"), `occurredAt` (ISO 8601), `orderId`, `customerId`, `reason` (string: e.g. "PaymentDeclined", "InsufficientStock", "BillingFailed"), `currency`

### AC8 — Missing OpenAPI endpoints added
- [ ] `POST /orders/{orderId}/cancel` added to `ordering.yaml` (200, 404, 409)
- [ ] `GET /orders/{orderId}/saga-state` added to `ordering.yaml` (200, 404) returning current saga step and status
- [ ] `GET /payments/{paymentId}` added to `payment.yaml` (200, 404)
- [ ] `GET /stock/{sku}` added to `inventory.yaml` (200, 404) returning `availableQty` and `reservedQty`

---

## Assumptions Exposed

- Port 5001 (from `architecture.md`) is the authoritative port for Ordering; `ordering.yaml` is wrong and must be updated
- `gobreaker` is appropriate for the Go circuit breaker; no equivalent is needed in Java services since they are passive responders that make no outbound calls
- The `COMPENSATION_FAILED` saga state is a terminal state requiring human intervention for the university demo (no automated recovery beyond retry)
- `OrderCancelled` and `OrderConfirmed` share the same Kafka topic (`ordering.events`), differentiated by `eventType` field
- The `BillingFailed` domain event is internal to the Billing aggregate; the external signal is the 4xx HTTP response received by the Ordering saga

---

## Technical Context

<trace-context>
All 6 services are health-endpoint stubs. The design lives in:
- docs/analysis-and-design-ddd.md — DDD analysis, event storming, aggregates, context map, service logic flowcharts
- docs/architecture.md — pattern selection, components, communication, diagrams, deployment
- docs/api-specs/*.yaml — OpenAPI 3.1 contracts per service
- docs/api-specs/events/ — Kafka event JSON schemas

Three gap categories found by trace:
1. DDD classification: PaymentSaga as Aggregate (should be Process Manager), CustomerProfileRead as event (is a query), context map table upstream/downstream inversion, 2 failure events missing
2. Hollow pattern: circuit breaker selected but not designed
3. Spec completeness: 5 endpoints missing, port 5000 vs 5001, no OrderCancelled schema
</trace-context>

---

## Ontology

| Term | Definition |
|------|------------|
| Process Manager | A DDD construct that coordinates multiple aggregates across time in response to events. Has no ACID transaction boundary. Persists its own state (step history, current step) across steps. Distinguished from Aggregate (which enforces invariants within a single transaction). |
| PaymentSaga | The Process Manager in the Ordering context that coordinates the checkout flow across Inventory, Payment, and Billing. Persists step-level state (STARTED, RESERVING_STOCK, etc.) to enable crash recovery. |
| Circuit Breaker (OPEN state) | When the breaker is OPEN, the Ordering saga treats any call attempt to the wrapped service as an immediate failure and triggers compensation. No waiting. |
| COMPENSATION_FAILED | Terminal saga state when a compensation step itself fails (e.g. refund call fails). Requires manual intervention. Logged at ERROR level. |
| F4 (PaymentRefunded) | The late-stage compensation triggered when Billing fails after Payment is already captured. Highest-consequence path because it involves reversing a real financial transaction. |

---

## Trace Findings

**Most likely explanation from trace:** Design is well-structured for happy path and primary compensation but has 3 verifiable gap categories (DDD classification errors, hollow circuit breaker, 5 missing OpenAPI endpoints). Highest-consequence gap: F4 PaymentRefunded has no spec entry, no sequence diagram, no refund-failure handling.

**Per-lane critical unknowns resolved:**
- Lane 1 (PaymentSaga recovery): Resolved → step-level state machine with crash-resume from last persisted state
- Lane 2 (Circuit breaker design): Resolved → gobreaker in Go Ordering service, 5-failure threshold, OPEN → immediate compensation → 503
- Lane 3 (F4 full path): Resolved → full spec + sequence diagram + COMPENSATION_FAILED terminal state

**Evidence that shaped the interview:**
- PaymentSaga-as-aggregate creates textual self-contradiction with "no global ACID transaction" statement in same document
- All 5 missing endpoints are in the DDD §3.1 Uniform Contract Design table, making them spec-first commitments not aspirational items
- Port 5000 (ordering.yaml) vs 5001 (architecture.md) is a direct contradiction between two primary artifacts

---

## Interview Transcript Summary

| Round | Question | Answer |
|-------|----------|--------|
| 1 | PaymentSaga reclassification | Reclassify + add step-level state machine diagram |
| 2 | Circuit breaker design | Add design section (library + thresholds + immediate compensation on OPEN) |
| 3 | F4 refund path completeness | Full design: spec + sequence diagram + refund-failure handling |
| 4 | Remaining gaps scope | All 4 categories selected (event table, context map, port+schema, OpenAPI endpoints) |
| 5 | Circuit breaker OPEN behaviour | Immediate compensation → 503 |
| 6 | Saga state machine granularity | Step-level states |
