# Bounded contexts

The specification (section 30.1) lists ten core contexts. The table shows how each maps to code today.

| Context | Code location | Status | Notes |
|---|---|---|---|
| Project identity and lifecycle | `internal/project` | Implemented | Aggregate, code allocation, lifecycle state machine, descriptive edits, responsibilities |
| Project provenance and history | `project/domain` (`Origin`), `platform/database` (journal), `project/adapters/postgres` (snapshots, ownership periods) | Implemented | Journal with hash chain, point-in-time reads, integrity check |
| Project membership and roles | `internal/membership` | Implemented | Memberships, role catalog, expiry, external collaborators |
| Organization and department references | `internal/organization` | Partially implemented | Directory port, Talaan and mock adapters, drift reconciliation. No event-driven sync |
| Department participation | `internal/participation` | Partially implemented | Join and leave with an overlap check, cross-organization joins through a `participation.cross_org` approval, list. No budget or resource effects |
| Resource management | `internal/rms` | Partially implemented | Resource requests for active projects, quota check and submission through the RMS port, operation tracking, projection and drift reconciliation. Only the in-memory mock adapter exists; no approval step yet. See [Resource management](rms.md) |
| Governance and approvals | `internal/governance` | Partially implemented | Approval requests and decisions, executors, separation of duties. Single decision step per kind |
| Project finance and cost allocation | `internal/finance` | Partially implemented | Budgets with original and revised versions and governed changes; effective-dated cost allocations. Actuals, commitments and forecasts are not implemented (FIN-3). See [finance](finance.md) |
| Project transfer | none (domain method only) | Not implemented yet | `Project.TransferOwnership` exists but nothing calls it. see BACKLOG |
| Project lineage | `internal/project` (`lineage.go`, `project_lineage`) | Partially implemented | Split, merge and spin-off through governed change requests (ADR-0019); lineage graph read. Members, budgets and resources are not moved. See [Lineage](../workflows/lineage.md) |
| Resource request coordination | none | Not implemented yet | see BACKLOG |
| External collaboration and sharing coordination | `internal/membership` (external collaborator memberships) | Partially implemented | Sponsor, expiry and approval are enforced. No sharing agreements or grants |

Supporting contexts in code:

| Context | Code location | Notes |
|---|---|---|
| Identity | `internal/identity`, `identity/adapters/oidc` | Token verification and subject mapping |
| Authorization | `internal/authz` | Permissions from project roles plus ABAC rules; intended to be replaceable by a policy engine |
| Outbox and integration events | `internal/outbox` | Signed webhook delivery of journal events |
| Platform | `internal/platform/*` | Configuration, database, observability |

## Aggregate boundaries

| Aggregate | Root | Persisted in | Notes |
|---|---|---|---|
| Project | `project.Project` (state, origin, version) | `projects`, `project_origins`, `project_ownership_history` | Optimistic concurrency through `version` (`If-Match`) |
| Membership | `membership.Membership` | `project_members` | Rows are ended, never deleted |
| Approval | `governance.Approval` | `approvals` | One pending approval per project and kind, except external access |

## Context relationships

See [Context map](context-map.md).

## Specification gaps

Specification section 30.1 asks for the aggregates and integration events of each context to be documented. This page and the [data model](data-model.md) cover the implemented ones. The unimplemented contexts have no design in the code yet. see BACKLOG
