<!-- Parent: ../AGENTS.md -->
<!-- Generated: 2026-04-09 | Updated: 2026-04-09 -->

# docs/

## Purpose

All project documentation: system architecture, domain-driven design analysis, OpenAPI 3.0 API specifications, and the student guide. This directory is the single source of truth for system design decisions and API contracts. **Specs in `api-specs/` are authoritative** — implementation must follow the spec, not the other way around.

## Key Files

| File | Description |
|------|-------------|
| `architecture.md` | Full system architecture: pattern selection, component table, communication matrix, Mermaid diagrams, deployment notes, observability stack |
| `analysis-and-design-ddd.md` | DDD analysis: event storming, aggregates, bounded contexts, context map, service logic flowcharts |
| `analysis-and-design.md` | Alternative SOA/Erl analysis approach (reference only — DDD approach is primary) |
| `student-guide.md` | Assignment instructions and submission checklist |

## Subdirectories

| Directory | Purpose |
|-----------|---------|
| `api-specs/` | OpenAPI 3.0 YAML contracts for every service + shared types (see `api-specs/AGENTS.md`) |
| `asset/` | Diagrams and images referenced by documentation (currently empty) |

## For AI Agents

### Working In This Directory
- `architecture.md` and `analysis-and-design-ddd.md` must stay consistent with each other — if you change one, check the other
- When adding or removing a service component, update the component table in `architecture.md` §2 and the architecture diagram in §4
- When changing NFRs, update both the NFR table in `analysis-and-design-ddd.md` §1.3 and the Pattern Selection table in `architecture.md` §1
- Mermaid diagrams are rendered by GitHub — validate syntax before committing

### Testing Requirements
- No automated tests for docs, but verify Mermaid syntax renders correctly at `mermaid.live`
- All `$ref` paths in YAML specs must resolve — use `swagger-cli validate docs/api-specs/<file>.yaml`

### Common Patterns
- Mermaid `graph TB` for architecture diagrams, `sequenceDiagram` for flows
- OpenAPI specs use `$ref: "./shared-types.yaml#/components/schemas/Money"` for common types
- Every spec references `shared-types.yaml` for `Money`, `Address`, `OrderStatus`

## Dependencies

### Internal
- `services/*/readme.md` — per-service docs that must align with specs here
- `gateway/kong.yml` — routes must match endpoints declared in api-specs

### External
- OpenAPI 3.1 — spec format standard
- Mermaid — diagram rendering

<!-- MANUAL: Any manually added notes below this line are preserved on regeneration -->
