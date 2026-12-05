# Architecture overview

## Summary

PLM is a **modular monolith** with one Go binary (`cmd/plm`) that runs three commands:

| Command | Role | Process type |
|---|---|---|
| `plm serve` | Public REST API (`/v1`) and admin server (`/livez`, `/readyz`, `/metrics`) | Deployment, scaled by replicas |
| `plm worker` | Outbox delivery, membership expiry, directory reconciliation, metrics refresh | Deployment (no Service) |
| `plm migrate` | Applies embedded SQL migrations under a PostgreSQL advisory lock | Helm and Argo CD hook Job |

The same image (`services/api/Dockerfile`) provides all three. PostgreSQL is the system of record. There is no separate workflow engine and no message broker; events go into a transactional outbox and are delivered by the worker as signed webhooks.

## Component diagram

```mermaid
flowchart LR
    client["API client (bearer token)"]
    oidc["OIDC issuer (Keycloak)"]
    api["plm serve"]
    worker["plm worker"]
    migrate["plm migrate (Job)"]
    db[("PostgreSQL")]
    talaan["Talaan directory API"]
    subs["Webhook subscribers"]

    client -->|"HTTPS /v1 (Bearer)"| api
    oidc -. "discovery and signing keys" .-> api
    api --> db
    api -->|"lookups"| talaan
    worker --> db
    worker -->|"lookups"| talaan
    worker -->|"signed webhooks"| subs
    migrate --> db
```

The web frontend is a Next.js application in `apps/web`. Its sidebar shows sections by the caller's platform roles from `GET /v1/me`: everyone gets the dashboard and projects; `plm-approver` and `plm-security` get the approval queue; `plm-auditor` gets the approval history and the Operations page; `plm-admin` gets the Administration area (approval policies, roles, catalogs, organizations and their owners) and the Operations page. Project controls appear only when the project's `permissions` or `allowed_actions` allow them. These are display rules: the API checks every request, and the frontend has no database or directory access. The rest of the frontend's behaviour is not documented here beyond the points in [Integrations](integrations.md).

## Request path

1. The request gets or keeps an `X-Correlation-ID` (a new UUID when the header is missing or longer than 64 characters). The response carries the same header.
2. The bearer token is verified: signature, issuer, audience and expiry. Failure returns `401`.
3. The subject is resolved to a stable Talaan user ID and its current directory facts are loaded. Keycloak's `sub` is never used as the PLM user ID.
4. For `POST` requests carrying an `Idempotency-Key`, the stored response is replayed or the request is recorded before it runs.
5. The handler decodes the body (unknown fields are refused) and calls an application service.
6. The application service loads the aggregate, checks permissions, applies the domain change and writes state, journal events and outbox rows in one database transaction.
7. The response is JSON. Errors use the envelope described in [API overview](../api/overview.md).

## Data flow for a state change

- The domain records one or more events on the aggregate (`Project`, `Membership`, or `Approval`).
- The repository writes the current state, the event rows (`project_events`, hash-chained with a trigger) and the outbox rows (`outbox`) in the same transaction.
- The worker reads undelivered outbox rows in batches, posts each to every configured webhook URL and marks the row delivered. Failed rows are retried with exponential backoff.

See [Data model](data-model.md) and [Integrations](integrations.md).

## Background jobs

| Job | Interval | Effect |
|---|---|---|
| Outbox delivery | every 2 seconds, draining full batches | Posts events to webhook URLs |
| Outbox metrics | every 15 seconds | Updates `plm_outbox_pending` and `plm_outbox_oldest_pending_seconds` |
| Membership expiry | every minute | Marks memberships past `valid_until` as `EXPIRED` and records `member_expired` events |
| Directory reconciliation | every 15 minutes | Compares department references with the directory and records drift |

## Consistency model

- Changes inside one PLM operation are atomic: state, journal and outbox commit together.
- Integration with Talaan is read-only and synchronous during requests. Reconciliation is a periodic full comparison. The adapter also has a change-feed method, but nothing calls it.
- There are no cross-system transactions. Nothing in PLM waits for RMS or Data Sharing: RMS requests are asynchronous (see [Resource management](rms.md)), and Data Sharing has no real adapter yet (only its port, a fake and the revalidation that runs inside PLM).

## Where to read next

- [DDD and hexagonal architecture](ddd-and-hexagonal.md) for package layout and dependency rules
- [Bounded contexts](bounded-contexts.md) and [Context map](context-map.md)
- [Security](security.md)
- [Decisions](decisions/index.md)
