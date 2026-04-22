# Plan: Fix All Architecture Gaps

**Date:** 2026-04-16
**Scope:** 16 tasks across ~25 files in 6 services + infrastructure
**Estimated complexity:** HIGH

---

## Context

This microservices project has 6 services (ordering/Go, payment/Java+PostgreSQL, inventory/Java, billing/Java, customer/Java, notification/Python) behind a Kong API gateway with Kafka for eventing. Payment already uses PostgreSQL via JPA/Hibernate. The other services use in-memory data structures. The .env file already defines DB connection vars for all services but docker-compose.yml only has payment-db.

---

## Phase 0: Infrastructure Foundation (do first, all others depend on this)

### Task 0.1: Add missing PostgreSQL containers to docker-compose.yml
**File:** `docker-compose.yml`
**What:** Add four new PostgreSQL service blocks: `ordering-db`, `inventory-db`, `billing-db`, `customer-db`. Follow the existing `payment-db` pattern.
**Details:**
- `ordering-db`: image `postgres:16-alpine`, port mapping `${ORDERING_DB_PORT:-5432}:5432`, env vars `POSTGRES_DB=${ORDERING_DB_NAME}`, `POSTGRES_USER=${ORDERING_DB_USER}`, `POSTGRES_PASSWORD=${ORDERING_DB_PASSWORD}`, network `app-network`
- `inventory-db`: same pattern, port `${INVENTORY_DB_PORT:-5434}:5432`, env vars use `INVENTORY_DB_*`
- `billing-db`: same pattern, port `${BILLING_DB_PORT:-5435}:5432`, env vars use `BILLING_DB_*`
- `customer-db`: same pattern, port `${CUSTOMER_DB_PORT:-5436}:5432`, env vars use `CUSTOMER_DB_*`
- Add `depends_on` for each service to its respective DB (ordering depends on ordering-db, inventory on inventory-db, etc.)
- Update the `ordering` service to add environment variables: `ORDERING_DB_HOST`, `ORDERING_DB_PORT`, `ORDERING_DB_NAME`, `ORDERING_DB_USER`, `ORDERING_DB_PASSWORD` (from .env)
- Update `inventory`, `billing`, `customer` services to add their respective `*_DB_HOST`, `*_DB_NAME`, `*_DB_USER`, `*_DB_PASSWORD` env vars
**Acceptance:** `docker compose config` shows all 5 DB containers with correct env vars; each service depends_on its DB.

### Task 0.2: Add kafka-init container for topic creation
**File:** `docker-compose.yml`
**What:** Add a `kafka-init` one-shot container that creates the `ordering.events` topic with 3 partitions.
**Details:**
```yaml
kafka-init:
  image: confluentinc/cp-kafka:7.9.0
  depends_on:
    kafka:
      condition: service_healthy
  entrypoint: ["/bin/bash", "-c"]
  command:
    - |
      kafka-topics --bootstrap-server kafka:9092 --create --if-not-exists --topic ordering.events --partitions 3 --replication-factor 1
      echo "Topic ordering.events created"
  networks:
    - app-network
  restart: "no"
```
- Update `notification` service to `depends_on` kafka-init as well (or keep depending on kafka healthy)
**Acceptance:** `docker compose up kafka-init` creates the topic; `kafka-topics --list` shows `ordering.events` with 3 partitions.

---

## Phase 1: Java Service DB Migrations (all 3 in parallel)

These three tasks are independent and can be done simultaneously. Each follows the same pattern: add JPA + PostgreSQL deps to pom.xml, create entity/repository classes, add application properties, convert ConcurrentHashMap controller to use JPA.

### Task 1.1: Inventory service -- migrate to PostgreSQL
**Files to modify:**
- `services/inventory/pom.xml` -- add `spring-boot-starter-data-jpa` and `postgresql` dependencies (copy from payment/pom.xml)
- `services/inventory/src/main/resources/application.properties` -- replace content with:
  ```properties
  server.port=5000
  spring.datasource.url=jdbc:postgresql://${INVENTORY_DB_HOST}:5432/${INVENTORY_DB_NAME}
  spring.datasource.username=${INVENTORY_DB_USER}
  spring.datasource.password=${INVENTORY_DB_PASSWORD}
  spring.jpa.hibernate.ddl-auto=update
  spring.jpa.open-in-view=false
  spring.jpa.properties.hibernate.dialect=org.hibernate.dialect.PostgreSQLDialect
  ```

**New files to create:**
- `services/inventory/src/main/java/com/example/inventory/entity/StockEntity.java` -- JPA entity with fields: `id` (Long, auto), `sku` (String, unique), `availableQty` (int), `reservedQty` (int)
- `services/inventory/src/main/java/com/example/inventory/entity/ReservationEntity.java` -- JPA entity with fields: `id` (Long, auto), `reservationId` (String, unique), `orderId` (String), `status` (String: Reserved/Committed/Released), `idempotencyKey` (String, unique)
- `services/inventory/src/main/java/com/example/inventory/entity/ReservationItemEntity.java` -- JPA entity: `id`, `reservationId` (FK), `sku`, `quantity`
- `services/inventory/src/main/java/com/example/inventory/repository/StockRepository.java` -- JpaRepository, `findBySku`, `@Lock(PESSIMISTIC_WRITE)` for stock updates
- `services/inventory/src/main/java/com/example/inventory/repository/ReservationRepository.java` -- JpaRepository, `findByReservationId`, `findByIdempotencyKey`
- `services/inventory/src/main/java/com/example/inventory/repository/ReservationItemRepository.java` -- JpaRepository, `findByReservationId`
- `services/inventory/src/main/java/com/example/inventory/DataSeeder.java` -- `@Component` implementing `CommandLineRunner` to seed initial stock (sku_iphone_15: 100, sku_macbook_pro: 50, sku_airpods: 200, sku_ipad_pro: 75) using `INSERT ... ON CONFLICT DO NOTHING` or check-then-insert

**File to modify:**
- `services/inventory/src/main/java/com/example/inventory/ReservationController.java` -- Replace `ConcurrentHashMap` fields with injected repositories. Use `@Transactional` on mutation endpoints. Replace `synchronized(stockMap)` blocks with pessimistic locking via JPA. Keep the same HTTP contract (same status codes, same JSON shapes).

**Acceptance:** Inventory service starts against inventory-db; POST /reservations, commit, release all work; data survives container restart; GET /stock/{sku} returns correct values.

### Task 1.2: Billing service -- migrate to PostgreSQL
**Files to modify:**
- `services/billing/pom.xml` -- add `spring-boot-starter-data-jpa` and `postgresql` dependencies
- `services/billing/src/main/resources/application.properties` -- add datasource config pointing to `${BILLING_DB_HOST}`

**New files to create:**
- `services/billing/src/main/java/com/example/billing/entity/InvoiceEntity.java` -- JPA entity: `id` (Long, auto), `invoiceId` (String, unique), `orderId` (String), `customerId` (String), `amount` (Long), `currency` (String), `idempotencyKey` (String, unique), timestamps
- `services/billing/src/main/java/com/example/billing/repository/InvoiceRepository.java` -- JpaRepository, `findByInvoiceId`, `findByIdempotencyKey`

**File to modify:**
- `services/billing/src/main/java/com/example/billing/InvoiceController.java` -- Inject repository, replace ConcurrentHashMap with DB queries. Use `@Transactional`. Keep same HTTP contract.

**Acceptance:** Billing service starts against billing-db; POST /invoices creates record in DB; GET /invoices/{id} returns it; idempotency works; data survives restart.

### Task 1.3: Customer service -- migrate to PostgreSQL with seed data
**Files to modify:**
- `services/customer/pom.xml` -- add `spring-boot-starter-data-jpa` and `postgresql` dependencies
- `services/customer/src/main/resources/application.properties` -- add datasource config pointing to `${CUSTOMER_DB_HOST}`

**New files to create:**
- `services/customer/src/main/java/com/example/customer/entity/CustomerEntity.java` -- JPA entity: `id` (Long, auto), `customerId` (String, unique), `fullName` (String), `email` (String), `addressLine1`, `addressLine2` (nullable), `city`, `postalCode`, `country`
- `services/customer/src/main/java/com/example/customer/repository/CustomerRepository.java` -- JpaRepository, `findByCustomerId`
- `services/customer/src/main/java/com/example/customer/DataSeeder.java` -- `@Component` implementing `CommandLineRunner`. Seeds the 3 customers currently hardcoded (cus_456, cus_001, cus_002) using check-then-insert

**File to modify:**
- `services/customer/src/main/java/com/example/customer/CustomerController.java` -- Inject repository, replace ConcurrentHashMap with DB lookup. Keep same HTTP contract and JSON shape.

**Acceptance:** Customer service starts against customer-db; GET /customers/cus_456 returns seeded data; GET /customers/unknown returns 404; data survives restart.

---

## Phase 2: Ordering Service Changes (depends on Phase 0 for DB, can start Go code changes in parallel with Phase 1)

### Task 2.1: Ordering service -- migrate to PostgreSQL
**Files to modify:**
- `services/ordering/go.mod` -- add `github.com/jackc/pgx/v5` dependency
- `services/ordering/src/main.go` -- major refactor:

**Database layer to add:**
- Create a `db.go` file (or inline in main.go) with:
  - `initDB()` function reading `ORDERING_DB_HOST`, `ORDERING_DB_PORT`, `ORDERING_DB_NAME`, `ORDERING_DB_USER`, `ORDERING_DB_PASSWORD` env vars
  - Connection pool via `pgxpool.New()`
  - Schema auto-creation on startup (CREATE TABLE IF NOT EXISTS):
    - `orders` table: `order_id` (PK), `customer_id`, `status`, `total_amount` (bigint), `currency`, `invoice_id` (nullable), `created_at`, `updated_at`
    - `order_items` table: `id` (serial PK), `order_id` (FK), `sku`, `quantity`, `unit_price_amount`, `unit_price_currency`
    - `sagas` table: `saga_id` (PK), `order_id` (unique), `current_step`, `status`, `reservation_id`, `payment_id`, `created_at`, `updated_at`
    - `idempotency_keys` table: `key` (PK), `order_id`, `created_at`

**Replace in main.go:**
- Remove `var orders = map[string]*Order{}`, `sagas`, `idempotencyKeys` maps and `mu sync.RWMutex`
- Replace all map reads/writes with PostgreSQL queries via pgx
- Use DB transactions for the create-order + saga-init flow
- Use DB updates for saga step transitions and order status changes

**Acceptance:** Ordering service connects to ordering-db; POST /orders persists to DB; GET /orders/{id} reads from DB; saga state persisted; data survives restart.

### Task 2.2: Add customer validation to ordering saga
**File:** `services/ordering/src/main.go`
**What:** Add `customerURL()` helper function (like inventoryURL/paymentURL). Add GET /customers/{customerId} call as the FIRST step in `runCheckoutSaga`, before stock reservation.
**Details:**
- Add `customerURL()` func reading `CUSTOMER_URL` env var, defaulting to `http://customer:5000`
- Add to docker-compose.yml: `CUSTOMER_URL: http://customer:5000` in ordering's environment
- In `runCheckoutSaga`, before the "Step 1: Reserve stock" block, add "Step 0: Validate customer":
  - Call `GET customerURL()/customers/{customerId}` using `doJSON`
  - If status != 200, set order status to Cancelled, return 404-level error (do NOT run compensate since no steps have executed yet)
  - Log the validation result

**Acceptance:** Creating an order with a non-existent customerId fails with an appropriate error before any inventory/payment calls are made. Existing customer IDs (cus_456, cus_001, cus_002) pass validation.

### Task 2.3: Fix COMPENSATION_FAILED to NOT publish OrderCancelled
**File:** `services/ordering/src/main.go`
**What:** In the `compensate()` function (line 527), the `go publishEvent(order.OrderID, "OrderCancelled", order.CustomerID)` is called unconditionally. Move it inside the `else` branch (successful compensation only).
**Details:**
- Change the end of `compensate()`:
  ```go
  if compensationFailed {
      saga.CurrentStep = StepCompensationFailed
      saga.Status = SagaCompensationFailed
      order.Status = StatusCancelled
      log.Printf("[saga %s] COMPENSATION_FAILED ...")
      // Do NOT publish -- manual intervention required
  } else {
      saga.CurrentStep = StepCancelled
      saga.Status = SagaCancelled
      order.Status = StatusCancelled
      log.Printf("[saga %s] COMPENSATION DONE ...")
      go publishEvent(order.OrderID, "OrderCancelled", order.CustomerID)
  }
  ```

**Acceptance:** When compensation fails (e.g., refund endpoint is down), no Kafka event is published. When compensation succeeds, OrderCancelled is still published.

### Task 2.4: Add KafkaEvent fields (totalAmount, currency, invoiceId, reason)
**File:** `services/ordering/src/main.go`
**What:** Extend `KafkaEvent` struct and `publishEvent` function to include richer data.
**Details:**
- Add fields to KafkaEvent struct:
  ```go
  TotalAmount int64  `json:"totalAmount"`
  Currency    string `json:"currency"`
  InvoiceID   string `json:"invoiceId,omitempty"`
  Reason      string `json:"reason,omitempty"`
  ```
- Change `publishEvent` signature to accept these fields: `publishEvent(orderID, eventType, customerID string, totalAmount int64, currency string, invoiceID string, reason string)`
- Update all `publishEvent` call sites:
  - In `runCheckoutSaga` (OrderConfirmed): pass `order.Total.Amount`, `order.Total.Currency`, `invResp.InvoiceID`, `""`
  - In `compensate` (OrderCancelled): pass `order.Total.Amount`, `order.Total.Currency`, `""`, `reason`
  - In `handleCancelOrder` (OrderCancelled): pass `order.Total.Amount`, `order.Total.Currency`, `""`, `"ManualCancellation"`

**Acceptance:** Kafka messages now contain totalAmount, currency, invoiceId (when available), and reason (when applicable). Notification service can read these fields (it already expects them).

### Task 2.5: Add circuit breaker for payment and inventory calls
**File:** `services/ordering/go.mod` -- add `github.com/sony/gobreaker` dependency
**File:** `services/ordering/src/main.go`
**What:** Wrap payment and inventory HTTP calls in circuit breakers using gobreaker.
**Details:**
- Create two `gobreaker.CircuitBreaker` instances: `paymentCB` and `inventoryCB`
- Configure with sensible defaults: MaxRequests=3, Interval=30s, Timeout=60s, ReadyToTrip triggers after 3 consecutive failures
- Wrap `doJSON` calls to payment and inventory endpoints in `cb.Execute(func() (interface{}, error) { ... })`
- When circuit is open, the saga should fail fast and enter compensation

**Acceptance:** After 3 consecutive failures to payment/inventory, subsequent calls fail immediately with circuit-open error. After timeout, circuit enters half-open and allows a test request.

### Task 2.6: Return proper HTTP status codes from POST /orders
**File:** `services/ordering/src/main.go`
**What:** Instead of always returning 201, return error-specific status codes based on saga outcome.
**Details:**
- After `runCheckoutSaga` returns, check the saga/order state:
  - If `order.Status == StatusPaid` -> 201 Created (current behavior)
  - If saga failed due to payment decline (status 402 from payment) -> 402 Payment Required
  - If saga failed due to stock unavailable (status 409 from inventory) -> 409 Conflict
  - If saga failed due to circuit breaker open -> 503 Service Unavailable
  - Other failures -> 500 Internal Server Error
- Need to propagate the failure reason from saga back to the handler. Add a `FailureReason string` and `FailureStatusCode int` field to `SagaState`, set during saga execution when a step fails.

**Acceptance:** POST /orders returns 402 when payment is declined, 409 when stock is insufficient, 503 when circuit breaker is open, 201 on success.

---

## Phase 3: Payment Service Enhancement (independent of Phases 1-2)

### Task 3.1: Implement threshold decline logic
**File:** `services/payment/src/main/java/com/example/payment/service/PaymentService.java`
**What:** Before creating a payment, check if amount >= configurable threshold; if so, throw `PaymentDeclinedException`.
**Details:**
- Read `PAYMENT_DECLINE_THRESHOLD` from environment (e.g., via `@Value("${payment.decline.threshold:#{null}}")` or `System.getenv`)
- In `createPayment()`, after idempotency check but before creating the entity:
  ```java
  Long threshold = getDeclineThreshold();
  if (threshold != null && request.amount().amount() >= threshold) {
      throw new PaymentDeclinedException(
          "Payment declined: amount " + request.amount().amount() + " exceeds threshold " + threshold
      );
  }
  ```
- Add `PAYMENT_DECLINE_THRESHOLD` to docker-compose.yml payment service environment (e.g., `PAYMENT_DECLINE_THRESHOLD: 1000000` -- 10,000.00 in cents)
- Add `payment.decline.threshold=${PAYMENT_DECLINE_THRESHOLD:}` to application.yaml

**Acceptance:** Payments with amount >= threshold return 402; payments below threshold proceed normally; if env var is not set, no threshold is applied.

### Task 3.2: Return 200 (not 201) on idempotent replay
**File:** `services/payment/src/main/java/com/example/payment/controller/PaymentController.java`
**What:** When `createPayment` returns a response for an already-existing payment (idempotent replay), return 200 instead of 201.
**Details:**
- Change `PaymentService.createPayment` to return a wrapper or flag indicating whether this was a new creation or an existing replay. Options:
  - Option A: Return a record `PaymentResult(PaymentResponse response, boolean created)` from service
  - Option B: Have the service throw a specific exception for replay that the controller catches
  - Recommended: Option A. Change return type of `createPayment` to include a `boolean isNew` flag
- In controller: `if (result.created()) return 201; else return 200;`

**Acceptance:** First POST /payments with a given idempotency key returns 201. Second POST with same key returns 200 with same body. Ordering service's saga must accept both 200 and 201 as success (currently accepts 201 and 409 -- update to accept 200 as well).

---

## Phase 4: Notification and Gateway (independent of Phases 1-3, can run in parallel)

### Task 4.1: Notification service -- SQLite dedup + manual Kafka commit
**Files to modify:**
- `services/notification/requirements.txt` -- add `aiosqlite` dependency
- `services/notification/src/app.py` -- replace `processed_events = set()` with SQLite-backed dedup
- `services/notification/Dockerfile` -- add volume mount point for `/data`

**Docker-compose change:**
- Add `volumes: - notification-data:/data` to the notification service
- Add `notification-data:` to the volumes section

**Details for app.py:**
- On startup, create/open SQLite DB at `/data/processed_events.db`
- Create table: `CREATE TABLE IF NOT EXISTS processed_events (event_id TEXT PRIMARY KEY, processed_at TEXT)`
- Replace `if event_id in processed_events` with `SELECT 1 FROM processed_events WHERE event_id = ?`
- Replace `processed_events.add(event_id)` with `INSERT INTO processed_events ...`
- Change Kafka consumer: set `enable_auto_commit=False`
- After successful email send AND SQLite insert, call `await consumer.commit()` manually
- This ensures at-least-once delivery: if the service crashes after email but before commit, the event will be reprocessed but deduped by SQLite

**Acceptance:** Processed events persist across container restarts. Duplicate Kafka messages are deduped. If email fails, the event is not marked as processed and will be retried.

### Task 4.2: Fix CORS origins in kong.yml
**File:** `gateway/kong.yml`
**What:** Change all `origins` from `http://frontend:3000` to `http://localhost:3000` (the browser sees localhost, not the Docker DNS name).
**Details:** Three occurrences to change (ordering, billing, customer CORS plugins).
**Acceptance:** Browser at `http://localhost:3000` can make API calls through the gateway without CORS errors.

### Task 4.3: Add OpenTelemetry plugin to kong.yml
**File:** `gateway/kong.yml`
**What:** Add the OpenTelemetry plugin globally or to each service.
**Details:**
- Add a global plugins section:
  ```yaml
  plugins:
    - name: opentelemetry
      config:
        endpoint: http://otel-collector:4318/v1/traces
        resource_attributes:
          service.name: kong-gateway
  ```
- Note: Kong's OpenTelemetry plugin may require the `kong-plugin-opentelemetry` to be installed. Check if the Kong image in the gateway Dockerfile supports it natively (Kong 3.4+ has built-in OTEL support).

**Acceptance:** Kong sends traces to otel-collector; traces appear in Jaeger UI.

---

## Phase Dependency Summary

```
Phase 0 (infrastructure)
    |
    +---> Phase 1 (Java DB migrations -- 3 tasks in parallel)
    |         1.1 Inventory DB
    |         1.2 Billing DB  
    |         1.3 Customer DB
    |
    +---> Phase 2 (Ordering changes -- sequential within, parallel with Phase 1)
    |         2.1 Ordering DB migration (depends on Phase 0)
    |         2.2 Customer validation (depends on 2.1 for DB, and Phase 1.3 for customer service)
    |         2.3 Fix COMPENSATION_FAILED (independent)
    |         2.4 KafkaEvent fields (independent)
    |         2.5 Circuit breaker (independent)
    |         2.6 Proper HTTP status codes (depends on 2.5 for CB, 2.2 for customer validation)
    |
    +---> Phase 3 (Payment -- independent)
    |         3.1 Threshold decline
    |         3.2 Idempotent replay 200
    |
    +---> Phase 4 (Notification + Gateway -- independent)
              4.1 SQLite dedup
              4.2 CORS fix
              4.3 OTel plugin
```

**Tasks that can run fully in parallel (after Phase 0):**
- Task 1.1, 1.2, 1.3 (all Java DB migrations)
- Task 2.3, 2.4, 2.5 (independent ordering fixes)
- Task 3.1, 3.2 (payment changes)
- Task 4.1, 4.2, 4.3 (notification + gateway)

**Sequential dependencies:**
- Phase 0 must complete before any DB migration starts
- Task 2.1 before 2.2 (need DB before adding customer validation query)
- Task 2.5 before 2.6 (need CB before mapping its errors to HTTP codes)
- Task 3.2 requires coordinated change in ordering service (accept 200 from payment)

---

## Guardrails

### Must Have
- All existing HTTP contracts (status codes, JSON shapes) preserved unless explicitly changed by a gap fix
- All services pass `GET /health` -> `{"status": "ok"}`
- `docker compose up --build` succeeds with all services starting cleanly
- Idempotency behavior preserved across all services
- Seed data for inventory SKUs and customer records loaded on first startup

### Must NOT Have
- No hardcoded database credentials (use env vars from .env)
- No breaking changes to Kafka event format (only additive fields)
- No removal of OpenTelemetry instrumentation
- No changes to service port mappings

---

## Success Criteria

1. `docker compose up --build` starts all services including 5 PostgreSQL instances and kafka-init
2. POST /orders with valid customer succeeds end-to-end (order -> inventory -> payment -> billing -> kafka event)
3. POST /orders with invalid customer fails before inventory reservation
4. POST /orders with amount >= threshold returns 402
5. POST /orders with insufficient stock returns 409
6. Compensation failure does NOT publish OrderCancelled event
7. Kafka events include totalAmount, currency, invoiceId, reason fields
8. Notification service dedup survives container restart
9. CORS works from localhost:3000
10. All data survives `docker compose restart` (persistent in PostgreSQL/SQLite)
