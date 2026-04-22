# Design Decisions — Why We Built It This Way

This document explains the key architectural choices in this project and the trade-offs behind each one.
It is written for teammates who want to understand **why** things are the way they are — not just what they are.

---

## 1. Why Kafka is only used for Notification, not the full saga flow

### What we chose

Kafka is used for exactly one thing: Ordering publishes `OrderConfirmed` or `OrderCancelled`, and Notification consumes it to send an email. Every other service-to-service call (Inventory, Payment, Billing) is synchronous HTTP.

### What we could have done instead

We could have used Kafka for the entire flow — a pattern called **choreography**:

```
Ordering publishes OrderPlaced
  → Inventory consumes, reserves stock, publishes StockReserved
    → Payment consumes, charges, publishes PaymentCaptured
      → Billing consumes, issues invoice, publishes InvoiceIssued
        → Ordering consumes, marks order Paid
```

### Why we didn't

**The saga is strictly ordered and the client needs a synchronous answer.**

When a customer hits "Pay", they are waiting at a loading screen. They need to know immediately — within seconds — whether their order succeeded or was declined. An event-driven flow cannot give them that without additional infrastructure (polling endpoints, WebSockets, server-sent events). We gain complexity with no benefit for the user.

More critically, each step in our saga depends on the result of the previous one:

- We must know stock is reserved **before** charging the customer — otherwise we might charge for items we cannot deliver
- We must know payment succeeded **before** issuing an invoice
- We must know the invoice was issued **before** committing (permanently deducting) stock

With choreography, enforcing this order requires each service to wait for the right event before acting. That is fragile: if Inventory goes down after Payment publishes `PaymentCaptured`, the reservation is never released and stock is permanently locked. With orchestration, the Ordering saga explicitly calls each step and handles failures in one place.

**Compensation is also simpler with orchestration.** If payment fails, the saga calls `POST /reservations/{id}/release` directly. With choreography, Inventory would need to listen for `PaymentFailed` and react — but what if Inventory is slow to consume that event? What if it crashes? The reservation stays locked indefinitely, and you have no central place to reason about it.

**Notification is the exception because it meets all three conditions for async:**

1. Whether the email is sent does not affect the saga outcome — a failed email must never fail a payment
2. The client does not need to wait for the email
3. Kafka's durable log gives Notification free retry-on-failure: if it crashes, it resumes from the last committed offset and sends the email when it recovers

### The rule of thumb

Use **HTTP (sync)** when the saga needs the response to decide what to do next.
Use **Kafka (async)** when the outcome is a side-effect that should not block the main flow.

---

## 2. Why the PaymentSaga lives inside the Ordering service, not a separate service

### What we chose

The PaymentSaga process manager runs inside the Ordering service. Both the `Order` aggregate and the `PaymentSaga` state are stored in the same PostgreSQL database.

### What we could have done instead

We could have extracted the saga into its own microservice — a dedicated "workflow orchestrator" or "saga service" that coordinates Inventory, Payment, and Billing independently of Ordering.

### Why we didn't

**The saga and the Order aggregate must update together in a single local transaction.**

When `POST /orders` arrives, two things must happen atomically:

```
BEGIN transaction
  INSERT INTO orders (status = Pending)
  INSERT INTO payment_sagas (step = STARTED)
COMMIT
```

If these were in separate services, creating an order and starting its saga would require a distributed write across two services — which is exactly the kind of problem the saga pattern exists to solve. You would need a meta-saga to coordinate the original saga.

**The saga is not a bounded context.** It has no domain model of its own. It exists to coordinate on behalf of the Ordering context. A separate saga service would have no natural home for its data and would introduce a new network hop on every saga step:

```
Without separation:   Client → Gateway → Ordering (saga lives here) → Payment
With separation:      Client → Gateway → Ordering → Saga Service → Payment
```

That extra hop means an extra failure mode, extra latency, and extra operational complexity — for no domain benefit.

**A separate saga service makes sense when:**

- Multiple bounded contexts share the same saga (e.g. both Ordering and Returns trigger the same payment flow)
- The orchestration logic is reused across many domains — a generic workflow engine
- Sagas run for days or weeks with human approval steps

None of these apply here. Our saga runs in under 5 seconds, is owned entirely by Ordering, and is not shared with any other context.

### The consequence of this choice

The saga state is crash-safe because each step update is a local DB write. If the Ordering service crashes mid-saga, the recovery worker reads the last committed step from the `payment_sagas` table and resumes from there — no coordination with any other service needed.

---

## 3. Why we have both `OrderConfirmed` and `OrderCancelled`

### What we chose

The `ordering.events` Kafka topic carries two event types: `OrderConfirmed` (happy path) and `OrderCancelled` (compensation). Notification handles both and sends different emails for each.

### What we could have done instead

We could only produce `OrderConfirmed` — the business process states the goal is a paid order, so only model the success case. Cancellations could be handled silently (no customer notification).

### Why we didn't

**The business process defines the goal, not all the outcomes.**

The goal is a paid order — but payment can fail, stock can run out, and billing can fail after payment is captured. When any of these happen, three things must still occur:

1. Reserved stock must be released — otherwise it is permanently locked and unsellable
2. The customer must be informed — they triggered a checkout and need to know why it did not complete
3. The system must reach a clean terminal state — an order stuck in `Pending` is a data integrity problem

Notification is decoupled from the saga via Kafka. It cannot receive a direct HTTP call from the compensation path — it only listens to events. So `OrderCancelled` is the only mechanism to tell Notification "send the failure email."

**Notification treats `reason` as the signal for which template to render:**

```
reason = PaymentDeclined   → "Your payment was declined. Please try again."
reason = InsufficientStock → "Sorry, items in your order are out of stock."
reason = BillingFailed     → "Your payment was refunded. Please contact support."
```

**Why we do NOT produce `OrderCancelled` before the refund succeeds.**

In the Billing failure compensation path, Ordering must refund the payment before publishing `OrderCancelled`. If we published the event first, Notification would send "your order was cancelled" to a customer who is still charged — a financial and trust problem. The event is only produced after both the refund and stock release succeed.

---

## 4. Why saga state lives in the Ordering database, not a shared store

### What we chose

Saga state (`sagaId`, `currentStep`, `status`, `history`) is persisted to the Ordering service's own PostgreSQL database — the same database that holds the `Order` aggregate.

### What we could have done instead

We could have stored saga state in a shared external store — Redis, a dedicated saga database, or a workflow engine like Temporal or Conductor.

### Why we didn't

**Colocation with Order enables a single local transaction.**

The most critical write in the saga is the first one: creating an order and starting the saga at the same time. If these are in the same DB, this is one `BEGIN/COMMIT`. If they are in different stores, creating an order but failing to start the saga (or vice versa) leaves the system in an inconsistent state that requires manual cleanup.

**Per-step updates are also local writes.** After each saga step completes, Ordering writes the new step to its own DB before making the next HTTP call. If the service crashes after the write but before the next call, the recovery worker reads `currentStep` and resumes. This works because the step state is durable in the same DB as the order — no external coordination.

**A shared store (e.g. Redis) introduces a new failure mode:** if the shared store is unavailable, the saga cannot advance or recover. The Ordering DB is already a dependency — adding another one increases the blast radius of failures.

**When a dedicated workflow engine makes sense:**

| Condition | Use case |
|-----------|----------|
| Sagas run for days or weeks | Human approval workflows |
| Many saga types across many services | Platform-level orchestration (e.g. Temporal) |
| Saga state is queried by multiple services | Shared visibility across teams |

Our saga runs in under 5 seconds, is owned entirely by Ordering, and its state is only queried by Ordering itself (and exposed via `GET /orders/{id}/saga-state`). A dedicated store would add operational overhead with no benefit at this scale.

---

## 5. Why we use an orchestration saga, not choreography

This is covered in detail in §1, but the summary is:

| | Orchestration (our choice) | Choreography (alternative) |
|-|---------------------------|---------------------------|
| **Flow visibility** | Saga state machine in one place | Distributed across event handlers |
| **Compensation** | Orchestrator calls each step explicitly | Each service must react to failure events |
| **Synchronous response** | Natural — orchestrator waits for each step | Requires polling or WebSockets |
| **Debugging** | Read PaymentSaga state machine | Follow events across multiple topics |
| **New subscriber** | No change to saga | May need new events, topics, or handlers |

Orchestration makes the checkout flow **observable and debuggable** — a key NFR. An orchestrator makes the flow a first-class citizen that can be visualised, monitored, and traced.

---

## 6. Why circuit breaker only in Ordering, not in other services

### What we chose

The circuit breaker (`gobreaker`) wraps only the Ordering service's HTTP client calls to Payment and Inventory. No other service has a circuit breaker.

### Why

**Only Ordering makes outbound HTTP calls.** Payment, Inventory, Billing, and Customer are passive responders — they receive requests and reply, but they never call other services. You cannot have a cascade failure from a passive service.

The circuit breaker protects against one specific scenario: Payment or Inventory is slow or down, causing the Ordering saga to hang with an open HTTP connection. Without a breaker, a slow Payment service could exhaust Ordering's connection pool and make Ordering unresponsive to all incoming requests — a cascade failure.

With the breaker, after 5 consecutive failures the circuit opens and Ordering immediately triggers compensation and returns `503` — fast, predictable, and recoverable.

---

## 7. Why we use a database per service

Each bounded context owns its own database: Ordering for orders and saga state, Payment for payments and idempotency keys, Inventory for stock and reservations, Billing for invoices, and Customer for profiles.

This follows the bounded contexts defined in the DDD analysis. A shared database would create hidden coupling through foreign keys and make it hard to evolve schemas independently. With database-per-service, each team controls its own schema, invariants stay local to aggregates, and cross-context interactions are always explicit through APIs.

---

## 8. Why observability is centralized

All services emit telemetry to a shared OpenTelemetry collector, which then feeds Prometheus (metrics) and Jaeger (traces), with Grafana as the common UI. Kong adds a correlation ID at the edge and that ID flows through the saga calls.

Centralizing observability this way makes the saga debuggable in practice: a single trace shows the whole flow across Ordering, Inventory, Payment, Billing, and Notification. It also avoids per-service bespoke logging setups and keeps the non-functional observability requirements satisfied with one consistent stack.

---

## Summary

| Decision | We chose | We rejected | Key reason |
|----------|----------|-------------|-----------|
| Saga ↔ services | HTTP (sync) | Kafka choreography | Strict step order + synchronous client response |
| Notification | Kafka (async) | Sync HTTP call in saga | Failure must not affect payment; free retry via offset |
| Saga location | Inside Ordering | Separate service | Shared local transaction with Order aggregate |
| Saga state storage | Ordering DB | Redis / external store | Colocation enables single-transaction step updates |
| Saga style | Orchestration | Choreography | Observable, debuggable, compensatable in one place |
| Circuit breaker | Ordering only | All services | Only Ordering makes outbound calls; others are passive |
| Both event types | OrderConfirmed + OrderCancelled | Success only | Customer must be notified of failure; stock must be released |
| Data ownership | Database per service | Shared database | Keeps bounded contexts isolated and schemas independently evolvable |
| Observability | Shared OTel + Prometheus/Jaeger/Grafana | Ad-hoc logs per service | End-to-end traces and consistent metrics across the saga |
