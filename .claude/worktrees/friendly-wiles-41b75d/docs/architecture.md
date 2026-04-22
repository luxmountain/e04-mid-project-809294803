# System Architecture

> This document is completed **after** [Analysis and Design](analysis-and-design-ddd.md).
> Based on the Service Candidates and Non-Functional Requirements identified there, select appropriate architecture patterns and design the deployment architecture.

**References:**
1. *Service-Oriented Architecture: Analysis and Design for Services and Microservices* — Thomas Erl (2nd Edition)
2. *Microservices Patterns: With Examples in Java* — Chris Richardson
3. *Bài tập — Phát triển phần mềm hướng dịch vụ* — Hung Dang (available in Vietnamese)

---

## 1. Pattern Selection

| Pattern | Selected? | Business/Technical Justification |
|---------|-----------|----------------------------------|
| API Gateway | ✅ Yes (Kong) | Single entry point for the frontend across our polyglot service stack (Java, Go, Python). Centralizes CORS, rate limiting, correlation IDs, and request logging so each service only handles business logic. Kong was chosen specifically over lighter alternatives because its declarative DB-less config keeps the entire edge topology in a single readable `kong.yml` file, and its built-in `correlation-id` plugin supports saga tracing across bounded contexts. |
| Database per Service | ✅ Yes | Each bounded context (Ordering, Payment, Inventory, Billing, Customer) owns its schema. Enforces loose coupling, lets each service evolve its data model independently, and aligns with the DDD aggregate boundaries from the analysis document. |
| Shared Database | ❌ No | Would break bounded context isolation and create hidden coupling through foreign keys. Explicitly rejected. |
| Saga (Orchestration) | ✅ Yes | The checkout flow spans Ordering → Inventory → Payment → Billing with compensation paths. A central orchestrator in the Ordering context manages the saga state, retries, and compensations. Orchestration was chosen over choreography because the flow is strictly ordered and must return a synchronous result to the customer. |
| Event-driven / Message Queue | ✅ Yes (Kafka) | Used for fire-and-forget integration events such as `OrderConfirmed` → Notification. Keeps Notification decoupled from the critical path so a notification failure cannot fail a payment. Kafka was chosen over lighter brokers because its durable, replayable log lets Notification catch up after downtime without losing events, and it doubles as an audit trail for financial events — a useful property given the auditability NFR. |
| CQRS | ❌ No | The project scope is limited to the checkout and payment flow, where reads and writes are roughly balanced per transaction. CQRS would only pay off if we added product browsing, order history views, or reporting dashboards — none of which are in scope. Introducing separate read models now would add synchronization complexity with no query performance problem to solve. |
| Circuit Breaker | ✅ Yes | Protects the Ordering saga from cascading failures when Payment or Inventory is slow or down. Fails fast and triggers compensation instead of hanging the checkout request. |
| Service Registry / Discovery | ❌ No | Docker Compose provides DNS-based service discovery out of the box (`http://payment:5002`). A dedicated registry like Consul or Eureka adds operational complexity with no benefit at this scale. |
| Idempotency Keys | ✅ Yes | Every write command between services carries an `Idempotency-Key` header derived from `(sagaId, stepName)`. Makes retries safe and prevents double-charging or double-reserving stock. |
| Health Check API | ✅ Yes | Each service exposes `/health` so Docker Compose and the Gateway can detect unhealthy instances and so the demo script can wait for readiness on startup. |
| Observability (OTel + Jaeger) | ✅ Yes | For this demo we only need end-to-end request tracing. OpenTelemetry is the instrumentation standard across all three languages (Go, Java, Python), and Jaeger (all-in-one, DB-less) visualises distributed traces without requiring a separate storage backend. Kong injects `X-Correlation-ID`; OTel maps this to W3C `traceparent` so every saga step is stitched into one trace. Metrics dashboards are intentionally deferred to keep the demo stack lighter. |

---

## 2. System Components

| Component         | Responsibility                                                                                     | Tech Stack                        | Port  |
|-------------------|----------------------------------------------------------------------------------------------------|-----------------------------------|-------|
| **Frontend**      | Checkout UI — product browsing, cart, payment form, order confirmation screen.                     | React + Vite                      | 3000  |
| **API Gateway**   | Routes external requests to internal services. Handles CORS, rate limiting, correlation IDs, and request logging via plugins. Runs in **DB-less mode** with declarative config mounted from `gateway/kong.yml`. | Kong 3.x (OSS)                    | 8080 (proxy), 8001 (admin) |
| **Ordering Service** | Owns Order aggregate and the PaymentSaga orchestrator. Entry point for `POST /orders`.         | Go + Chi                          | 5001  |
| **Payment Service**  | Owns Payment aggregate. Simulates gateway behavior with a configurable approval rule.           | Java + Spring Boot                | 5002  |
| **Inventory Service** | Owns StockItem aggregate. Manages soft reservations (reserve / commit / release).              | Java + Spring Boot                | 5003  |
| **Billing Service**   | Owns Invoice aggregate. Generates invoice records after payment capture.                       | Java + Spring Boot                | 5004  |
| **Customer Service**  | Owns Customer aggregate. Read-mostly in this flow.                                              | Java + Spring Boot                | 5005  |
| **Notification Service** | Consumes `OrderConfirmed` and `OrderCancelled` events from Kafka and sends confirmation or failure emails via SMTP to a configured recipient address. Deduplicates on `eventId` to handle Kafka at-least-once redelivery. | Python + FastAPI + `aiosmtplib`   | 5006  |
| **Message Broker**   | Transports integration events between Ordering and Notification. Uses KRaft mode (no ZooKeeper) to simplify the local setup. | Apache Kafka                      | 9092  |
| **Database — Ordering**  | Persists orders and saga state.                                                              | PostgreSQL                        | 5432  |
| **Database — Payment**   | Persists payments and idempotency keys.                                                      | PostgreSQL                        | 5433  |
| **Database — Inventory** | Persists stock items and reservations.                                                       | PostgreSQL                        | 5434  |
| **Database — Billing**   | Persists invoices.                                                                           | PostgreSQL                        | 5435  |
| **Database — Customer**  | Persists customer profiles.                                                                  | PostgreSQL                        | 5436  |
| **OTel Collector**       | Receives spans from all services via OTLP/HTTP and forwards traces to Jaeger. Single aggregation point so services are decoupled from backend choices. | OpenTelemetry Collector (contrib) | 4318 (HTTP) |
| **Jaeger**               | Stores and visualises distributed traces. All-in-one image (no separate storage backend). Exposes trace search and the saga waterfall view. | Jaeger all-in-one                 | 16686 (UI), 14268 (ingest) |

> **Note on polyglot stack and team assignment:** Our three-person team has one Go/Python developer and two Java developers, so the service-language split reflects team composition as much as technical fit. The Java majority owns Payment, Inventory, Billing, and Customer — four services with clean passive-responder contracts that can be developed in parallel with minimal cross-service coordination. The Go/Python developer owns Ordering (Go, saga orchestrator) and Notification (Python, Kafka consumer + SMTP sender). Go is a strong fit for the orchestrator because goroutines and explicit error handling naturally model the saga's sequential steps and compensation branches; Python is a strong fit for Notification because the async Kafka + SMTP pattern is concise in `asyncio` with `aiokafka` and `aiosmtplib`. This assignment also means the same developer owns both ends of the Kafka pipeline (producer in Ordering, consumer in Notification), which eliminates one axis of cross-team coordination for schema evolution. The Java services share no code and communicate only via REST contracts, preserving bounded-context isolation despite the language majority. Kong's role as a dedicated API gateway is important precisely because of this polyglot split — it centralizes CORS, rate limiting, and correlation IDs that would otherwise need to be reimplemented in three languages.

---

## 3. Communication

### Protocols

- **Frontend ↔ Gateway**: HTTPS/JSON (REST)
- **Gateway ↔ Services**: HTTP/JSON (REST, inside the Docker network)
- **Service ↔ Service (saga commands)**: HTTP/JSON with `Idempotency-Key` header
- **Service → Notification (events)**: Apache Kafka, topic `ordering.events` with key = `orderId` for per-order ordering guarantees

### Inter-service Communication Matrix

| From ↓ / To →     | Gateway | Ordering | Payment | Inventory | Billing | Customer | Notification | Kafka |
|-------------------|---------|----------|---------|-----------|---------|----------|--------------|-------|
| **Frontend**      | HTTPS   | —        | —       | —         | —       | —        | —            | —     |
| **Gateway**       | —       | HTTP     | —       | —         | HTTP (read invoice) | HTTP (read profile) | — | —     |
| **Ordering**      | —       | —        | HTTP    | HTTP      | HTTP    | HTTP (read) | —         | produce |
| **Payment**       | —       | —        | —       | —         | —       | —        | —            | —     |
| **Inventory**     | —       | —        | —       | —         | —       | —        | —            | —     |
| **Billing**       | —       | —        | —       | —         | —       | —        | —            | —     |
| **Customer**      | —       | —        | —       | —         | —       | —        | —            | —     |
| **Notification**  | —       | —        | —       | —         | —       | —        | —            | consume |

**Key observation:** Only the Ordering service (as saga orchestrator) initiates inter-service calls. Payment, Inventory, and Billing are passive — they only respond to Ordering. This keeps the dependency graph acyclic and easy to reason about.

### Observability Communication

All services export telemetry to a single **OTel Collector** container using the OTLP protocol:

- **Traces**: each service pushes spans to `http://otel-collector:4318` (HTTP/OTLP). Kong propagates the W3C `traceparent` header alongside `X-Correlation-ID` so the saga orchestrator and all downstream calls are stitched into one trace.
- **Logs**: services write structured JSON to stdout; Docker Compose captures them for local debugging.

| Service | Instrumentation | Auto-instrumented |
|---------|----------------|-------------------|
| Ordering (Go) | `go.opentelemetry.io/otel` | HTTP client, Chi router |
| Payment / Inventory / Billing / Customer (Java) | `opentelemetry-spring-boot-starter` | Spring MVC, JDBC, HTTP client |
| Notification (Python) | `opentelemetry-sdk` + `opentelemetry-instrumentation-fastapi` | FastAPI, Kafka consumer |
| Kong | `opentelemetry` plugin (OSS) | All proxied requests |

**Environment variables** injected into every service container:

```bash
OTEL_EXPORTER_OTLP_ENDPOINT=http://otel-collector:4318
OTEL_SERVICE_NAME=<service-name>          # e.g. ordering, payment
OTEL_RESOURCE_ATTRIBUTES=deployment.environment=local
```

### Circuit Breaker Design

The circuit breaker wraps the Ordering service's outbound HTTP client calls to **Payment** and **Inventory** — the two services that can block the synchronous saga path. No other service makes outbound calls, so no other service needs a circuit breaker.

**Implementation:** Go library [`gobreaker`](https://github.com/sony/gobreaker) in the Ordering service. One breaker instance per downstream service (i.e. two breakers: `payment-breaker` and `inventory-breaker`).

**Thresholds:**

| Parameter | Value | Reason |
|-----------|-------|--------|
| Consecutive failures to OPEN | 5 | Avoids tripping on a single transient error; low enough to react within one saga batch |
| OPEN → HALF-OPEN timeout | 30 seconds | Gives the downstream service time to recover without holding the saga open |
| Successes to CLOSED | 1 | Single success is enough to resume — aggressive recovery reduces unnecessary 503s |

**Behaviour when breaker is OPEN:**

The saga treats an open breaker as an **immediate failure** — identical to receiving a non-retriable error from the downstream service:

1. If `inventory-breaker` is OPEN → skip the reservation call → cancel order → return `503 Service Unavailable` to the client (no stock was ever touched, so no compensation is needed)
2. If `payment-breaker` is OPEN after stock was already reserved → trigger compensation: release stock → cancel order → return `503`

No waiting for the breaker to transition to HALF-OPEN — the client is expected to retry the full `POST /orders` request (which is safe because the order's idempotency key ensures only one order is ever created).

**Interaction with timeout/retry:** The existing 15-second payment timeout and same-idempotency-key retry (described in §1 and the saga flowchart) run *inside* the breaker. If 5 retries all time out, the breaker trips to OPEN and subsequent calls fail immediately without waiting for the timeout.

### API Contract Management

Because our services are polyglot (Java, Go, Python), we cannot rely on language-level type sharing across service boundaries. Instead, we commit to a **spec-first** approach where OpenAPI 3.1 YAML files are the authoritative contract for every HTTP API in the system.

**File layout:**

```
docs/api-specs/
├── ordering.yaml        # owned by Ordering author (Go)
├── payment.yaml         # owned by Payment author (Java)
├── inventory.yaml       # owned by Inventory author (Java)
├── billing.yaml         # owned by Billing author (Java)
├── customer.yaml        # owned by Customer author (Java)
└── shared-types.yaml    # common schemas (Money, Address, OrderStatus)
```

**Ownership rule:** each service's spec is owned by the service's author. Cross-service changes (e.g. Ordering needs a new field from Payment) go through a pull request on the downstream service's spec and must be approved by that service's owner before implementation starts. This mirrors real-world API contract workflows.

**Shared types file:** `shared-types.yaml` holds common value objects to prevent drift. For example, all money amounts across all services use the same `Money` schema (`amount: integer` in minor units + `currency: string` ISO 4217) instead of each service inventing its own. Specs reference shared types via `$ref: "./shared-types.yaml#/components/schemas/Money"`.

**Mandatory `Idempotency-Key` header:** every write endpoint on Payment, Inventory, and Billing declares `Idempotency-Key` as a required header parameter in its spec. Since these three services are all Java + Spring Boot, the same `swagger-request-validator` filter is reused across them, so enforcement is consistent by construction. Ordering (Go) applies the same check on its own `POST /orders` endpoint via `kin-openapi`.

**Per-service request validation:** each service loads its own spec at startup and validates incoming requests against it using a language-appropriate library:

| Language | Framework       | Services                               | Validation library                        |
|----------|-----------------|----------------------------------------|-------------------------------------------|
| Go       | Chi             | Ordering                               | `kin-openapi` with its router middleware  |
| Java     | Spring Boot     | Payment, Inventory, Billing, Customer  | `swagger-request-validator` (Atlassian) as a servlet filter |

**Notification is a special case.** It has no public REST API — it only exposes a `/health` endpoint for readiness probes. Its "incoming contract" is the Kafka event schema, not an OpenAPI spec. Notification validates incoming `OrderConfirmed` events against a JSON Schema file (`docs/api-specs/events/order-confirmed.schema.json`) using Python's `jsonschema` library. This keeps the spec-first discipline consistent: the Kafka event schema is versioned alongside the OpenAPI specs, owned by the Ordering author (since Ordering is the producer), and reviewed on PRs just like REST contracts.

We deliberately chose **per-service validation** over gateway-level validation (Kong's OpenAPI validation plugin is an Enterprise-only feature). Per-service validation has a side benefit: it provides defense-in-depth, so a misconfigured gateway or a direct call on the Docker network cannot bypass contract enforcement.

---

## 4. Architecture Diagram

```mermaid
graph TB
    U[Customer Browser]
    FE[Frontend<br/>React :3000]
    GW[API Gateway<br/>Kong :8080]

    subgraph Bounded Contexts
        ORD[Ordering Service<br/>+ Saga Orchestrator<br/>:5001]
        PAY[Payment Service<br/>:5002]
        INV[Inventory Service<br/>:5003]
        BIL[Billing Service<br/>:5004]
        CUS[Customer Service<br/>:5005]
        NOT[Notification Service<br/>:5006]
    end

    MQ[(Apache Kafka<br/>:9092)]

    DB1[(Ordering DB<br/>:5432)]
    DB2[(Payment DB<br/>:5433)]
    DB3[(Inventory DB<br/>:5434)]
    DB4[(Billing DB<br/>:5435)]
    DB5[(Customer DB<br/>:5436)]

    subgraph Observability
        OC[OTel Collector<br/>:4318]
        JAEGER[Jaeger<br/>:16686]
    end

    U --> FE
    FE --> GW
    GW --> ORD
    GW --> BIL
    GW --> CUS

    ORD -->|HTTP + Idempotency-Key| PAY
    ORD -->|HTTP + Idempotency-Key| INV
    ORD -->|HTTP + Idempotency-Key| BIL
    ORD -->|HTTP read| CUS
    ORD -->|produce OrderConfirmed / OrderCancelled| MQ
    MQ -->|consume| NOT

    ORD --> DB1
    PAY --> DB2
    INV --> DB3
    BIL --> DB4
    CUS --> DB5

    GW -->|OTLP spans| OC
    ORD -->|OTLP spans| OC
    PAY -->|OTLP spans| OC
    INV -->|OTLP spans| OC
    BIL -->|OTLP spans| OC
    CUS -->|OTLP spans| OC
    NOT -->|OTLP spans| OC

    OC -->|traces| JAEGER
```

### Saga Flow (Happy Path)

```mermaid
sequenceDiagram
    participant FE as Frontend
    participant GW as Gateway
    participant O as Ordering (Saga)
  participant C as Customer
    participant I as Inventory
    participant P as Payment
    participant B as Billing
    participant MQ as Kafka
    participant N as Notification

    FE->>GW: POST /orders
    GW->>O: POST /orders
    O->>C: GET /customers/{customerId}
    C-->>O: 200 profile
    O->>O: Persist Order (Pending)<br/>Start saga
    O->>I: POST /reservations (key: saga-1-reserve)
    I-->>O: 201 reservationId
    O->>P: POST /payments (key: saga-1-pay)
    P-->>O: 201 Captured
    O->>B: POST /invoices (key: saga-1-invoice)
    B-->>O: 201 invoiceId
    O->>I: POST /reservations/{id}/commit
    I-->>O: 200 OK
    O->>O: Update Order = Paid
    O->>MQ: produce OrderConfirmed<br/>(key=orderId)
    O-->>GW: 201 {order, invoice}
    GW-->>FE: 201
    MQ->>N: OrderConfirmed
    N->>N: Send via Brevo SMTP
```

### Saga Flow (Payment Failure — Compensation)

```mermaid
sequenceDiagram
    participant O as Ordering (Saga)
  participant C as Customer
    participant I as Inventory
    participant P as Payment
  participant MQ as Kafka
  participant N as Notification

  O->>C: GET /customers/{customerId}
  C-->>O: 200 profile
    O->>I: POST /reservations (key: saga-1-reserve)
    I-->>O: 201 reservationId
    O->>P: POST /payments (key: saga-1-pay)
    P-->>O: 402 Declined
    Note over O: Compensation begins
    O->>I: POST /reservations/{id}/release
    I-->>O: 200 OK
    O->>O: Update Order = Cancelled
  O->>MQ: produce OrderCancelled
  MQ->>N: OrderCancelled
  N->>N: Send failure email
  O-->>O: Return 402 to client
```

### Saga Flow (Stock Reservation Failure)

No compensation needed — payment was never touched, so only the order is cancelled.

```mermaid
sequenceDiagram
    participant O as Ordering (Saga)
    participant C as Customer
    participant I as Inventory
    participant MQ as Kafka
    participant N as Notification

    O->>C: GET /customers/{customerId}
    C-->>O: 200 profile
    O->>O: Persist Order (Pending)<br/>Start saga
    O->>I: POST /reservations (key: saga-1-reserve)
    I-->>O: 409 InsufficientStock
    Note over O: No compensation needed (payment never touched)
    O->>O: Update Order = Cancelled
    O->>MQ: produce OrderCancelled<br/>(key=orderId)
    O-->>O: Return 409 to client
    MQ->>N: OrderCancelled
    N->>N: Send failure email
```

### Saga Flow (Billing Failure — Late Compensation)

This is the highest-consequence compensation path: payment has already been captured when Billing fails, so the saga must reverse a financial transaction.

```mermaid
sequenceDiagram
    participant O as Ordering (Saga)
    participant C as Customer
    participant I as Inventory
    participant P as Payment
    participant B as Billing
    participant MQ as Kafka
    participant N as Notification

    O->>C: GET /customers/{customerId}
    C-->>O: 200 profile
    O->>I: POST /reservations (key: saga-1-reserve)
    I-->>O: 201 reservationId
    O->>P: POST /payments (key: saga-1-pay)
    P-->>O: 201 Captured
    O->>B: POST /invoices (key: saga-1-invoice)
    B-->>O: 4xx / 5xx BillingFailed
    Note over O: Late compensation begins
    O->>P: POST /payments/{id}/refund (key: saga-1-refund)
    alt refund succeeds
        P-->>O: 200 Refunded
        O->>I: POST /reservations/{id}/release (key: saga-1-release)
        I-->>O: 200 OK
        O->>O: Update Order = Cancelled (saga step = CANCELLED)
        O->>MQ: produce OrderCancelled (reason=BillingFailed)
        MQ->>N: OrderCancelled
        N->>N: Send failure email
        O-->>O: Return 500 to client
    else refund fails
        P--xO: error
        O->>O: Update saga step = COMPENSATION_FAILED
        Note over O: Log ERROR with sagaId + orderId + amount<br/>Manual intervention required<br/>Do NOT produce Kafka event
    end
```

**Why COMPENSATION_FAILED does not produce a Kafka event:** publishing an `OrderCancelled` event before confirming the refund succeeded could cause Notification to send a "your order was cancelled" email to a customer who was still charged. The event is only produced after both the refund and the stock release succeed.

### Kafka Topic Configuration

| Topic              | Partitions | Replication | Retention | Key      | Producers   | Consumers          |
|--------------------|------------|-------------|-----------|----------|-------------|--------------------|
| `ordering.events`  | 3          | 1 (single broker for demo) | 7 days    | orderId  | Ordering    | Notification       |

**Why these values:**
- **3 partitions** — allows parallel consumption if more subscribers are added later; keying by `orderId` guarantees events for the same order land on the same partition and are processed in order.
- **Replication factor 1** — single-broker setup for the demo. In production this would be 3 across separate brokers.
- **7-day retention** — long enough for Notification to catch up after a crash; also serves as a short audit window.
- **Consumer group** — Notification uses consumer group `notification-service` so adding more notification instances would load-balance events across them (at-least-once delivery).

**Event schema example** (`OrderConfirmed`):

```json
{
  "eventId": "uuid",
  "eventType": "OrderConfirmed",
  "occurredAt": "2026-04-09T10:15:30Z",
  "orderId": "ord_123",
  "customerId": "cus_456",
  "invoiceId": "inv_789",
  "totalAmount": 250000,
  "currency": "VND"
}
```

**Event schema example** (`OrderCancelled`):

```json
{
  "eventId": "uuid",
  "eventType": "OrderCancelled",
  "occurredAt": "2026-04-09T10:15:30Z",
  "orderId": "ord_123",
  "customerId": "cus_456",
  "reason": "PaymentFailed | StockReservationFailed | BillingFailed",
  "totalAmount": 250000,
  "currency": "VND"
}
```

Notification consumers must be idempotent on `eventId` because Kafka guarantees at-least-once delivery, not exactly-once.

### Notification and Email Delivery

The Notification service is responsible for sending transactional emails to the customer after a successful order (`OrderConfirmed`) or any failure that cancels the order (`OrderCancelled`). It runs as a Kafka consumer on the `ordering.events` topic and uses the **Brevo SMTP relay** (free tier, 300 emails/day) to actually deliver mail.

**Why Brevo over alternatives:** No credit card required, no domain verification needed for the free tier, dashboard with delivery logs that can be screenshotted for the project report. Generous enough to cover development, testing, and the live demo with safety margin. SMTP endpoint `smtp-relay.brevo.com:587` with STARTTLS.

**Recipient address:** For the demo, the `To:` address is hardcoded via the `NOTIFICATION_TO_ADDRESS` environment variable to a dev team email, not pulled from the Customer aggregate. This keeps the demo reproducible regardless of seeded customer data and avoids accidentally spamming fake addresses. In a real system the recipient would come from the Customer context.

**End-to-end flow:**

```mermaid
sequenceDiagram
    participant O as Ordering
    participant K as Kafka
    participant N as Notification
    participant D as Dedup Store<br/>(SQLite)
    participant B as Brevo SMTP

    O->>K: produce OrderConfirmed / OrderCancelled<br/>(key=orderId, eventId=uuid)
    K->>N: poll event
    N->>D: seen(eventId)?
    alt already processed
        D-->>N: yes
        N->>K: commit offset<br/>(skip send)
    else new event
        D-->>N: no
        N->>N: render email template
        N->>B: SMTP send
        alt send succeeds
            B-->>N: 250 OK
            N->>D: mark(eventId)
            N->>K: commit offset
        else send fails<br/>(network, rate limit, etc.)
            B--xN: error
            Note over N: do NOT commit offset<br/>Kafka will redeliver
            N->>N: log + retry on next poll
        end
    end
```

**Why this gives us retry-on-failure for free:** Kafka consumer offsets are only committed *after* a successful SMTP send. If Notification crashes mid-send or Brevo returns an error, the offset stays at the previous position and Kafka redelivers the event on the next poll. This is one of the concrete payoffs for choosing Kafka over a simpler broker — the consumer's "don't commit until it worked" pattern turns the whole pipeline into a reliable email queue with no extra code.

**Why deduplication is critical with real email:** Kafka's at-least-once semantics mean that a network blip between "SMTP send succeeded" and "Kafka commit succeeded" can cause the same event to be redelivered. Without dedup, the customer gets two identical confirmation emails. The Notification service persists each successfully-processed `eventId` to a small SQLite file (`/data/processed_events.db`) and checks it before every send. For a demo this is trivial; for production you'd move this to Redis or a shared database.

**Email template (plain text):**

```
Subject: Order #{orderId} confirmed

Hi,

Your order #{orderId} has been confirmed and paid.

Order total: {totalAmount} {currency}
Invoice: #{invoiceId}

Thank you for your purchase.
```

Rendered by Notification using simple Python string formatting — no template engine needed for one template.

---

## 5. Deployment

### Container Strategy

- Every service, every database, and Kafka run as separate Docker containers.
- One shared Docker network (`checkout-net`) so services resolve each other by name (e.g. `http://payment:5002`).
- Each service has its own `Dockerfile` under `services/<name>/`.
- A single `docker-compose.yml` at the project root wires everything together.

### Project Layout

```
.
├── docker-compose.yml
├── .env.example            # placeholder credentials, safe to commit
├── .env                    # real credentials, gitignored
├── docs/
│   ├── analysis-and-design-ddd.md
│   ├── architecture.md
│   ├── api-specs/
│   │   ├── ordering.yaml
│   │   ├── payment.yaml
│   │   ├── inventory.yaml
│   │   ├── billing.yaml
│   │   ├── customer.yaml
│   │   ├── shared-types.yaml
│   │   └── events/
│   │       └── order-confirmed.schema.json
│   └── asset/
├── frontend/
│   └── Dockerfile
├── gateway/
│   └── kong.yml
└── services/
    ├── ordering/       
    ├── payment/        
    ├── inventory/      
    ├── billing/        
    ├── customer/       
    └── notification/   
```

### Gateway Configuration

Kong runs in **DB-less declarative mode**. The entire edge topology lives in a single file at `gateway/kong.yml`, mounted read-only into the Kong container. No Postgres needed for Kong, no admin API calls at startup.

**Sample `kong.yml` excerpt:**

```yaml
_format_version: "3.0"
_transform: true

services:
  - name: ordering
    url: http://ordering:5001
    routes:
      - name: ordering-route
        paths: ["/api/orders"]
        strip_path: false
    plugins:
      - name: correlation-id
        config:
          header_name: X-Correlation-ID
          generator: uuid
          echo_downstream: true
      - name: rate-limiting
        config:
          minute: 60
          policy: local
      - name: cors
        config:
          origins: ["http://localhost:3000"]
          methods: ["GET", "POST", "PUT", "DELETE"]
          headers: ["Content-Type", "Idempotency-Key", "X-Correlation-ID"]
          credentials: true

  - name: billing
    url: http://billing:5004
    routes:
      - name: billing-route
        paths: ["/api/invoices"]
    plugins:
      - name: correlation-id
        config:
          header_name: X-Correlation-ID
          generator: uuid
          echo_downstream: true

  - name: customer
    url: http://customer:5005
    routes:
      - name: customer-route
        paths: ["/api/customers"]
```

**Why these plugins:**

- **`correlation-id`** — injects a UUID header `X-Correlation-ID` on every incoming request. Ordering propagates this header through its downstream calls to Payment, Inventory, and Billing, and every service logs it. This gives us end-to-end saga tracing: a single `grep` across all service logs reconstructs a full checkout including its compensation path.
- **`rate-limiting`** — caps clients at 60 requests per minute per IP. Prevents a runaway frontend bug or a malicious script from overwhelming the saga orchestrator. `policy: local` keeps the counter in-memory within a single Kong instance, which is fine for DB-less mode.
- **`cors`** — explicitly allows `Idempotency-Key` and `X-Correlation-ID` in the allowed headers list. This is **critical**: browsers block non-standard headers by default, and without this the frontend's idempotency keys would silently fail to reach the backend.

**Services not exposed at the gateway:** Payment, Inventory, and Notification are deliberately omitted from `kong.yml`. They are only called from inside the Docker network (by Ordering, as saga orchestrator, or from Kafka). Keeping them off the gateway reduces the attack surface and reflects the principle that internal bounded contexts should not be part of the public contract.

### Startup

- Single command: `docker compose up --build`
- Services declare `depends_on` with `condition: service_healthy` so Ordering waits for Payment, Inventory, Billing, and Kafka to be ready before accepting traffic. Kong waits for the services it fronts to be healthy before starting.
- Each service exposes `GET /health` returning `200 OK` once its database connection and (for Ordering) its Kafka producer are alive.
- Kafka is configured in **KRaft mode** (no ZooKeeper), which cuts one container from the stack and significantly reduces memory usage.
- A one-shot `kafka-init` container runs at startup to create the `ordering.events` topic with the correct partition count, then exits.
- Seed data (sample products, one test customer) is loaded by an `init.sql` script mounted into each database container.
- The Notification service mounts a named Docker volume at `/data` to persist its SQLite dedup store across restarts — otherwise a restart would lose the processed-event history and Kafka redelivery could send duplicate emails.

> **Resource note:** This stack is memory-hungry, and the 4-Java split makes it heavier than a more balanced polyglot would be. Rough budget: Kafka ~1 GB, Kong ~300 MB, each Spring Boot service ~400 MB (×4 = 1.6 GB), Go service ~50 MB, FastAPI service ~100 MB, each Postgres ~100 MB (×5 = 500 MB), frontend ~100 MB. **Trace observability add-on:** OTel Collector ~100 MB, Jaeger all-in-one ~300 MB. Total ≈ **4.1 GB minimum, 5 GB recommended** with trace observability enabled. If your lab machine is tight: cap Kafka with `KAFKA_HEAP_OPTS=-Xmx512m -Xms512m`, cap each Spring Boot service with `JAVA_TOOL_OPTIONS=-Xmx256m` (this alone saves ~600 MB across the four Java services), and consider consolidating the 5 Postgres instances into one Postgres with 5 schemas (logically equivalent, 400 MB lighter). With all three mitigations applied, the stack fits in ~2.8 GB.

### Environment Configuration

All service URLs, database credentials, Kafka broker addresses, the payment approval threshold, and SMTP credentials are injected via environment variables referenced from `docker-compose.yml`. No hardcoded hostnames or secrets in source code. This lets the same images run locally, on a lab VM, or on a CI runner without rebuilding.

**Secrets management:**

- A `.env.example` file at the project root lists every required variable with safe placeholder values. It **is** committed to git.
- A `.env` file holds the real credentials (Brevo SMTP username, API key, dev recipient address). It is **not** committed — `.env` is listed in `.gitignore`.
- `docker-compose.yml` loads variables from `.env` automatically via its top-level `env_file` directive, and passes the relevant subset into each service container.

**Variables for Notification:**

```bash
# .env.example
SMTP_HOST=smtp-relay.brevo.com
SMTP_PORT=587
SMTP_USERNAME=your-brevo-login@example.com
SMTP_API_KEY=your-brevo-smtp-key
SMTP_FROM_ADDRESS=no-reply@your-demo.example
NOTIFICATION_TO_ADDRESS=dev-team@example.com
```

> **If a real credential is ever accidentally committed**, rotate the Brevo API key immediately in the Brevo dashboard. Git history is not a secure vault; treat any committed secret as compromised.

### Demo Script

A `demo.sh` (or `demo.http` for REST clients) at the project root walks through three scenarios end-to-end:

1. **Happy path** — place an order under the approval threshold, observe it becoming `Paid`. Then verify the confirmation email arrived, either in the dev team inbox or in the **Brevo delivery log dashboard** (the latter is preferable for defense — it gives a timestamped screenshot showing the SMTP handoff succeeded, independent of whether the recipient inbox was accessible during the demo).
2. **Payment declined** — place an order above the threshold, observe the compensation releasing stock and cancelling the order. Confirm **no email is sent** (the `OrderConfirmed` event is only produced on the happy path).
3. **Idempotency check** — replay the same `POST /orders` request twice with the same idempotency key, observe only one order is created and **only one confirmation email is sent** (verifies the Notification dedup-by-`eventId` behavior).

This gives graders a reproducible way to verify the full saga + event-driven + email pipeline, not just the HTTP responses.

> **Pre-demo checklist:** Before presenting, (a) confirm the Brevo account is still within its daily quota, (b) send one test order in advance to confirm the email pipeline is alive, and (c) have the Brevo dashboard tab already open so you can cut to it instantly when the email is sent during the live demo.