# Notification Service

## Overview

The Notification Service is an event-driven microservice responsible for sending transactional emails to customers. It consumes events from Apache Kafka (specifically `OrderConfirmed` and `OrderCancelled` events) and sends confirmation or failure notifications via Brevo SMTP.

When customer data is not available yet, it can fall back to a fixed recipient address via `NOTIFICATION_TO_ADDRESS`.

## Tech Stack

- **Language:** Python 3.12
- **Framework:** FastAPI
- **Message Broker:** Apache Kafka (KRaft mode)
- **Email:** Brevo SMTP
- **Observability:** OpenTelemetry (traces, metrics)

## Architecture

```
Kafka Topic (ordering.events)
         ↓
    Notification Service
         ↓
    Fetch Customer Email (Customer Service)
         ↓
    Send Email (Brevo SMTP)
```

### Event-Driven Pattern

The service operates independently of the critical checkout path:
- Consumes events from Kafka topic `ordering.events` asynchronously
- Handles `OrderConfirmed` and `OrderCancelled` event types
- Deduplicates events by `eventId` to ensure at-most-once email delivery (Kafka guarantees at-least-once)
- Fetches customer email from the Customer Service
- Sends transactional emails via Brevo SMTP

### Failure Handling

- **Failed email delivery:** Logged but does not trigger saga compensation (notifications are non-critical)
- **Missing customer email:** Logged as a warning; event is skipped
- **No customer DB/API yet:** Uses `NOTIFICATION_TO_ADDRESS` as a fallback recipient
- **Kafka connection loss:** Consumer reconnects automatically; events are replayed from last committed offset

## Endpoints

### GET `/health`
Returns service health status.

**Response:**
```json
{
  "status": "ok"
}
```

## Environment Variables

Required environment variables (set in `.env`):

```bash
# Kafka Configuration
KAFKA_BOOTSTRAP_SERVERS=kafka:9092          # Kafka broker address (default: local)
KAFKA_TOPIC=ordering.events                 # Topic to consume from

# Email Configuration (Brevo SMTP)
SMTP_HOST=smtp-relay.brevo.com              # SMTP server
SMTP_PORT=587                               # SMTP port (usually 587 for TLS)
SMTP_USER=your-brevo-login                  # Brevo SMTP username
SMTP_PASSWORD=your-brevo-password           # Brevo SMTP password
SENDER_EMAIL=noreply@yourdomain.com         # From address for emails

# Internal Services
CUSTOMER_SERVICE_URL=http://customer:5000   # Customer Service for fetching emails
NOTIFICATION_TO_ADDRESS=qa-inbox@example.com # Fallback inbox if customer lookup fails

# Observability
OTEL_EXPORTER_OTLP_ENDPOINT=http://otel-collector:4318  # OpenTelemetry collector
```

## Event Schemas

### OrderConfirmed Event

```json
{
  "eventId": "uuid",
  "eventType": "OrderConfirmed",
  "occurredAt": "2026-04-09T10:15:30Z",
  "orderId": "ord_123",
  "customerId": "cus_456",
  "totalAmount": 250000,
  "currency": "VND"
}
```

**Email:** Order confirmation with order details

### OrderCancelled Event

```json
{
  "eventId": "uuid",
  "eventType": "OrderCancelled",
  "occurredAt": "2026-04-09T10:15:30Z",
  "orderId": "ord_123",
  "customerId": "cus_456",
  "reason": "PaymentDeclined|InsufficientStock|BillingFailed|ManualCancellation",
  "totalAmount": 250000,
  "currency": "VND"
}
```

**Email:** Order cancellation notice with reason and refund information

## Event Deduplication

Events are deduplicated in memory using the `eventId` field to prevent sending duplicate emails when Kafka redelivers messages. In production, consider using Redis for distributed deduplication across multiple instances.

## Running

```bash
# Build and run via Docker Compose
docker compose up --build notification

# Or run all services
docker compose up --build

# Check logs
docker compose logs -f notification
```

## Testing

### Health Check
```bash
curl http://localhost:5006/health
```

### Verify Event Consumption
Check logs for:
- Kafka consumer startup
- Event processing messages
- Email sending confirmations

```bash
docker compose logs notification | grep "Processing\|sent to"
```

## Dependencies

The service depends on:
- **Kafka:** For receiving events
- **Customer Service:** For fetching customer email addresses
- **Brevo SMTP:** For sending emails (external)

## Notes

- The service is **asynchronous** and does NOT block the critical checkout path
- Email failures do **NOT** trigger saga compensation (notifications are informational)
- All communications are logged for audit purposes
- OpenTelemetry traces all Kafka message processing and email operations
