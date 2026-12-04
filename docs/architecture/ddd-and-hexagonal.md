# DDD and hexagonal architecture

PLM follows the layering required by specification section 30. This page describes the layout as it exists in `services/api/internal`.

## Package map

| Area | Packages | Layer |
|---|---|---|
| Shared kernel | `internal/kernel` | Shared identifiers, typed errors, actor, event envelope, clock and unit-of-work ports |
| Authorization | `internal/authz` | Policy decision point for project-scoped permissions |
| Identity | `internal/identity` | Authenticated subject type (`identity`), adapter in `identity/adapters/oidc` |
| Project | `internal/project/domain`, `internal/project/application`, `internal/project/adapters/postgres` | Domain, use cases, persistence |
| Membership | `internal/membership/domain`, `internal/membership/application`, `internal/membership/adapters/postgres` | Domain, use cases, persistence |
| Governance | `internal/governance/domain`, `internal/governance/application`, `internal/governance/adapters/postgres` | Domain, use cases, persistence |
| Organization references | `internal/organization` (port and reconciliation), `organization/adapters/talaan`, `organization/adapters/mock`, `organization/adapters/postgres` | Port, adapters |
| Outbox | `internal/outbox` | Outbound delivery adapter |
| Transport | `internal/transport/http` | Inbound HTTP adapter |
| Platform | `internal/platform/config`, `internal/platform/database`, `internal/platform/observability` | Infrastructure |
| Composition root | `internal/bootstrap`, `cmd/plm` | Wiring only |
| Migrations | `migrations/` (embedded SQL) | Schema |

## Dependency rules

```mermaid
flowchart TB
    cmd["cmd/plm (main)"] --> boot["bootstrap"]
    boot --> transport["transport/http"]
    boot --> app["application services"]
    boot --> adapters["adapters (postgres, talaan, mock, oidc)"]
    transport --> app
    app --> domain["domain"]
    app --> ports["ports (interfaces in application)"]
    adapters -. "implement" .-> ports
    domain --> kernel["kernel"]
```

Rules, as stated in the code and enforced where noted:

- Domain packages do not import application code. Application packages do not import adapters, transport, platform or bootstrap.
- Domain and application code does not import `net/http`, `pgx`, `go-oidc`, OpenTelemetry or Prometheus.
- Ports are interfaces declared by the package that needs them: for example `project/application.Repository`, `governance/application.Executor`, `authz.MembershipReader`, `organization.Directory`.
- Adapters implement those ports. Only `bootstrap.Wire` and `cmd/plm` know concrete adapter types.

Enforcement: `services/api/tests/architecture_test.go` runs `go list` on `internal/...` and fails when a domain, application, kernel, authz or identity package depends on an adapter, transport, platform, bootstrap, outbox or a forbidden library, or when a domain package depends on an application package. The test requires at least eight inner packages to be found, so it cannot pass silently.

## Ports in use

| Context | Port (interface) | Implemented by |
|---|---|---|
| Kernel | `UnitOfWork` | `platform/database.DB` (joins an existing transaction when there is one) |
| Kernel | `Clock` | `kernel.SystemClock`; tests use a controllable clock |
| Project | `Repository`, `EventLog`, `CodeAllocator` | `project/adapters/postgres`, `platform/database` |
| Project | `ApprovalRequester` | `governance/application.Service` |
| Membership | `Repository`, `ProjectReader`, `ApprovalOpener`, `RoleCatalog` | `membership/adapters/postgres`, `project/adapters/postgres`, `governance/application.Service` |
| Governance | `Repository`, `ProjectFacts`, `Executor`, `Policy` | `governance/adapters/postgres`, `bootstrap.projectFacts`, `project` and `membership` services, `DefaultPolicy` |
| Authorization | `MembershipReader`, `RoleCatalog` | `membership/adapters/postgres` (`Repository`, `Catalog`) |
| Organization | `Directory`, `ReferenceStore` | `organization/adapters/talaan`, `mock`, `postgres` |
| Transport | `Authenticator`, `ChainVerifier`, `HealthCheck` | `identity/adapters/oidc`, `platform/database`, closures in `bootstrap` |

## Aggregates and boundaries

- `Project` is the aggregate root for project identity, lifecycle, responsibilities, classification and governance freeze. It does not contain memberships, so adding a member never loads the whole project graph.
- `Membership` is its own aggregate, with its own repository.
- `Approval` is its own aggregate. The application service applies the approved change to the target aggregate in the same transaction.
- Events are recorded inside aggregates (`pending` list) and written by the repository. The domain never writes to the database.

## Handlers and concrete services

The HTTP handlers call application services through concrete types (`*project/application.Service`, and so on), not through ports. Handlers hold no business rules; they decode DTOs, call one service method and encode the result.

## Related

- [Bounded contexts](bounded-contexts.md)
- [Coding standards](../development/coding-standards.md)
