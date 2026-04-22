<!-- Parent: ../AGENTS.md -->
<!-- Generated: 2026-04-09 | Updated: 2026-04-09 -->

# scripts/

## Purpose

Utility shell scripts for project initialization, smoke testing, and integration testing. These are development and demo helpers — they are not mounted into any container and run on the host.

## Key Files

| File | Description |
|------|-------------|
| `init.sh` | One-shot setup: copies `.env.example` → `.env` if missing, then runs `docker compose up --build` |
| `gateway-smoke-test.sh` | Fires HTTP requests through Kong to verify all exposed routes are reachable and return expected status codes |
| `test-notification.sh` | End-to-end integration test for the Notification Service: creates orders, publishes Kafka events, and verifies email flow |

## For AI Agents

### Working In This Directory
- Scripts must be POSIX-compatible (`#!/bin/sh`) unless a specific shell is required
- Make scripts executable: `chmod +x scripts/<name>.sh`
- Do not store secrets in scripts — reference `.env` variables instead
- Smoke test script should test all three gateway-exposed services: Ordering, Billing, Customer
- Integration tests test the event-driven flow (Kafka → Notification)

### Testing Requirements
- Run `scripts/init.sh` on a clean clone to verify setup works end-to-end
- `scripts/gateway-smoke-test.sh` should exit 0 when all services are healthy
- `scripts/test-notification.sh` should verify end-to-end order → Kafka → notification flow

### Common Patterns
- Scripts wait for services to be healthy using `curl` retry loops before sending test requests
- Use `docker compose exec` to run commands inside containers rather than assuming host tools
- Integration tests use colored output for pass/fail/info messages

## Dependencies

### Internal
- `docker-compose.yml` — scripts assume containers are running
- `gateway/kong.yml` — smoke test routes match routes declared there
- `.env` — environment variables for service URLs and Kafka configuration

<!-- MANUAL: Any manually added notes below this line are preserved on regeneration -->

