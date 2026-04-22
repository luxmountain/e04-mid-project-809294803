<!-- Parent: ../AGENTS.md -->
<!-- Generated: 2026-04-09 | Updated: 2026-04-09 -->

# services/billing/

## Purpose

Java + Spring Boot microservice that owns the **Invoice aggregate**. Generates invoice records after a successful payment capture. Called by the Ordering saga as the third step (after payment). Passive responder. Port 5004.

## Key Files

| File | Description |
|------|-------------|
| `Dockerfile` | Multi-stage Maven build → minimal JRE runtime image |
| `pom.xml` | Maven project descriptor with Spring Boot and `swagger-request-validator` |
| `readme.md` | Service notes: invoice numbering, tax computation, environment variables |
| `src/main/java/com/example/billing/BillingApplication.java` | Spring Boot entry point (`@SpringBootApplication`) |
| `src/main/java/com/example/billing/HealthController.java` | `GET /health` → `{"status": "ok"}` |
| `src/main/resources/application.properties` | Server port, DB datasource settings |

## For AI Agents

### Working In This Directory
- **Passive service** — never initiate outbound HTTP calls
- `POST /invoices` requires an `Idempotency-Key` header — duplicate keys return the original 201 with 200
- Invoice numbers must be sequential and gap-free (use a DB sequence, not UUID)
- Invariant: an invoice can only be issued against an order that is in `Paid` state — validate `orderId` reference before creating
- `GET /invoices/{id}` must support both `application/json` and `application/pdf` response (content negotiation via `Accept` header)

### Testing Requirements
- `docker compose build billing` — verify Maven build
- `curl http://localhost:5004/health` → `{"status": "ok"}`
- Test idempotency: same `Idempotency-Key` on two `POST /invoices` → second call returns original result

### Common Patterns
- `Invoice` entity: `invoiceId`, `orderId`, `invoiceNumber` (sequential), `issuedAt`, `taxBreakdown`, `totalAmount`
- PDF generation (if implemented): use a lightweight library, store in the DB or as a blob reference
- Environment variables: `DATABASE_URL`, `DATABASE_USERNAME`, `DATABASE_PASSWORD`

## Dependencies

### Internal
- `docs/api-specs/billing.yaml` — request validation contract
- Ordering service — sole caller

### External
- Spring Boot 3.x
- `swagger-request-validator` (Atlassian)
- PostgreSQL — Billing DB at port 5435
- `opentelemetry-spring-boot-starter` — observability

<!-- MANUAL: Any manually added notes below this line are preserved on regeneration -->
