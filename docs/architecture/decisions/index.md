# Architecture decisions

The decision log for the project is [Decision log](../../DECISIONS.md). It is maintained by the coordinator.

## Decisions referenced in the code

The source comments refer to three architecture decision records. Those records are not stored in this repository yet.

| Reference | Subject | Where the code cites it |
|---|---|---|
| ADR-0003 | Outbox delivery as signed HTTP webhooks, at-least-once | `internal/outbox/publisher.go` |
| ADR-0004 | Mapping Keycloak subjects to stable Talaan user IDs | `internal/identity/adapters/oidc/oidc.go` |
| ADR-0005 | Talaan directory contract (attributes, relationship fallback, change feed) | `internal/organization/adapters/talaan/talaan.go` |

Migrating these records into the repository is tracked as a documentation task. see BACKLOG

## Decisions visible in the code

| Topic | Decision | Source |
|---|---|---|
| Runtime | One Go binary with `serve`, `worker` and `migrate` commands | `cmd/plm/main.go` |
| Workflow engine | None. Governance uses PostgreSQL tables and the outbox. The specification allows this for early phases. | `internal/governance` |
| Event transport | Transactional outbox and signed webhooks, not a message broker | `internal/outbox` |
| Authorization | Coded policy in `internal/authz`, behind a struct that may later be replaced by a policy engine | `internal/authz/authz.go` |
| Project code | `PREFIX-YYYY-NNNN` from a counter, never reused | `internal/project/adapters/postgres/repository.go` |
| Identifiers | UUIDv7 for PLM records, text for external identifiers | `internal/kernel/kernel.go` |
| Deletion | Never for projects, memberships, approvals, journal and provenance | migrations |
| Approval policy | One decision by a `plm-approver` per approval kind (multi-step matrix not implemented) | `internal/governance/application/service.go` |
| Mock directory | Allowed only with an explicit flag, refused otherwise | `internal/platform/config/config.go` |
