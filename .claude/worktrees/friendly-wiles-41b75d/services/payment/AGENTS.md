<!-- Parent: ../AGENTS.md -->
<!-- Generated: 2026-04-09 | Updated: 2026-04-09 -->

# services/payment/

## Purpose

Java + Spring Boot microservice that owns the **Payment aggregate**. Passive responder — only called by the Ordering saga orchestrator. Simulates a payment gateway: approves amounts below a configurable threshold (`PAYMENT_APPROVAL_THRESHOLD`), declines the rest. Enforces idempotency on all write operations. Port 5002.

## Key Files

| File | Description |
|------|-------------|
| `Dockerfile` | Multi-stage Maven build: `maven:3-eclipse-temurin-21` build → `eclipse-temurin:21-jre` runtime |
| `pom.xml` | Maven project descriptor: Spring Boot parent, `swagger-request-validator` dependency |
| `readme.md` | Service-specific notes, environment variable reference, approval threshold explanation |
| `src/main/java/com/example/payment/PaymentApplication.java` | Spring Boot entry point (`@SpringBootApplication`) |
| `src/main/java/com/example/payment/HealthController.java` | `GET /health` → `{"status": "ok"}` |
| `src/main/resources/application.properties` | Spring config: server port, DB datasource, JPA settings |

## For AI Agents

### Working In This Directory
- **Passive service** — never initiate outbound HTTP calls to other services
- `POST /payments` must check `Idempotency-Key` header first; if key already seen, return stored result with 200
- Approval logic: `amount < PAYMENT_APPROVAL_THRESHOLD` → 201 Captured; otherwise → 402 Declined
- `swagger-request-validator` is wired as a servlet filter; ensure `docs/api-specs/payment.yaml` is on the classpath at `src/main/resources/`
- Cap JVM heap with `JAVA_TOOL_OPTIONS=-Xmx256m` in docker-compose to reduce memory footprint

### Testing Requirements
- `docker compose build payment` — verify Maven build succeeds
- `curl http://localhost:5002/health` → `{"status": "ok"}`
- Test idempotency: same `Idempotency-Key` on two identical `POST /payments` → second returns 200 with original result

### Common Patterns
- `@RestController` with `@RequestMapping("/payments")`
- `@Transactional` on write operations
- Idempotency key stored in a dedicated `idempotency_keys` table in the Payment DB
- Environment variables: `DATABASE_URL`, `DATABASE_USERNAME`, `DATABASE_PASSWORD`, `PAYMENT_APPROVAL_THRESHOLD`

## Dependencies

### Internal
- `docs/api-specs/payment.yaml` — loaded by `swagger-request-validator` for request validation
- Ordering service — sole caller

### External
- Spring Boot 3.x — framework
- `swagger-request-validator` (Atlassian) — OpenAPI request validation servlet filter
- PostgreSQL — Payment DB at port 5433
- `opentelemetry-spring-boot-starter` — distributed tracing (observability)

<!-- MANUAL: Any manually added notes below this line are preserved on regeneration -->
