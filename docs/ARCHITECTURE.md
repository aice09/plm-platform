# Architecture notes

The detailed architecture lives in the site's [Architecture](architecture/overview.md) section. This page
summarises the shape and points to the decisions behind it.

## Shape

- **One deployable, three commands.** `plm serve` (REST API), `plm worker` (outbox delivery, membership
  expiry, directory reconciliation) and `plm migrate`, all from `services/api`
  ([ADR-0001](DECISIONS.md)).
- **Bounded contexts** under `services/api/internal/<context>/{domain,application,adapters}`:
  project, membership, participation, governance, organization (directory), identity, authz. See
  [bounded contexts](architecture/bounded-contexts.md) and the [context map](architecture/context-map.md).
- **Dependency rule.** Domain and application packages import only the kernel and other inner packages.
  `tests/architecture_test.go` fails the build otherwise ([ddd-and-hexagonal](architecture/ddd-and-hexagonal.md)).
- **Web.** `apps/web` is a Next.js backend-for-frontend. The browser never holds the Keycloak access token;
  server components and server actions call the API with it.

## Data and consistency

- PostgreSQL is the only store. Current-state tables serve reads. The append-only, hash-chained
  `project_events` journal and the `outbox` are written in the same transaction as each change
  (ADR-0003, ADR-0006). See [data model](architecture/data-model.md).
- Governed changes run inside the approval decision's transaction, under separation of duties
  (ADR-0007).
- Memberships and participations are effective-dated rows with exclusion constraints, so the state at
  any instant can be read back (ADR-0006, ADR-0012).

## Integrations

| System | How | Decision |
|---|---|---|
| Keycloak | OIDC; API validates JWTs (issuer, audience `plm-api`) | ADR-0004 |
| Talaan | Read-only HTTP search with a service account; polling reconciliation | ADR-0005 |
| Downstream consumers | Signed CloudEvents webhooks from the outbox | ADR-0003 |
| RMS | Port and in-memory mock; no real adapter | ADR-0010, ADR-0016 |
| Data Sharing | Port and fake; no real adapter. External grants are revalidated in PLM | ADR-0010, ADR-0018 |
| Temporal | Not present; PostgreSQL state machines | ADR-0002 |
