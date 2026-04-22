<!-- Parent: ../AGENTS.md -->
<!-- Generated: 2026-04-09 | Updated: 2026-04-09 -->

# docs/api-specs/events/

## Purpose

JSON Schema files for Kafka event contracts. These are the authoritative schemas for all integration events published to Kafka. Owned by the producing service's author (Ordering). Versioned and reviewed on PRs alongside REST contracts, maintaining spec-first discipline for event-driven communication.

## Key Files

| File | Description |
|------|-------------|
| `order-confirmed.schema.json` | JSON Schema for the `OrderConfirmed` event published to `ordering.events` topic on happy-path checkout completion |

## For AI Agents

### Working In This Directory
- Event schemas are **owned by the Ordering service author** (the Kafka producer) — changes require approval from that owner
- The Notification service validates every incoming Kafka message against `order-confirmed.schema.json` using Python's `jsonschema` library before processing
- When adding a new event type (e.g. `OrderCancelled`), add a new `<event-name>.schema.json` file here and update the Notification consumer to handle it
- Schema evolution: prefer additive changes (new optional fields); removing or renaming required fields is a breaking change

### Common Patterns
- Schema structure: `eventId` (UUID), `eventType` (string enum), `occurredAt` (ISO 8601), then event-specific fields
- `eventId` is used by Notification for deduplication — it must be globally unique per event occurrence
- Example `OrderConfirmed` fields: `orderId`, `customerId`, `totalAmount` (integer, minor units), `currency` (ISO 4217), `invoiceId`

## Dependencies

### Internal
- `services/ordering/` — produces events conforming to these schemas
- `services/notification/` — consumes and validates events against these schemas

<!-- MANUAL: Any manually added notes below this line are preserved on regeneration -->
