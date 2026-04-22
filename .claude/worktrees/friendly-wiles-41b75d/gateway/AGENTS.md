<!-- Parent: ../AGENTS.md -->
<!-- Generated: 2026-04-09 | Updated: 2026-04-09 -->

# gateway/

## Purpose

Kong 3.x API Gateway running in **DB-less declarative mode**. Single entry point for all external traffic. Handles CORS, rate limiting, and correlation ID injection so individual services only implement business logic. The entire edge topology lives in `kong.yml` — no database, no admin API calls at startup.

## Key Files

| File | Description |
|------|-------------|
| `kong.yml` | Declarative config: services, routes, plugins (correlation-id, rate-limiting, cors). Mounted read-only into the Kong container. |
| `Dockerfile` | Copies `kong.yml` into the Kong image |
| `readme.md` | Gateway-specific notes and plugin explanations |

## Subdirectories

| Directory | Purpose |
|-----------|---------|
| `src/` | Reserved for future declarative config fragments (currently empty) |

## For AI Agents

### Working In This Directory
- **Only services exposed at the gateway:** Ordering (`/api/orders`), Billing (`/api/invoices`), Customer (`/api/customers`). Payment, Inventory, and Notification are internal only.
- Adding a new public route requires: (1) a new `services` entry in `kong.yml`, (2) adding `correlation-id` and `cors` plugins, (3) updating `docs/architecture.md` §3 communication matrix
- `strip_path: false` is set on all routes so the full path (`/api/orders`) reaches the upstream service unchanged
- After modifying `kong.yml`, rebuild: `docker compose build gateway && docker compose up gateway`
- Validate declarative config syntax: `docker run --rm -v $(pwd)/gateway/kong.yml:/kong.yml kong:3 kong config parse /kong.yml`

### Testing Requirements
- `GET http://localhost:8001` (admin API) to verify Kong loaded config correctly
- `curl http://localhost:8080/api/orders` should reach the Ordering service
- Run `scripts/gateway-smoke-test.sh` after any route change

### Common Patterns
- Every route gets `correlation-id` plugin with `header_name: X-Correlation-ID`, `generator: uuid`, `echo_downstream: true`
- Rate limiting uses `policy: local` (in-memory, suitable for single-instance DB-less mode)
- CORS `headers` list must include `Idempotency-Key` and `X-Correlation-ID` for all write endpoints

## Dependencies

### Internal
- `docs/architecture.md` §5 — gateway config is documented there; keep in sync
- All service containers must be healthy before Kong starts (enforced by `depends_on`)

### External
- Kong 3.x OSS — API Gateway
- Kong plugins: `correlation-id`, `rate-limiting`, `cors` (all bundled in OSS)

<!-- MANUAL: Any manually added notes below this line are preserved on regeneration -->
