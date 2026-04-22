# Deep Dive Trace: about-the-design-and

## Observed Result

A microservices university project has detailed design documentation (DDD analysis, architecture doc, OpenAPI specs) but all 6 service implementations are health-endpoint stubs. The question is whether the design and architecture documents are internally consistent, architecturally coherent, and complete enough to guide implementation.

---

## Ranked Hypotheses

| Rank | Hypothesis | Confidence | Evidence Strength | Why it leads |
|------|------------|------------|-------------------|--------------|
| 1 | Design is well-structured for the happy path and primary compensation, but has three distinct categories of gaps: DDD classification errors, a hollow pattern selection (circuit breaker), and OpenAPI specs that are incomplete relative to the DDD contract table | High | Strong — direct cross-artifact comparison | Multiple concrete, verifiable contradictions found across documents and specs |
| 2 | Design is substantially correct with only minor labelling imprecision | Low | Weak | Contradicted by port inconsistency, 5 missing spec endpoints, PaymentSaga misclassification, and circuit breaker absence |
| 3 | Design is fundamentally incomplete and cannot guide implementation | Low | Weak | Happy path and primary compensation are both fully specified; gaps are additive edge cases and classification issues |

---

## Evidence Summary by Hypothesis

### Lane 1 — DDD Model Correctness (Confidence: Low-Medium)
**FOR:** Aggregate boundaries respect one-transaction-per-aggregate; invariants are enforceable within single aggregate boundaries (except Invoice/PaymentCaptured cross-aggregate check, which is handled correctly by query); compensation events F1–F4 are present; idempotency keys are tied correctly to `(sagaId, stepName)`; context map power dynamics are correct.

**AGAINST:**
1. `CustomerProfileRead` (event #0) is a query, not a state-changing domain event
2. `PaymentSaga` is misclassified as an Aggregate — it is a Process Manager; the document itself contradicts this by stating "no global ACID transaction" and describing crash-resume behaviour that only a process manager has
3. Context map table inverts upstream/downstream columns for the Customer/Ordering Conformist relationship (diagram is correct; table is wrong)
4. `StockReservationFailed` is referenced in the Commands table but absent from the Domain Events table
5. `PaymentAuthorized` and `PaymentCaptured` are two separate events in the model but Payment service does a single authorize-and-capture — `PaymentAuthorized` is never emitted as a distinct event
6. `BillingFailed` has no domain event definition anywhere

### Lane 2 — Architectural Pattern Coherence (Confidence: Low-Medium)
**FOR:** Saga orchestration design is solid (timeout + retry + compensation all specified); idempotency key derivation scheme is principled and consistently described; OTel stack (Collector → Jaeger + Prometheus → Grafana) is internally consistent with no contradictions at the architectural level; Kong correctly exposes only 3 of 6 services with specific justification; database-per-service is fully enforced.

**AGAINST:**
1. **Circuit breaker is selected (✅ in pattern table) but has zero design content** — no library, no thresholds, no state machine, no interaction with saga compensation; every other selected pattern has a corresponding design artifact; circuit breaker has only one sentence
2. Idempotency is claimed universal ("every write command") but the Inventory and Billing service flowcharts do not model the idempotency-key-lookup guard; only Payment's flowchart does
3. One sentence in §3 Observability Communication contradicts the OTLP push model by saying "OTel Collector scrapes each service's `/metrics` endpoint" — the dominant description (env vars, component table) correctly says services push via OTLP; the contradicting sentence is a wording error
4. CustomerProfileNotFound (F0) path not shown in any compensation sequence diagram
5. Billing-failure compensation (H1 branch) has no sequence diagram — only the payment-declined path does

### Lane 3 — Design Completeness (Confidence: Low)
**FOR:** All 7 NFRs are addressed by at least one architectural decision; Kafka dedup is fully designed; happy path is complete across all representation layers; primary compensation is complete.

**AGAINST (Tier-1 — direct contract violations):**
1. `POST /payments/{paymentId}/refund` in DDD contract table → **absent from `payment.yaml`**
2. `POST /orders/{orderId}/cancel` in DDD contract table → **absent from `ordering.yaml`**
3. `GET /orders/{orderId}/saga-state` in DDD contract table → **absent from `ordering.yaml`**
4. `GET /payments/{paymentId}` in DDD contract table → **absent from `payment.yaml`**
5. `GET /stock/{sku}` in DDD contract table → **absent from `inventory.yaml`**
6. **Ordering port contradiction**: architecture.md §2 says port 5001; `ordering.yaml` server URL says port 5000
7. `OrderCancelled` Kafka event has no JSON Schema file (only `order-confirmed.schema.json` exists)
8. Saga recovery worker is referenced ("resumed by a recovery worker") but never specified

---

## Evidence Against / Missing Evidence

- Circuit breaker: no library named, no threshold, no state machine, no interaction spec with compensation
- F4 (PaymentRefunded): refund endpoint missing from spec; no sequence diagram for Billing failure trigger; no spec for what happens if the refund itself fails
- Saga recovery worker: mentioned but not designed (no trigger, no polling interval, no saga state transition for `SagaStep=PaymentRetrying`)
- `OrderCancelled` schema: referenced in compensation sequence diagram but no `.schema.json` artifact
- F0 handling: named as domain event but no architecture-level handling for what state Order is left in if Customer returns 404

---

## Per-Lane Critical Unknowns

- **Lane 1 (DDD model correctness):** Whether the PaymentSaga process manager has a formal state machine diagram and a crash-recovery/resume specification anywhere. The document asserts durability ("persisted after every step transition") but the recovery mechanism is unspecified — meaning the most important resilience property of the orchestration pattern has no verifiable design artifact.
- **Lane 2 (Architectural pattern coherence):** Whether the circuit breaker is actually designed (library, thresholds, saga interaction) or is genuinely a hollow selection. This determines whether the pattern table accurately represents the architecture or includes an unimplemented selection.
- **Lane 3 (Design completeness):** Whether the PaymentRefunded (F4) compensation path — the only path involving reversal of captured funds — is designed anywhere outside of its single flowchart label. The refund endpoint is absent from the spec, there is no sequence diagram for the Billing-failure trigger, and no specification exists for refund failure handling.

---

## Rebuttal Round

**Best rebuttal to the leading hypothesis:**
- Circuit breaker could be argued as an "implementation detail" rather than a design-level concern, since the pattern table is a selection artifact not a design specification
- Missing OpenAPI endpoints could be argued as deliberate scope management (spec-first means specs represent the agreed floor, not the ceiling)
- PaymentSaga-as-aggregate could be argued as loose terminology for a university assignment, not a structural mistake

**Why leader held:**
- The architecture doc explicitly frames itself as a design artifact ("design the deployment architecture"); every other selected pattern has a design section — asymmetry is textual evidence
- The DDD §3.1 is titled "Uniform Contract Design" and explicitly lists endpoints as commitments, not aspirations; by the document's own spec-first rule, missing endpoints are contract violations
- The PaymentSaga-as-aggregate label creates a textual contradiction within the same document (aggregate = ACID transaction; the doc says "no global ACID transaction")

---

## Convergence / Separation Notes

- Gaps in Lane 3 (missing spec endpoints) converge on a single root cause: the OpenAPI specs were written for the happy path but not updated to match the full DDD contract table. This is one root cause producing 5 specific gaps.
- Lane 1 violations 4 and 6 (`StockReservationFailed` and `BillingFailed` missing from event table) converge: failure-path events are incompletely covered in the event storming output.
- Lane 2 circuit breaker gap and Lane 1 PaymentSaga process-manager gap are independent — different pattern categories, different root causes.

---

## Most Likely Explanation

The design is **well-structured for the happy path and primary (payment-declined) compensation**, with all 7 NFRs addressed and the Kafka/observability subsystems thoughtfully specified. However, the design has **three distinct, verifiable gap categories**:

1. **DDD classification errors**: PaymentSaga misclassified as Aggregate (should be Process Manager); CustomerProfileRead listed as domain event (is a query); context map table inverts upstream/downstream for Conformist relationship; 2 failure-path domain events missing from event storming table
2. **Hollow pattern selection**: Circuit breaker is ✅ selected with a one-sentence justification but has zero design content — no library, no thresholds, no saga interaction model
3. **Spec-first violated by its own standard**: 5 endpoints in the DDD contract table are absent from the authoritative OpenAPI spec files; the PaymentRefunded (F4) compensation path has no spec vehicle; Ordering port is 5001 in architecture doc and 5000 in the spec

The highest-consequence gap is the **PaymentRefunded (F4) path**: the only compensation for a late-stage failure (post-payment-capture, post-Billing-failure) involves reversing a real financial transaction, but the refund endpoint is absent from the spec, there is no sequence diagram for this trigger, and refund-failure handling is unspecified.

---

## Critical Unknown

**The PaymentRefunded (F4) compensation path.** This is the highest-consequence missing design artifact: a captured payment that cannot be refunded due to missing spec, missing sequence diagram, and missing refund-failure handling leaves a customer charged with no order. It is also the least recoverable scenario — all other gaps are recoverable at runtime, but a failed refund on a cancelled order is not.

---

## Recommended Discriminating Probe

Add `POST /payments/{paymentId}/refund` to `payment.yaml` with idempotency header, request body, and response codes matching the DDD table. Then check whether a corresponding sequence diagram for the Billing-failure compensation path and a refund-failure fallback specification are also added. If all three appear, the F4 gap is closed. If only the spec entry is added, the path is still under-designed.
