# API Gateway

## Overview

The gateway is implemented with Kong in DB-less declarative mode.
It is the single entry point for frontend traffic and routes requests to internal services.

## Responsibilities

- Request routing to exposed services
- Correlation ID injection (`X-Correlation-ID`)
- Rate limiting on order creation path
- CORS policy for browser clients

## Tech Stack

| Component  | Choice             |
|------------|--------------------|
| Approach   | Kong 3.x (OSS), DB-less |

## Routing Table

| External Path        | Target Service | Internal URL                   |
|----------------------|----------------|--------------------------------|
| `/api/orders`        | Ordering       | `http://ordering:5000`         |
| `/api/invoices`      | Billing        | `http://billing:5000`          |
| `/api/customers`     | Customer       | `http://customer:5000`         |

## Running

```bash
# From project root
docker compose up gateway --build
```

Proxy URL (inside Compose network): `http://gateway:8000`
Admin URL (inside Compose network): `http://gateway:8001`

## Configuration

Kong config lives in `gateway/kong.yml` and is loaded at startup.
Services are reached over Docker Compose DNS by service name.

## Notes

- Payment, Inventory, and Notification are internal-only and not exposed via gateway routes.
