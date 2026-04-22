# Analysis and Design — Domain-Driven Design Approach

> **Alternative to**: [`analysis-and-design.md`](analysis-and-design.md) (SOA/Erl approach).
> Choose **one** approach, not both. Use this if your team prefers discovering service boundaries through domain events rather than process decomposition.

**References:**
1. *Domain-Driven Design: Tackling Complexity in the Heart of Software* — Eric Evans
2. *Microservices Patterns: With Examples in Java* — Chris Richardson
3. *Bài tập — Phát triển phần mềm hướng dịch vụ* — Hung Dang (available in Vietnamese)

---

## Part 1 — Domain Discovery

### 1.1 Business Process Definition

- **Domain**: E-commerce Invoice Payment
- **Business Process**: Customer checkout and invoice payment — from the moment a customer confirms their cart until the order is paid, stock is deducted, and the customer receives confirmation.
- **Actors**: Customer, Order Clerk, Finance/Accounting (all services are internal to the project)
- **Scope**: Covers order placement, stock reservation, payment authorization and capture, invoice issuance, and post-payment notification. Does **not** cover shipping, returns, or refund disputes (handled by separate contexts).

**Process Diagram:**

```mermaid
flowchart LR
    A[Customer confirms cart] --> B[Order created]
    B --> CP{Customer profile found?}
    CP -->|No| ERR[Return 400 to frontend]
    CP -->|Yes| C{Stock available?}
    C -->|No| J[Order cancelled]
    C -->|Yes| D[Payment requested]
    D --> E{Payment OK?}
    E -->|Yes| F[Invoice issued]
    F --> G[Stock committed]
    G --> H[Customer notified]
    E -->|No| I[Stock released]
    I --> J
    J --> K[Customer notified of failure]
```

### 1.2 Existing Automation Systems

None — the process is currently performed manually. All services (Ordering, Payment, Inventory, Billing, Notification) are designed and built from scratch as part of this project. External providers such as real payment gateways are **simulated with stub services** to keep the project self-contained.

### 1.3 Non-Functional Requirements

| Requirement    | Description                                                                                                                             |
|----------------|-----------------------------------------------------------------------------------------------------------------------------------------|
| Performance    | Checkout-to-confirmation under 5 seconds at the 95th percentile. Payment authorization call must time out at 15 seconds with retry.     |
| Security       | No raw card data stored; the stub payment service only accepts tokenized references. All inter-service calls use idempotency keys on write operations. |
| Scalability    | Support 500 concurrent checkouts during flash sales; horizontal scale of Payment and Ordering contexts via stateless instances.         |
| Availability   | 99.9% uptime for the Payment context. Graceful degradation: if notification fails, payment must still succeed.                          |
| Consistency    | Eventual consistency across contexts is acceptable, but financial state (paid vs. unpaid) must never be lost. Saga state must be durable. |
| Auditability   | Every state transition on Order and Payment must be recorded for financial audit (append-only event log).                               |
| Observability  | Every request across service boundaries must carry a correlation ID traceable end-to-end. Metrics (latency, error rate, throughput) must be collectable per service. Logs must be aggregatable in a single view. No service should be a black box during a saga execution. |

---

## Part 2 — Strategic Domain-Driven Design

### 2.1 Event Storming — Domain Events

Events are listed in chronological order along the happy path, followed by failure-path events.

| #  | Domain Event           | Triggered By                  | Description                                                             |
|----|------------------------|-------------------------------|-------------------------------------------------------------------------|
| 0  | *(Query step)* CustomerProfileRead | Ordering context | Ordering reads customer profile and contact info before starting saga steps. **Not a state-changing domain event** — recorded here for event-storming completeness but does not alter domain state. The failure case (invalid customer ID) is the true domain event: see F0. |
| 1  | OrderPlaced            | Customer confirms cart        | A new order has been created in `Pending` state.                        |
| 2  | StockReserved          | Inventory context             | Requested items are soft-locked for this order.                         |
| 3  | PaymentRequested       | Ordering context              | Saga instructs Payment context to charge the customer.                  |
| 4  | PaymentAuthorized      | Payment context               | Payment service confirms the request is valid and funds are reserved. **Internal aggregate state only** — the external HTTP response collapses authorization and capture into a single 201 (`PaymentCaptured`); this event is not emitted as a separate observable HTTP event. |
| 5  | PaymentCaptured        | Payment context               | Funds have been moved from the customer to the merchant.                |
| 6  | InvoiceIssued          | Billing context               | A formal invoice document is generated and stored.                      |
| 7  | StockCommitted         | Inventory context             | Soft-locked items are permanently deducted from stock.                  |
| 8  | OrderConfirmed         | Ordering context              | Order transitions to `Paid` and is ready for fulfillment.               |
| 9  | CustomerNotified       | Notification context          | Confirmation email/SMS sent to the customer.                            |
| F0 | CustomerProfileNotFound | Customer context             | Customer ID is invalid or missing, so checkout is rejected early.       |
| Fx | StockReservationFailed | Inventory context             | Requested items could not be reserved (insufficient stock or invalid SKU); saga triggers order cancellation without payment. |
| F1 | PaymentFailed          | Payment context               | Payment declined by business rule, insufficient funds, or timeout.      |
| Fy | BillingFailed          | Billing context (compensation trigger) | Invoice could not be issued after payment was captured; saga triggers `PaymentRefunded` compensation then stock release. |
| F2 | StockReleased          | Inventory context (compensation) | Previously reserved stock is returned to available pool.             |
| F3 | OrderCancelled         | Ordering context (compensation) | Order transitions to `Cancelled`.                                     |
| F3b| CustomerFailureNotified | Notification context         | Cancellation/failure message sent to customer.                          |
| F4 | PaymentRefunded        | Payment context (compensation) | Captured funds are returned to the customer (rare, late-stage failure). |

### 2.2 Commands and Actors

| Command           | Actor               | Triggers Event(s)                       |
|-------------------|---------------------|-----------------------------------------|
| ReadCustomerProfile | Ordering Saga      | CustomerProfileRead *or* CustomerProfileNotFound |
| PlaceOrder        | Customer            | OrderPlaced                             |
| ReserveStock      | Ordering Saga       | StockReserved *or* StockReservationFailed |
| RequestPayment    | Ordering Saga       | PaymentRequested                        |
| AuthorizePayment  | Payment context     | PaymentAuthorized *or* PaymentFailed    |
| CapturePayment    | Payment context     | PaymentCaptured                         |
| IssueInvoice      | Ordering Saga       | InvoiceIssued                           |
| CommitStock       | Ordering Saga       | StockCommitted                          |
| ConfirmOrder      | Ordering Saga       | OrderConfirmed                          |
| NotifyCustomer    | Ordering Saga       | CustomerNotified                        |
| NotifyCustomerFailure | Ordering Saga    | CustomerFailureNotified                 |
| ReleaseStock      | Ordering Saga (compensation) | StockReleased                  |
| CancelOrder       | Ordering Saga (compensation) | OrderCancelled                 |
| RefundPayment     | Ordering Saga (compensation) | PaymentRefunded                |

### 2.3 Aggregates

| Aggregate     | Commands                                          | Domain Events                                       | Owned Data                                                            |
|---------------|---------------------------------------------------|-----------------------------------------------------|-----------------------------------------------------------------------|
| Order         | PlaceOrder, ConfirmOrder, CancelOrder             | OrderPlaced, OrderConfirmed, OrderCancelled         | orderId, customerId, lineItems, totalAmount, status, placedAt         |
| Payment       | AuthorizePayment, CapturePayment, RefundPayment   | PaymentAuthorized, PaymentCaptured, PaymentFailed, PaymentRefunded | paymentId, orderId, amount, gatewayRef, status, idempotencyKey |
| Invoice       | IssueInvoice                                      | InvoiceIssued                                       | invoiceId, orderId, issuedAt, taxBreakdown, pdfRef                    |
| StockItem     | ReserveStock, CommitStock, ReleaseStock           | StockReserved, StockCommitted, StockReleased        | sku, availableQty, reservedQty                                        |
| Customer      | (read-only in this flow)                          | —                                                   | customerId, contactInfo, preferences                                  |
| PaymentSaga *(Process Manager)* | Orchestration state — **not an Aggregate**. Coordinates cross-context saga steps without an ACID transaction boundary. Persists step history for crash-resume via a recovery worker. | SagaStarted, SagaStepCompleted, SagaCompensated | sagaId, orderId, currentStep, status, history |

**Invariants enforced by aggregates:**
- An `Order` cannot transition to `Paid` unless a corresponding `PaymentCaptured` event has been recorded.
- A `Payment` cannot be captured twice for the same `idempotencyKey`.
- `StockItem.reservedQty` can never exceed `availableQty`.
- An `Invoice` can only be issued once a `PaymentCaptured` event has been recorded for the associated `orderId`. It does **not** require the `Order` aggregate to be in `Paid` state — that transition happens after Billing responds, as the final saga step.

> **Aggregate vs. Process Manager:** A DDD Aggregate enforces business invariants within a single ACID transaction boundary. A **Process Manager** (also called Saga Orchestrator) coordinates multiple aggregates across time in response to events — it has no single transaction boundary and may span minutes or hours. `PaymentSaga` is a Process Manager: it cannot enforce its invariants in one transaction (the document itself states "there is no global ACID transaction"), it persists step-level state for crash-resume, and it drives — rather than owns — the Order, Payment, Invoice, and StockItem aggregates.

**PaymentSaga State Machine:**

```mermaid
stateDiagram-v2
    [*] --> STARTED : PlaceOrder accepted
    STARTED --> [*] : CustomerProfileNotFound (400, no order persisted)
    STARTED --> RESERVING_STOCK : Customer profile validated
    RESERVING_STOCK --> PROCESSING_PAYMENT : StockReserved
    RESERVING_STOCK --> CANCELLED : StockReservationFailed
    PROCESSING_PAYMENT --> ISSUING_INVOICE : PaymentCaptured
    PROCESSING_PAYMENT --> RELEASING_STOCK : PaymentFailed / circuit breaker OPEN → immediate compensation
    RELEASING_STOCK --> CANCELLED : StockReleased
    ISSUING_INVOICE --> COMMITTING_STOCK : InvoiceIssued
    ISSUING_INVOICE --> COMPENSATING_PAYMENT : BillingFailed
    COMPENSATING_PAYMENT --> RELEASING_STOCK : PaymentRefunded
    COMPENSATING_PAYMENT --> COMPENSATION_FAILED : RefundFailed
    COMMITTING_STOCK --> COMPLETED : StockCommitted + OrderConfirmed event produced
    CANCELLED --> [*] : OrderCancelled event produced
    COMPLETED --> [*]
    COMPENSATION_FAILED --> [*]
```

**Crash-recovery protocol:** The saga persists its `currentStep` and `status` to the Ordering DB after every state transition. A recovery worker polls for sagas in non-terminal states (`IN_PROGRESS`) that have not advanced within a timeout window, reads the last persisted step, and resumes execution using the same `Idempotency-Key` for the pending step (making the retry safe by construction). `COMPENSATION_FAILED` is a terminal state that requires manual intervention — it is logged at ERROR level with `sagaId`, `orderId`, and `amount`.

### 2.4 Bounded Contexts

| Bounded Context | Aggregates              | Responsibility                                                                       |
|-----------------|-------------------------|--------------------------------------------------------------------------------------|
| Ordering        | Order, PaymentSaga      | Owns the order lifecycle and orchestrates the payment saga across other contexts.    |
| Payment         | Payment                 | Handles payment authorization, capture, and refund using business rules.            |
| Billing         | Invoice                 | Generates and stores legal invoice documents; manages tax rules.                     |
| Inventory       | StockItem               | Tracks stock levels and manages soft reservations.                                   |
| Customer        | Customer                | Stores customer profile and contact details.                                         |
| Notification    | (stateless)             | Sends transactional emails and SMS based on events.                                  |

### 2.5 Context Map

```mermaid
graph LR
    Ordering[Ordering Context<br/>+ Payment Saga]
    Payment[Payment Context]
    Billing[Billing Context]
    Inventory[Inventory Context]
    Customer[Customer Context]
    Notification[Notification Context]

    Ordering -- "Customer/Supplier<br/>(commands)" --> Payment
    Ordering -- "Customer/Supplier<br/>(commands)" --> Inventory
    Ordering -- "Customer/Supplier<br/>(commands)" --> Billing
    Ordering -- "Conformist<br/>(read customer)" --> Customer
    Ordering -- "Published Language<br/>(events)" --> Notification
```

| Upstream      | Downstream    | Relationship Type                                                                                  |
|---------------|---------------|----------------------------------------------------------------------------------------------------|
| Ordering      | Payment       | Customer/Supplier — Ordering drives the saga, Payment fulfills capture commands.                   |
| Ordering      | Inventory     | Customer/Supplier — Ordering requests reservations; Inventory is the authority on stock.           |
| Ordering      | Billing       | Customer/Supplier — Ordering triggers invoice issuance after payment capture.                      |
| Customer      | Ordering      | Conformist — Ordering reads customer data as-is, without translation.                              |
| Ordering      | Notification  | Published Language — Ordering publishes domain events; Notification subscribes.                   |

---

## Part 3 — Service-Oriented Design

### 3.1 Uniform Contract Design

Full OpenAPI specs:
- [`docs/api-specs/ordering.yaml`](api-specs/ordering.yaml)
- [`docs/api-specs/payment.yaml`](api-specs/payment.yaml)
- [`docs/api-specs/inventory.yaml`](api-specs/inventory.yaml)
- [`docs/api-specs/billing.yaml`](api-specs/billing.yaml)
 - [`docs/api-specs/customer.yaml`](api-specs/customer.yaml)

**Ordering Service:**

| Endpoint                       | Method | Media Type       | Response Codes              |
|--------------------------------|--------|------------------|-----------------------------|
| `/orders`                      | POST   | application/json | 201, 400, 409, 422, 503     |
| `/orders/{orderId}`            | GET    | application/json | 200, 404                    |
| `/orders/{orderId}/cancel`     | POST   | application/json | 200, 404, 409               |
| `/orders/{orderId}/saga-state` | GET    | application/json | 200, 404                    |

**Payment Service:**

| Endpoint                        | Method | Media Type       | Response Codes                   |
|---------------------------------|--------|------------------|----------------------------------|
| `/payments`                     | POST   | application/json | 201, 400, 402, 409, 422, 503     |
| `/payments/{paymentId}`         | GET    | application/json | 200, 404                         |
| `/payments/{paymentId}/refund`  | POST   | application/json | 200, 404, 409, 422               |

Note: `POST /payments` requires an `Idempotency-Key` header. Duplicate keys return the original result with 200. For demo purposes, the Payment service approves amounts under a configurable threshold and declines the rest, simulating a real gateway's success/failure responses.

**Inventory Service:**

| Endpoint                                | Method | Media Type       | Response Codes              |
|-----------------------------------------|--------|------------------|-----------------------------|
| `/reservations`                         | POST   | application/json | 201, 400, 409, 422          |
| `/reservations/{reservationId}/commit`  | POST   | application/json | 200, 404, 409               |
| `/reservations/{reservationId}/release` | POST   | application/json | 200, 404                    |
| `/stock/{sku}`                          | GET    | application/json | 200, 404                    |

**Billing Service:**

| Endpoint                 | Method | Media Type       | Response Codes              |
|--------------------------|--------|------------------|-----------------------------|
| `/invoices`              | POST   | application/json | 201, 400, 409, 422          |
| `/invoices/{invoiceId}`  | GET    | application/pdf, application/json | 200, 404    |

**Customer Service:**

| Endpoint                 | Method | Media Type       | Response Codes |
|--------------------------|--------|------------------|----------------|
| `/customers/{customerId}`| GET    | application/json | 200, 404       |

### 3.2 Service Logic Design

**Ordering Service — Saga Orchestrator (happy path + compensation):**

```mermaid
flowchart TD
    A[POST /orders received] --> B{Validate payload<br/>& customer}
    B -->|Invalid| Z1[Return 400/422]
    B -->|Valid| C[Persist Order<br/>status=Pending]
    C --> D[Start PaymentSaga]
    D --> E[Call Inventory<br/>ReserveStock]
    E -->|Failure| F1[Cancel Order<br/>Return 409]
    E -->|Success| F[Call Payment<br/>AuthorizeAndCapture]
    F -->|Declined| G1[Release Stock<br/>Cancel Order<br/>Return 402]
    F -->|Timeout| G2[Retry with same<br/>Idempotency-Key]
    G2 -->|Still failing| G1
    F -->|Success| H[Call Billing<br/>IssueInvoice]
    H -->|Failure| H1[Refund Payment<br/>Release Stock<br/>Cancel Order]
    H -->|Success| I[Call Inventory<br/>CommitStock]
    I --> J[Update Order<br/>status=Paid]
    J --> K[Publish OrderConfirmed event]
    K --> L[Return 201 with order + invoice]
```

**Payment Service — Authorize and Capture:**

```mermaid
flowchart TD
    A[POST /payments received] --> B{Idempotency-Key<br/>already seen?}
    B -->|Yes| B1[Return stored result<br/>200]
    B -->|No| C{Validate amount<br/>& order reference}
    C -->|Invalid| Z1[Return 400/422]
    C -->|Valid| D[Persist Payment<br/>status=Pending]
    D --> E{Approval rule<br/>e.g. amount < threshold}
    E -->|Declined| F1[status=Failed<br/>Emit PaymentFailed<br/>Return 402]
    E -->|Approved| H[status=Captured<br/>Emit PaymentCaptured<br/>Return 201]
```

**Inventory Service — Reserve Stock:**

```mermaid
flowchart TD
    A[POST /reservations received] --> B{Validate SKUs<br/>& quantities}
    B -->|Invalid| Z1[Return 400/422]
    B -->|Valid| C[Lock StockItem rows]
    C --> D{availableQty - reservedQty<br/>>= requested?}
    D -->|No| E1[Return 409<br/>InsufficientStock]
    D -->|Yes| E[Increment reservedQty<br/>Create Reservation]
    E --> F[Emit StockReserved event]
    F --> G[Return 201<br/>with reservationId + TTL]
```

**Billing Service — Issue Invoice:**

```mermaid
flowchart TD
    A[POST /invoices received] --> B{PaymentCaptured exists<br/>for this orderId?}
    B -->|No| Z1[Return 409]
    B -->|Yes| C[Compute tax breakdown]
    C --> D[Generate invoice number<br/>sequential, gap-free]
    D --> E[Render PDF]
    E --> F[Persist Invoice aggregate]
    F --> G[Emit InvoiceIssued event]
    G --> H[Return 201 with invoiceId]
```

---

## Part 4 — Saga Pattern Notes

This design uses **orchestration-based saga** centered in the Ordering context. The key trade-offs:

- **Why orchestration over choreography**: the payment flow has a strict order, needs centralized timeout and retry control, and must return a synchronous result to the customer. An orchestrator makes the flow observable and debuggable.
- **Compensation ordering**: irreversible steps (notification, invoice PDF delivery) are pushed to the end of the saga so that earlier steps can be safely compensated.
- **Semantic lock**: stock is *reserved* rather than deducted during the saga window, preventing oversell without requiring distributed locks.
- **Idempotency**: every command carries an `Idempotency-Key` derived from `(sagaId, stepName)`. Retries are safe.
- **Saga state persistence**: the `PaymentSaga` aggregate is persisted after every step transition, so a crash mid-saga can be resumed by a recovery worker.
- **Isolation caveat**: because there is no global ACID transaction, readers in other contexts may briefly see an order as `Pending` while payment is in flight. This is acceptable given the business SLA.