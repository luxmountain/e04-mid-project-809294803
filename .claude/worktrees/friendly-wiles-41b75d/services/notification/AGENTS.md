<!-- Parent: ../AGENTS.md -->
<!-- Generated: 2026-04-09 | Updated: 2026-04-09 -->

# services/notification/

## Purpose

Python + FastAPI microservice that consumes Kafka events from the `ordering.events` topic and sends transactional emails via Brevo SMTP relay. Stateless except for a SQLite dedup store (`/data/processed_events.db`) that prevents duplicate emails on Kafka at-least-once redelivery. Port 5006.

## Key Files

| File | Description |
|------|-------------|
| `Dockerfile` | Python slim image, installs `requirements.txt`, runs `uvicorn` |
| `requirements.txt` | Python dependencies: `fastapi`, `uvicorn`, `aiokafka`, `aiosmtplib`, `jsonschema` |
| `readme.md` | Service notes: Kafka consumer config, email template, Brevo setup, dedup logic |
| `src/app.py` | FastAPI app: `/health` endpoint + Kafka consumer startup via `asyncio` lifespan |

## For AI Agents

### Working In This Directory
- **Kafka consumer pattern**: poll `ordering.events`, check dedup store, render email, SMTP send, mark as processed, commit offset — in that exact order
- **Do NOT commit the Kafka offset before a successful SMTP send** — uncommitted offset means Kafka redelivers on crash, giving free retry
- Dedup store is a SQLite file at `/data/processed_events.db` on a named Docker volume — do not put it inside the container filesystem (lost on restart)
- Validate incoming Kafka events against `docs/api-specs/events/order-confirmed.schema.json` using `jsonschema` before processing
- The `To:` address comes from `NOTIFICATION_TO_ADDRESS` env var — never hardcode or pull from Customer service for the demo

### Testing Requirements
- `docker compose build notification` → verify pip install succeeds
- `curl http://localhost:5006/health` → `{"status": "ok"}`
- End-to-end: place a successful order → confirm email arrives at `NOTIFICATION_TO_ADDRESS` or appears in Brevo delivery log
- Idempotency test: replay same Kafka event with same `eventId` → no duplicate email sent

### Common Patterns
- `asyncio` lifespan for Kafka consumer startup: `@asynccontextmanager async def lifespan(app)`
- Consumer group: `notification-service` (allows horizontal scaling)
- SMTP via `aiosmtplib` with STARTTLS on port 587
- Email template: plain-text Python f-string, no template engine
- Environment variables: `KAFKA_BROKER`, `SMTP_HOST`, `SMTP_PORT`, `SMTP_USERNAME`, `SMTP_API_KEY`, `SMTP_FROM_ADDRESS`, `NOTIFICATION_TO_ADDRESS`

## Dependencies

### Internal
- `docs/api-specs/events/order-confirmed.schema.json` — validates incoming Kafka event schema
- Kafka `ordering.events` topic — event source (produced by Ordering service)

### External
- FastAPI + uvicorn — HTTP server (health endpoint only)
- aiokafka — async Kafka consumer
- aiosmtplib — async SMTP client
- jsonschema — event schema validation
- SQLite — dedup store (no extra container needed)
- Brevo SMTP relay — `smtp-relay.brevo.com:587`
- `opentelemetry-sdk` + `opentelemetry-instrumentation-fastapi` — observability

<!-- MANUAL: Any manually added notes below this line are preserved on regeneration -->
