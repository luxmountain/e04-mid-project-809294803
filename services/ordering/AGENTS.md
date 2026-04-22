<!-- Parent: ../AGENTS.md -->
<!-- Generated: 2026-04-09 | Updated: 2026-04-09 -->

# services/ordering/

## Purpose

Go + Chi microservice that owns the **Order aggregate** and the **PaymentSaga orchestrator**. This is the only service that initiates inter-service calls. It is the entry point for the entire checkout flow: it coordinates Inventory, Payment, Billing, and Customer in sequence, handles compensation on failure, and publishes `OrderConfirmed` / `OrderCancelled` events to Kafka. Port 5001.

## Key Files

| File | Description |
|------|-------------|
| `Dockerfile` | Multi-stage Go build: `golang:alpine` build → minimal `alpine` runtime image |
| `go.mod` | Go module definition; declares `github.com/go-chi/chi/v5` dependency |
| `go.sum` | Dependency checksums |
| `readme.md` | Service-specific developer notes and environment variable reference |
| `src/main.go` | Application entry point: Chi router setup, `/health` endpoint, future saga handler wiring |

## For AI Agents

### Working In This Directory
- **This service is the saga orchestrator** — all inter-service HTTP calls originate here. Do not add outbound calls to other services.
- Saga steps must propagate `X-Correlation-ID` and `Idempotency-Key` headers to downstream services
- Idempotency keys are derived as `<sagaId>-<stepName>` (e.g. `saga-abc123-reserve`, `saga-abc123-pay`)
- Use `kin-openapi` middleware to validate incoming requests against `docs/api-specs/ordering.yaml` at startup
- Kafka producer publishes to topic `ordering.events` with key = `orderId`
- On payment failure: release stock → cancel order → produce `OrderCancelled` → return 402
- `PaymentSaga` state must be persisted to the Ordering DB after every step transition (crash recovery)

### Testing Requirements
- `docker compose build ordering` — verify Go build succeeds
- `curl http://localhost:5001/health` → `{"status": "ok"}`
- Happy-path: `POST /orders` with valid payload → 201, order status `Paid`, Kafka event produced
- Failure-path: order above payment threshold → 402, stock released, order status `Cancelled`

### Common Patterns
- Chi router with explicit JSON encoding (`json.NewEncoder(w).Encode(...)`)
- Errors returned as `{"error": "message"}` JSON with appropriate HTTP status
- Environment variables: `PAYMENT_SERVICE_URL`, `INVENTORY_SERVICE_URL`, `BILLING_SERVICE_URL`, `CUSTOMER_SERVICE_URL`, `KAFKA_BROKER`, `DATABASE_URL`

## Dependencies

### Internal
- `docs/api-specs/ordering.yaml` — loaded for request validation
- `services/payment/`, `services/inventory/`, `services/billing/`, `services/customer/` — called via HTTP during saga execution
- Kafka (`ordering.events` topic) — publishes domain events

### External
- `github.com/go-chi/chi/v5` — HTTP router
- `go.opentelemetry.io/otel` — distributed tracing (observability)
- `kin-openapi` — OpenAPI request validation middleware

<!-- MANUAL: Any manually added notes below this line are preserved on regeneration -->
