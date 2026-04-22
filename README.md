# Microservices Assignment Project

[![Stars](https://img.shields.io/github/stars/hungdn1701/microservices-assignment-starter?style=social)](https://github.com/hungdn1701/microservices-assignment-starter/stargazers)
[![Forks](https://img.shields.io/github/forks/hungdn1701/microservices-assignment-starter?style=social)](https://github.com/hungdn1701/microservices-assignment-starter/network/members)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](LICENSE)

> Team project for the Software Engineering Service-Oriented assignment.
> This repository contains a Docker-first microservices skeleton with Frontend, API Gateway, and five named backend services, along with analysis/design and OpenAPI documentation.

> **New to this repo?** See [`GETTING_STARTED.md`](GETTING_STARTED.md) for setup instructions and workflow guide.

---

## Team Members

| Name | Student ID | Role | Contribution |
|------|------------|------|-------------|
| Đinh Quyết Thắng | B22DCCN809 |  |  |
| Nguyễn Hoàng Tùng | B22DCDT294 |  |  |
| Phạm Ninh Phương Thảo | B22DCCN803 |  |  |

## Business Scope

The system automates a checkout process where order placement coordinates inventory reservation, payment capture, and invoice creation. After a successful checkout, an OrderConfirmed event is published to Kafka and consumed by Notification to send email confirmation.

Key qualities:
- Saga orchestration in Ordering with compensation on failure
- Database per service boundaries
- Idempotency-Key on write commands to avoid duplicate side effects
- Health endpoint on every service for readiness checks

## Architecture Summary

| Component | Responsibility | Tech Stack | Port |
|------|------|------|------|
| Frontend | Checkout UI | React + Vite | 3000 |
| API Gateway | External entry point and cross-cutting concerns | Kong OSS | 8080 |
| Ordering | Order aggregate and saga orchestrator | Go + Chi | 5001 |
| Payment | Payment aggregate and approval rule | Java + Spring Boot | 5002 |
| Inventory | Stock reservations reserve/commit/release | Java + Spring Boot | 5003 |
| Billing | Invoice aggregate | Java + Spring Boot | 5004 |
| Customer | Customer profile reads | Java + Spring Boot | 5005 |
| Notification | Kafka consumer and SMTP sender | Python + FastAPI | 5006 |
| Kafka | Event transport for ordering.events | Apache Kafka | 9092 |

Detailed diagrams and sequence flows are in [docs/architecture.md](docs/architecture.md).

## Run

1. Copy environment values

    cp .env.example .env

2. Build and start containers

    docker compose up --build

3. Optional: run gateway smoke test

    ./scripts/gateway-smoke-test.sh

## Health Checks

Each service must expose GET /health returning {"status":"ok"}.

Examples from Docker Compose network:
- http://ordering:5000/health
- http://payment:5000/health
- http://inventory:5000/health
- http://billing:5000/health
- http://customer:5000/health
- http://notification:5000/health

## API Contracts

OpenAPI service contracts:
- [docs/api-specs/ordering.yaml](docs/api-specs/ordering.yaml)
- [docs/api-specs/payment.yaml](docs/api-specs/payment.yaml)
- [docs/api-specs/inventory.yaml](docs/api-specs/inventory.yaml)
- [docs/api-specs/billing.yaml](docs/api-specs/billing.yaml)
- [docs/api-specs/customer.yaml](docs/api-specs/customer.yaml)
- [docs/api-specs/shared-types.yaml](docs/api-specs/shared-types.yaml)

Event contract for Notification consumer:
- [docs/api-specs/events/order-confirmed.schema.json](docs/api-specs/events/order-confirmed.schema.json)

## Repo Structure

- [frontend](frontend)
- [gateway](gateway)
- [services](services)
- [docs](docs)
- [scripts](scripts)

## License

This project uses the [MIT License](LICENSE).

> Template by [Hung Dang](https://github.com/hungdn1701) · [Template guide](GETTING_STARTED.md)

