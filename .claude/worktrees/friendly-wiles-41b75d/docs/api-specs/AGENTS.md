<!-- Parent: ../AGENTS.md -->
<!-- Generated: 2026-04-09 | Updated: 2026-04-09 -->

# docs/api-specs/

## Purpose

OpenAPI 3.1 YAML files that serve as the **authoritative API contracts** for every HTTP service. Spec-first workflow: specs are written and agreed upon before implementation begins. Each service loads its own spec at startup for request validation. Changes to a spec that affect another service require a pull request approved by that service's owner.

## Key Files

| File | Description |
|------|-------------|
| `ordering.yaml` | Ordering Service API: `POST /orders`, `GET /orders/{id}`, `GET /orders/{id}/saga-state`, `POST /orders/{id}/cancel` |
| `payment.yaml` | Payment Service API: `POST /payments`, `GET /payments/{id}`, `POST /payments/{id}/refund` |
| `inventory.yaml` | Inventory Service API: `POST /reservations`, commit/release sub-resources, `GET /stock/{sku}` |
| `billing.yaml` | Billing Service API: `POST /invoices`, `GET /invoices/{id}` |
| `customer.yaml` | Customer Service API: `GET /customers/{id}` (read-only in checkout flow) |
| `shared-types.yaml` | Common schemas: `Money` (minor-unit integer + ISO 4217 currency), `Address`, `OrderStatus` |

## Subdirectories

| Directory | Purpose |
|-----------|---------|
| `events/` | JSON Schema files for Kafka event contracts (see `events/AGENTS.md`) |

## For AI Agents

### Working In This Directory
- **Never add an endpoint in code without adding it here first** — spec-first is enforced by request-validation middleware in each service
- All money amounts must use `$ref: "./shared-types.yaml#/components/schemas/Money"` — never define a local money type
- Write endpoints on Payment, Inventory, and Billing must declare `Idempotency-Key` as a required header parameter
- `GET /health` is intentionally omitted from specs — it is an infrastructure endpoint, not a business API
- Validate a spec before committing: `npx @redocly/cli lint docs/api-specs/<file>.yaml`

### Testing Requirements
- Validate all specs resolve cleanly (no broken `$ref` paths)
- Ordering service validates incoming requests with `kin-openapi` at startup — a malformed spec will crash it
- Java services validate with `swagger-request-validator` — same consequence

### Common Patterns
- All specs use `openapi: "3.1.0"` header
- Error responses follow a consistent shape: `{ "error": "string", "code": "string" }`
- Idempotency pattern: duplicate `Idempotency-Key` returns the original response with `200` instead of `201`

## Dependencies

### Internal
- `services/ordering/src/` — loads `ordering.yaml` via `kin-openapi`
- `services/payment/`, `services/inventory/`, `services/billing/`, `services/customer/` — load their specs via `swagger-request-validator`

### External
- OpenAPI 3.1 specification — `https://spec.openapis.org/oas/v3.1.0`

<!-- MANUAL: Any manually added notes below this line are preserved on regeneration -->
