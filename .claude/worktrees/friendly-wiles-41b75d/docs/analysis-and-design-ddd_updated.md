# Analysis and Design — Domain-Driven Design Approach

> **Goal**: Analyze a specific business process and design a service-oriented automation solution using Domain-Driven Design.
> **Scope**: 4–6 week assignment — focus on **one business process**, not an entire system.
>
> **Alternative to**: [`analysis-and-design.md`](analysis-and-design.md) (Step-by-Step Action approach).
> Choose **one** approach, not both. Use this if your team prefers discovering service boundaries through **domain knowledge and business semantics** rather than action decomposition.

**References:**
1. *Domain-Driven Design: Tackling Complexity in the Heart of Software* — Eric Evans
2. *Microservices Patterns: With Examples in Java* — Chris Richardson
3. *Bài tập — Phát triển phần mềm hướng dịch vụ* — Hung Dang (available in Vietnamese)

---

### How DDD differs from Step-by-Step Action

| | Step-by-Step Action | DDD (this document) |
|---|---|---|
| **Thinking direction** | Bottom-up: actions → group → service | Top-down: domain → bounded context → service |
| **Service boundary decided by** | Similarity of actions/functions | Semantic boundary of business domain |
| **Best suited for** | Small–medium systems, simple logic | Complex business logic, ≥ 30 use cases |
| **Key risk** | Services may be fragmented by technical logic | Requires deep domain understanding upfront |

Both approaches lead to a list of services with clear responsibilities. DDD produces services aligned with *business boundaries* — changes in one business area only affect the corresponding service.

### Progression Overview

| Step | What you do | Output |
|------|------------|--------|
| **1.1** | Define the Business Process | Process diagram, actors, scope |
| **1.2** | Survey existing systems | System inventory |
| **1.3** | State non-functional requirements | NFR table |
| **2.1** | Build a shared domain vocabulary | Ubiquitous Language glossary |
| **2.2** | Discover Domain Events via Event Storming | Chronological event list |
| **2.3** | Identify Commands and Actors | Command → Event mapping |
| **2.4** | Form Aggregates from related Commands/Events | Aggregate table with owned data |
| **2.5** | Draw Bounded Contexts around Aggregates | Bounded Context → service candidate |
| **2.6** | Map relationships between Bounded Contexts | Context Map diagram + relationship table |
| **2.7** | Design service interactions | Service composition diagram |
| **3.1** | Specify service contracts | OpenAPI endpoint tables |
| **3.2** | Design internal service logic | Flowchart per service |

---

## Part 1 — Domain Discovery

### 1.1 Business Process Definition

- **Domain**: E-commerce — Invoice Payment
- **Business Process**: Customer checkout and payment — from the moment a customer confirms their shopping cart until the order is paid, stock is deducted, an invoice is issued, and the customer receives a confirmation.
- **Actors**:
  - **Customer** — initiates checkout, receives confirmation or failure notice
  - **Finance / Accounting** — responsible for collecting payment and issuing a legal invoice
  - **Warehouse Staff** — reserves and commits stock when an order is placed and paid
- **Scope**: Covers order placement, stock reservation, payment collection, invoice issuance, and customer notification. Does **not** cover shipping, returns, or refund disputes — these are handled separately.

**Process Diagram:**

```mermaid
flowchart LR
    A([Customer confirms cart]) --> B[Order recorded]
    B --> C{Stock available?}
    C -->|No| F1[Order cancelled]
    F1 --> F2[Notify customer — out of stock]
    C -->|Yes| D[Stock reserved]
    D --> E[Payment collected]
    E --> G{Payment successful?}
    G -->|No| H1[Release reserved stock]
    H1 --> H2[Order cancelled]
    H2 --> H3[Notify customer — payment failed]
    G -->|Yes| I[Invoice issued]
    I --> J[Stock permanently deducted]
    J --> K[Notify customer — order confirmed]
```

> 💡 **Tip:** A good scope for this assignment is a process with 5–15 steps and 2–4 actors. If your process has more than 20 steps, narrow the scope.

### 1.2 Existing Automation Systems

None — the process is currently performed manually. All services (Ordering, Payment, Inventory, Billing, Notification) are designed and built from scratch as part of this project. External providers such as real payment gateways are **simulated with stub services** to keep the project self-contained.

### 1.3 Non-Functional Requirements

Non-functional requirements help justify design decisions in later steps (e.g., why a particular bounded context deserves an independent service).

| Requirement    | Description |
|----------------|-------------|
| Performance    | Checkout-to-confirmation in under 5 seconds at the 95th percentile. Payment collection must time out gracefully if the payment provider does not respond within 15 seconds. |
| Security       | No raw card data is stored at any point. Payment references use tokens only. All financial write operations must be protected against duplicate execution (e.g., charging a customer twice for the same order). |
| Scalability    | The system must support 500 concurrent checkouts during peak/flash-sale periods. Payment and order processing must be horizontally scalable without shared mutable state. |
| Availability   | Payment collection must achieve 99.9% uptime. If the notification step fails, the payment and order confirmation must still be preserved — notification failure must not roll back a completed payment. |
| Consistency    | Eventual consistency across business areas is acceptable, but financial state (paid vs. unpaid) must never be silently lost or corrupted. |
| Auditability   | Every status change on an order or payment must be recorded with a timestamp for financial audit purposes. |
| Observability  | Every request crossing a business boundary must carry a traceable correlation identifier end-to-end. Latency, error rate, and throughput must be measurable per business area. |

---

## Part 2 — Strategic Domain-Driven Design

> In DDD, we work **top-down**: understand the domain first, then let the business structure guide how we split services. This contrasts with the Step-by-Step approach which works bottom-up from individual actions.

### 2.1 Ubiquitous Language

Before diving into events and commands, build a **shared vocabulary** — the Ubiquitous Language. This ensures everyone (developer, BA, domain expert) uses the same terms consistently.

> 💡 **How to do it:** List every important noun and verb that appears when you describe the business process. Give each term a precise definition. Avoid synonyms — pick one term and stick with it.

| Term | Definition | Example |
|------|-----------|---------|
| **Cart** | A temporary collection of items a customer intends to purchase, before an order is placed. Abandoned carts do not affect stock or finances. | Customer adds 3 items to their Cart before proceeding to checkout. |
| **Checkout** | The business act of a customer confirming their Cart and initiating the payment process. Checkout is the trigger for the entire process. | Customer clicks "Confirm Order" — Checkout begins. |
| **Order** | A formal record of a customer's purchase intent, created when Checkout begins. An Order has a status that progresses through the payment process. | Order #1042 is created in *Pending* status when Customer confirms their Cart. |
| **Order Status** | The current stage of an Order in the payment process. Valid statuses: *Pending* → *Paid* or *Cancelled*. | Order #1042 moves from *Pending* to *Paid* after payment is collected. |
| **Line Item** | A single entry within an Order representing one product, its quantity, and its agreed price at the time of checkout. Price is fixed at Order creation and does not change if the catalogue price changes later. | Order #1042 contains a Line Item: "Laptop × 1 @ $999". |
| **Stock** | The quantity of a product that the warehouse physically holds and is available for sale. | Warehouse holds 50 units of "Laptop" in Stock. |
| **Reservation** | A temporary hold placed on a quantity of Stock for a specific Order. Reserved Stock cannot be sold to another customer while the hold is active. A Reservation is released if the Order is cancelled. | When Order #1042 is created, a Reservation of 1 "Laptop" is placed. |
| **Payment** | The act of collecting the agreed order amount from the customer. A Payment is either successful (funds collected) or failed (funds not collected). | Finance collects $999 from the customer — Payment succeeds. |
| **Invoice** | A formal financial document issued to the customer after a successful Payment, recording the amount paid, items purchased, and tax breakdown. Required for accounting and legal compliance. | Invoice #INV-2024-1042 is issued after Payment for Order #1042 is collected. |
| **Cancellation** | The outcome when an Order cannot proceed — either because Stock was unavailable or Payment failed. A Cancelled Order releases any active Reservation. | Order #1042 is Cancelled because Payment was declined; the Reservation is released. |
| **Confirmation** | The notification sent to the customer after an Order is successfully paid and all records are updated. Marks the successful end of the Checkout process. | Customer receives a Confirmation email with Invoice #INV-2024-1042 attached. |

> ⚠️ **Common mistake:** Using the same word with different meanings in different contexts (e.g., "Account" means a user profile in one place but a financial ledger in another). If this happens, it's a strong signal that you have **two Bounded Contexts**.

### 2.2 Event Storming — Domain Events

**Domain Events** are things that **have happened** in the business process. Write them in **past tense**.

> 💡 **How to do it:** Walk through the business process from start to finish. At each step, ask: *"What just happened that the business cares about?"* Write it down as a Domain Event. Don't worry about grouping yet — just list them in chronological order.

| # | Domain Event | Description |
|---|-------------|-------------|
| 1 | **OrderPlaced** | Customer confirmed their Cart and a new Order was recorded in *Pending* status. |
| 2 | **StockReserved** | Warehouse placed a temporary hold on the requested items for this Order. |
| 3 | **PaymentCollected** | Finance successfully collected the full Order amount from the customer. |
| 4 | **InvoiceIssued** | Finance issued a formal Invoice document for the completed Payment. |
| 5 | **StockCommitted** | Warehouse permanently applied the Reservation — reserved items are now deducted from available Stock. |
| 6 | **OrderConfirmed** | Order status updated to *Paid* — all financial and stock records are consistent. |
| 7 | **CustomerNotified** | Customer received a Confirmation message with the Invoice attached. |
| F1 | **StockUnavailable** | Requested items could not be reserved — insufficient Stock for one or more Line Items. |
| F2 | **PaymentFailed** | Finance could not collect funds — payment was declined or timed out. |
| F3 | **StockReleased** | Warehouse returned previously reserved Stock to the available pool after a Cancellation. |
| F4 | **OrderCancelled** | Order status updated to *Cancelled* — no funds were collected, no Invoice issued. |
| F5 | **CustomerNotifiedOfFailure** | Customer received a message explaining why their Order was cancelled. |

> 💡 **How many events?** For a process with 5–15 steps, expect 8–20 domain events. If you have fewer than 5, your process may be too simple; if more than 30, consider narrowing scope.

### 2.3 Commands and Actors

A **Command** is the action that **causes** a Domain Event to happen. Every event should trace back to at least one command.

> 💡 **How to do it:** For each Domain Event in 2.2, ask: *"What action triggered this?"* and *"Who performed that action?"* Use **imperative** form (e.g., "PlaceOrder", not "OrderPlaced").

| Command | Actor | Triggers Event(s) | Description |
|---------|-------|--------------------|-------------|
| **PlaceOrder** | Customer | OrderPlaced | Customer confirms their Cart and submits Line Items with delivery details. |
| **ReserveStock** | Warehouse Staff | StockReserved *or* StockUnavailable | Warehouse checks available Stock and places a Reservation for the Order's Line Items. |
| **CollectPayment** | Finance / Accounting | PaymentCollected *or* PaymentFailed | Finance requests payment from the customer for the Order total. |
| **IssueInvoice** | Finance / Accounting | InvoiceIssued | Finance generates and records a formal Invoice after payment is collected. Triggered by PaymentCollected. |
| **CommitStock** | Warehouse Staff | StockCommitted | Warehouse permanently applies the Reservation — reserved items are deducted from available Stock. Triggered by InvoiceIssued. |
| **ConfirmOrder** | Order Policy | OrderConfirmed | Order status is updated to *Paid* once all financial and stock records are consistent. Triggered by StockCommitted. |
| **NotifyCustomer** | Notification Policy | CustomerNotified | Confirmation message with Invoice is sent to the customer. Triggered by OrderConfirmed. |
| **ReleaseStock** | Warehouse Staff | StockReleased | Warehouse returns reserved Stock to the available pool when an Order is cancelled. Triggered by PaymentFailed or StockUnavailable. |
| **CancelOrder** | Order Policy | OrderCancelled | Order status is updated to *Cancelled* after a failure that prevents completion. Triggered by StockReleased (or StockUnavailable when no Reservation existed). |
| **NotifyCustomerOfFailure** | Notification Policy | CustomerNotifiedOfFailure | Failure message is sent to the customer explaining the Cancellation reason. Triggered by OrderCancelled. |

> ⚠️ **Check:** Every Domain Event from 2.2 should appear in the "Triggers Event(s)" column at least once. If an event has no command, it might be triggered by another event (event chaining) — note that in the Description.

### 2.4 Aggregates

An **Aggregate** is a cluster of closely related data and behavior, grouped around a **root entity**. The Aggregate enforces business rules for that cluster.

> 💡 **How to do it:** Look at your Commands and Events from 2.2–2.3. Ask: *"Which business entity does this command operate on?"* Commands that modify the same entity and its closely related data belong to the same Aggregate.

| Aggregate | Root Entity | Commands | Domain Events | Key Business Rules |
|-----------|------------|----------|---------------|--------------------|
| **Order** | Order | PlaceOrder, ConfirmOrder, CancelOrder | OrderPlaced, OrderConfirmed, OrderCancelled | Order total must be greater than zero. An Order can only be Confirmed after Payment is collected. An Order can only be Cancelled while in *Pending* status. Line Item prices are fixed at the time of Order creation. |
| **Stock** | StockItem | ReserveStock, CommitStock, ReleaseStock | StockReserved, StockUnavailable, StockCommitted, StockReleased | Reserved quantity cannot exceed available quantity. Available Stock cannot go below zero. A Reservation can only be either committed (CommitStock) or released (ReleaseStock) — not both. |
| **Payment** | Payment | CollectPayment | PaymentCollected, PaymentFailed | Payment amount must match the Order total exactly. Only one Payment attempt is recorded per Order. A failed Payment cannot be retroactively changed to successful. |
| **Invoice** | Invoice | IssueInvoice | InvoiceIssued | An Invoice can only be issued after Payment is collected. Only one Invoice may be issued per Order. Invoice numbers must be sequential and gap-free for accounting compliance. |

> 💡 **Rule of thumb:** If two pieces of data **must be updated together** to keep the business consistent, they belong in the same Aggregate. If they can change independently, they probably belong to different Aggregates.

### 2.5 Bounded Contexts

A **Bounded Context** is a boundary within which the Ubiquitous Language (2.1) has a single, consistent meaning. Each Bounded Context becomes a **service candidate**.

> 💡 **How to do it:** Look at your Aggregates from 2.4. Ask:
> 1. *"Do these Aggregates share the same language/terms with the same meaning?"*
> 2. *"Would they be managed by the same team or business unit?"*
> 3. *"Do they change for the same business reasons?"*
>
> If yes → same Bounded Context. If no → different Bounded Contexts.

| Bounded Context | Aggregates Included | Responsibility | Service Candidate |
|-----------------|---------------------|----------------|-------------------|
| **Ordering** | Order | Manages the lifecycle of a customer Order from placement to confirmation or cancellation. Coordinates all steps of the checkout process. | `ordering-service` |
| **Inventory** | Stock | Manages available Stock levels. Handles Reservations — placing, committing, and releasing holds on Stock items. | `inventory-service` |
| **Payment** | Payment | Collects funds from the customer for a given Order. Applies business rules to approve or decline a payment request. | `payment-service` |
| **Billing** | Invoice | Issues formal Invoice documents after a successful Payment. Ensures invoice numbering is sequential and tax breakdowns are correct. | `billing-service` |
| **Notification** | *(stateless)* | Sends Confirmation and failure messages to the customer. Has no state of its own — acts purely on instructions from Ordering. | `notification-service` |
| **Customer** | Customer | Stores customer profile and contact details. Read-only within this process — customer data is never modified during checkout. | `customer-service` |

> ⚠️ **Key signal for separate contexts:** The same word means different things. E.g., "Product" in the Catalog context means name + description + images, while "Product" in the Order context means item ID + quantity + price. This is **two** Bounded Contexts, not one.

> 💡 **For this assignment:** 2–4 Bounded Contexts is a good target. Each Bounded Context will map to one microservice in your implementation.

### 2.6 Context Map

Show how Bounded Contexts communicate with each other. This is the architectural "big picture."

```mermaid
graph LR
    Customer[Customer Context]
    Ordering[Ordering Context]
    Inventory[Inventory Context]
    Payment[Payment Context]
    Billing[Billing Context]
    Notification[Notification Context]

    Ordering -- "Conformist" --> Customer
    Ordering -- "Customer/Supplier" --> Inventory
    Ordering -- "Customer/Supplier" --> Payment
    Ordering -- "Customer/Supplier" --> Billing
    Ordering -- "Published Language" --> Notification
```

> 💡 **How to fill in:** For each pair of Bounded Contexts in 2.5, determine:
> - **Which one provides data?** → That is Upstream.
> - **Which one consumes data?** → That is Downstream.
> - **What is the nature of the dependency?** → Pick a relationship type.

**Common relationship types for this assignment:**

| Type | When to use |
|------|------------|
| **Upstream / Downstream** | One context provides data that another consumes |
| **Customer / Supplier** | Downstream context requests features from upstream |
| **Anti-Corruption Layer (ACL)** | Downstream translates upstream's model to protect its own model |
| **Open Host Service (OHS)** | Upstream exposes a well-defined API for any consumer |

| Upstream | Downstream | Relationship Type | Data Exchanged |
|----------|------------|-------------------|----------------|
| Customer | Ordering | **Conformist** — Ordering reads customer data as-is with no translation. | Customer ID, contact details |
| Inventory | Ordering | **Customer/Supplier** — Inventory is the authority on Stock (Supplier); Ordering drives reserve, commit, and release commands (Customer). | Order ID, SKUs, quantities |
| Payment | Ordering | **Customer/Supplier** — Payment is the authority on payment state (Supplier); Ordering requests payment collection (Customer). | Order ID, total amount |
| Billing | Ordering | **Customer/Supplier** — Billing is the authority on invoice issuance (Supplier); Ordering requests invoice creation (Customer). | Order ID, customer ID, total amount |
| Ordering | Notification | **Published Language** — Ordering publishes well-defined integration events; Notification conforms to the event schema. | OrderConfirmed / OrderCancelled event |

### 2.7 Service Composition

Show how the identified services interact to fulfill the original business process from 1.1.

> 💡 **How to do it:** Walk through the business process again. For each step, identify which service handles it and what calls are made between services.

**Happy path:**

```mermaid
sequenceDiagram
    participant Client
    participant Ordering as Ordering Service
    participant Customer as Customer Service
    participant Inventory as Inventory Service
    participant Payment as Payment Service
    participant Billing as Billing Service
    participant Notification as Notification Service

    Client->>Ordering: PlaceOrder (cart items, customer ID)
    Ordering->>Customer: Read customer profile
    Customer-->>Ordering: Customer contact details
    Ordering->>Ordering: Record Order as Pending
    Ordering->>Inventory: ReserveStock (SKUs, quantities)
    Inventory-->>Ordering: StockReserved (reservation ID)
    Ordering->>Payment: CollectPayment (order ID, total amount)
    Payment-->>Ordering: PaymentCollected (payment reference)
    Ordering->>Billing: IssueInvoice (order ID, customer ID, total)
    Billing-->>Ordering: InvoiceIssued (invoice ID)
    Ordering->>Inventory: CommitStock (reservation ID)
    Inventory-->>Ordering: StockCommitted
    Ordering->>Ordering: Update Order = Paid
    Ordering->>Notification: Notify customer (order confirmed, invoice ID)
    Ordering-->>Client: 201 Order Confirmed
```

**Failure path — Stock unavailable:**

```mermaid
sequenceDiagram
    participant Client
    participant Ordering as Ordering Service
    participant Inventory as Inventory Service
    participant Notification as Notification Service

    Client->>Ordering: PlaceOrder
    Ordering->>Ordering: Record Order as Pending
    Ordering->>Inventory: ReserveStock
    Inventory-->>Ordering: StockUnavailable
    Ordering->>Ordering: Update Order = Cancelled
    Ordering->>Notification: Notify customer (out of stock)
    Ordering-->>Client: 409 Order Cancelled
```

**Failure path — Payment failed:**

```mermaid
sequenceDiagram
    participant Client
    participant Ordering as Ordering Service
    participant Inventory as Inventory Service
    participant Payment as Payment Service
    participant Notification as Notification Service

    Client->>Ordering: PlaceOrder
    Ordering->>Ordering: Record Order as Pending
    Ordering->>Inventory: ReserveStock
    Inventory-->>Ordering: StockReserved
    Ordering->>Payment: CollectPayment
    Payment-->>Ordering: PaymentFailed
    Ordering->>Inventory: ReleaseStock (reservation ID)
    Inventory-->>Ordering: StockReleased
    Ordering->>Ordering: Update Order = Cancelled
    Ordering->>Notification: Notify customer (payment failed)
    Ordering-->>Client: 402 Order Cancelled
```

> ⚠️ **Check:** Compare this diagram with your Process Diagram in 1.1. Every step in the business process should be covered by at least one service. If a step is not covered, you may be missing a Bounded Context.

---

## Part 3 — Service-Oriented Design

> Part 3 is the **convergence point** — regardless of whether you used Step-by-Step Action or DDD in Part 2, the outputs here are the same: service contracts and service logic.

### 3.1 Uniform Contract Design

Service Contract specification for each Bounded Context / service.
Full OpenAPI specs:
- [`docs/api-specs/ordering.yaml`](api-specs/ordering.yaml)
- [`docs/api-specs/inventory.yaml`](api-specs/inventory.yaml)
- [`docs/api-specs/payment.yaml`](api-specs/payment.yaml)
- [`docs/api-specs/billing.yaml`](api-specs/billing.yaml)
- [`docs/api-specs/customer.yaml`](api-specs/customer.yaml)

> 💡 **Derive from 2.3 and 2.5:** Each Command from 2.3 typically maps to one API endpoint. The Bounded Context (2.5) determines which service owns the endpoint.

**Ordering Service:**

| Endpoint | Method | Description | Request Body | Response Codes |
|----------|--------|-------------|--------------|----------------|
| `/orders` | POST | PlaceOrder — create a new Order and run checkout | `{ customerId, items: [{ sku, quantity, unitPrice }], total }` | 201, 400, 402, 409, 422, 503 |
| `/orders/{orderId}` | GET | Retrieve Order status and details | — | 200, 404 |
| `/orders/{orderId}/cancel` | POST | CancelOrder — cancel a Pending or in-flight Order | — | 200, 404, 409 |
| `/orders/{orderId}/saga-state` | GET | Retrieve current saga orchestration state for an Order | — | 200, 404 |

**Inventory Service:**

| Endpoint | Method | Description | Request Body | Response Codes |
|----------|--------|-------------|--------------|----------------|
| `/reservations` | POST | ReserveStock — place a soft hold on Stock items | `{ orderId, items: [{ sku, quantity }] }` | 201, 400, 409, 422 |
| `/reservations/{reservationId}/commit` | POST | CommitStock — permanently deduct reserved items | — | 200, 404, 409 |
| `/reservations/{reservationId}/release` | POST | ReleaseStock — return reserved items to available Stock | — | 200, 404 |
| `/stock/{sku}` | GET | Query available Stock level for a product | — | 200, 404 |

**Payment Service:**

| Endpoint | Method | Description | Request Body | Response Codes |
|----------|--------|-------------|--------------|----------------|
| `/payments` | POST | CollectPayment — collect funds for an Order | `{ orderId, customerId, amount }` | 201, 400, 402, 409, 422, 503 |
| `/payments/{paymentId}` | GET | Retrieve Payment status | — | 200, 404 |
| `/payments/{paymentId}/refund` | POST | RefundPayment — reverse a captured payment (saga compensation for Billing failure) | `{ orderId, amount, reason? }` | 200, 404, 409, 422 |

**Billing Service:**

| Endpoint | Method | Description | Request Body | Response Codes |
|----------|--------|-------------|--------------|----------------|
| `/invoices` | POST | IssueInvoice — generate a formal Invoice after payment | `{ orderId, customerId, total }` | 201 |
| `/invoices/{invoiceId}` | GET | Retrieve Invoice document | — | 200, 404 |

**Customer Service:**

| Endpoint | Method | Description | Request Body | Response Codes |
|----------|--------|-------------|--------------|----------------|
| `/customers/{customerId}` | GET | Read customer profile and contact details | — | 200, 404 |

**Notification Service:**

Notification has no public REST API. Its only HTTP endpoint is `GET /health` for readiness probes. It receives events exclusively via Kafka (`ordering.events` topic) and sends emails via SMTP. The incoming contract is the Kafka event schema (`OrderConfirmed` / `OrderCancelled`), versioned separately under `docs/api-specs/events/`.

### 3.2 Service Logic Design

Internal processing flow for each service.

**Ordering Service — Checkout (POST /orders):**

```mermaid
flowchart TD
    A[Receive PlaceOrder request] --> B{Validate payload<br/>and customer exists?}
    B -->|Invalid| Z1[Return 400/422]
    B -->|Valid| C[Record Order as Pending]
    C --> D[ReserveStock - Inventory]
    D -->|StockUnavailable| E1[Update Order = Cancelled]
    E1 --> E2[Notify customer: out of stock]
    E2 --> E3[Return 409]
    D -->|StockReserved| F[CollectPayment - Payment]
    F -->|PaymentFailed| G1[ReleaseStock - Inventory]
    G1 --> G2[Update Order = Cancelled]
    G2 --> G3[Notify customer: payment failed]
    G3 --> G4[Return 402]
    F -->|PaymentCollected| H[IssueInvoice - Billing]
    H --> I[CommitStock - Inventory]
    I --> J[Update Order = Paid]
    J --> K[Notify customer: order confirmed]
    K --> L[Return 201]
```

**Payment Service — Collect Payment (POST /payments):**

```mermaid
flowchart TD
    A[Receive CollectPayment request] --> B{Validate amount<br/>and order reference?}
    B -->|Invalid| Z1[Return 400/422]
    B -->|Valid| C{Payment already<br/>recorded for this order?}
    C -->|Yes| C1[Return 409 Conflict]
    C -->|No| D[Record Payment as Pending]
    D --> E{Business approval<br/>rules pass?}
    E -->|Declined| F1[Mark as Failed<br/>Return 402]
    E -->|Approved| F2[Mark as Collected<br/>Return 201]
```

**Inventory Service — Reserve Stock (POST /reservations):**

```mermaid
flowchart TD
    A[Receive ReserveStock request] --> B{Validate SKUs<br/>and quantities?}
    B -->|Invalid| Z1[Return 400/422]
    B -->|Valid| C{Sufficient Stock<br/>available for all items?}
    C -->|No| D1[Return 409 StockUnavailable]
    C -->|Yes| D2[Place Reservation<br/>Reduce available qty]
    D2 --> D3[Return 201 with reservationId]
```

**Billing Service — Issue Invoice (POST /invoices):**

```mermaid
flowchart TD
    A[Receive IssueInvoice request] --> B{Payment confirmed<br/>for this order?}
    B -->|No| Z1[Return 409]
    B -->|Yes| C{Invoice already<br/>issued for this order?}
    C -->|Yes| Z2[Return 409]
    C -->|No| D[Compute tax breakdown]
    D --> E[Assign sequential invoice number]
    E --> F[Generate Invoice document]
    F --> G[Record Invoice]
    G --> H[Return 201 with invoiceId]
```

**Notification Service — Send Notification (POST /notifications):**

```mermaid
flowchart TD
    A[Receive notification request] --> B{Validate payload:<br/>customerId and type present?}
    B -->|Invalid| Z1[Return 400]
    B -->|Valid| C{Resolve customer<br/>contact details}
    C -->|Not found| Z2[Log warning<br/>Return 202 — best effort]
    C -->|Found| D{Message type?}
    D -->|Confirmation| E1[Compose confirmation message<br/>with Invoice reference]
    D -->|Failure| E2[Compose failure message<br/>with cancellation reason]
    E1 --> F[Deliver message to customer]
    E2 --> F
    F --> G[Return 202 Accepted]
```

**Customer Service — Read Customer Profile (GET /customers/{customerId}):**

```mermaid
flowchart TD
    A[Receive GET request] --> B{Customer exists<br/>for given customerId?}
    B -->|No| Z1[Return 404]
    B -->|Yes| C[Return 200 with customer<br/>profile and contact details]
```
