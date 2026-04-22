# Ordering Service

## Overview

The Ordering Service is the saga orchestrator for the checkout flow. It manages order creation, validates requests, and publishes order events (`OrderConfirmed`, `OrderCancelled`) to Apache Kafka for downstream services like Notification.

## Tech Stack

- **Language:** Go 1.22
- **Framework:** Chi (HTTP router)
- **Message Broker:** Apache Kafka (producer)
- **Event Streaming:** kafka-go library

## Architecture

The Ordering Service is responsible for:
1. **Accept order requests** from the frontend via the API Gateway
2. **Create orders** and assign unique order IDs
3. **Publish events** to the `ordering.events` Kafka topic:
   - `OrderConfirmed` — when an order is successfully created
   - `OrderCancelled` — when an order is cancelled (manual or due to saga compensation)
4. **Expose health check** for service readiness verification

## Endpoints

### GET `/health`
Returns service health status.

**Response:**
```json
{
  "status": "ok"
}
```

### POST `/orders`
Create a new order and publish `OrderConfirmed` event to Kafka.

**Request:**
```json
{
  "customerId": "cus_456",
  "totalAmount": 250000,
  "currency": "VND",
  "items": [
    {
      "productId": "prod_001",
      "quantity": 2
    }
  ]
}
```

**Response:**
```json
{
  "orderId": "ord_a1b2c3d4",
  "customerId": "cus_456",
  "status": "pending",
  "amount": 250000,
  "currency": "VND"
}
```

The service returns immediately with status `"pending"`. The `OrderConfirmed` event is published asynchronously to Kafka after 1 second.

### PUT `/orders/{orderId}/cancel`
Cancel an order and publish `OrderCancelled` event to Kafka.

**Query Parameters:**
- `reason` (optional): One of `PaymentDeclined`, `InsufficientStock`, `BillingFailed`, `ManualCancellation` (default: `ManualCancellation`)

**Response:**
```json
{
  "status": "cancelled",
  "reason": "PaymentDeclined"
}
```

## Environment Variables

```bash
KAFKA_BOOTSTRAP_SERVERS=kafka:9092              # Kafka broker address (default: kafka:9092)
KAFKA_TOPIC=ordering.events                     # Topic for publishing events (default: ordering.events)
```

## Event Schemas

### OrderConfirmed Event
Published to `ordering.events` topic after order creation.

```json
{
  "eventId": "550e8400-e29b-41d4-a716-446655440000",
  "eventType": "OrderConfirmed",
  "occurredAt": "2026-04-09T10:15:30Z",
  "orderId": "ord_a1b2c3d4",
  "customerId": "cus_456",
  "totalAmount": 250000,
  "currency": "VND"
}
```

### OrderCancelled Event
Published to `ordering.events` topic when an order is cancelled.

```json
{
  "eventId": "550e8400-e29b-41d4-a716-446655440001",
  "eventType": "OrderCancelled",
  "occurredAt": "2026-04-09T10:15:30Z",
  "orderId": "ord_a1b2c3d4",
  "customerId": "cus_456",
  "totalAmount": 250000,
  "currency": "VND",
  "reason": "PaymentDeclined"
}
```

## Message Key Strategy

All Kafka messages use `orderId` as the key to ensure:
- Per-order message ordering guarantees
- Single consumer per order for sequential processing
- Load balancing across consumer instances

## Asynchronous Event Publishing

Events are published asynchronously in Go goroutines to avoid blocking HTTP responses:
- Order API returns immediately
- `OrderConfirmed` event published after ~1 second
- Notification Service picks up event from Kafka independently

## Running

```bash
# Build and run via Docker Compose
docker compose up --build ordering

# Or run all services
docker compose up --build

# Check logs
docker compose logs -f ordering
```

## Testing

### Health Check
```bash
curl http://localhost:5001/health
```

### Create Order
```bash
curl -X POST http://localhost:5001/orders \
  -H "Content-Type: application/json" \
  -d '{
    "customerId": "cus_test",
    "totalAmount": 250000,
    "currency": "VND",
    "items": [{"productId": "prod_001", "quantity": 2}]
  }'
```

### Cancel Order
```bash
curl -X PUT "http://localhost:5001/orders/ord_a1b2c3d4/cancel?reason=PaymentDeclined"
```

### Run Full Integration Test
```bash
bash scripts/test-notification.sh
```

## Dependencies

- **Apache Kafka:** For publishing `OrderConfirmed` and `OrderCancelled` events
- **Notification Service:** Subscribes to events and sends emails (async, no direct dependency)

## Notes

- Orders receive immediate responses with `status: "pending"`
- Events are published asynchronously to Kafka
- Kafka guarantees at-least-once delivery; Notification Service deduplicates on `eventId`
- Order IDs are generated with UUID (truncated for readability)
