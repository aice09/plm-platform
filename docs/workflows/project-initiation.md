# Project initiation

This workflow creates a project and takes it through proposal review to the `ACTIVE` state. It is implemented. The steps below match the handlers and services in `services/api/internal/transport/http/handlers.go`, `project/application/service.go` and `governance/application/service.go`.

## Who does what

| Actor | Role needed | Action |
|---|---|---|
| Initiator | Any active internal user (`INTERNAL` relationship) | Creates the project |
| Sponsor, manager or owner | Project responsibility or project role with `project.lifecycle` | Submits, activates |
| Reviewer | Platform role `plm-approver`, not the initiator | Starts or returns the review, or decides the approval |

## Steps

1. **Create.** The initiator calls `POST /v1/projects` with the name, objective, justification, classification, owning organization, primary department, sponsor and optional manager and technical lead. The service checks that:
    - the caller is an active internal user;
    - the primary department exists in the directory and is active, and belongs to the owning organization;
    - the sponsor, manager and technical lead exist and are active.

    If `code` is omitted, the service allocates `PRJ-YYYY-NNNN` (or the configured prefix). The project is created in `DRAFT`, provenance is captured, and the response is `201` with `Location` and `ETag` headers.

2. **The initiator loses visibility.** The initiator holds no project role. Reads of the new project by the initiator return `404`. The responsible people (sponsor, manager, technical lead) can see it. This is by design: the creator does not keep access by creating the project.

3. **Submit.** A person with `project.lifecycle` (sponsor, owner or manager) calls `POST /v1/projects/{ref}/submit`. The project moves to `PROPOSED`, and a `project.approval` request is opened with the required role `plm-approver`.

4. **Review (optional).** A reviewer calls `POST /v1/projects/{ref}/start_review` (moves to `UNDER_REVIEW`) or `POST /v1/projects/{ref}/return` with a reason (moves back to `DRAFT`). Neither action is required before a decision: the approval decision moves a proposal through review automatically.

5. **Decide.** A reviewer decides the request, using either:
    - `POST /v1/projects/{ref}/approve` with an optional reason, or `POST /v1/projects/{ref}/reject` with a required reason; or
    - `POST /v1/approvals/{id}/decision` with `{"decision": "approve"}` or `"reject"`.

    An approval moves the project to `APPROVED` and records the approval ID in the provenance (`approval_ref`). The approval becomes `EXECUTED` in the same transaction. A rejection moves the project to `REJECTED`. The project's initiator and the person who requested the approval cannot decide it.

6. **Activate.** A person with `project.lifecycle` calls `POST /v1/projects/{ref}/activate`. The project becomes `ACTIVE`, and the activation time is recorded.

## Sequence

```mermaid
sequenceDiagram
    actor I as Initiator (internal user)
    actor S as Sponsor or manager
    actor R as Reviewer (plm-approver)
    participant API as PLM API
    participant T as Talaan directory
    participant DB as PostgreSQL

    I->>API: POST /v1/projects
    API->>T: department, sponsor, manager, technical lead
    API->>DB: project, origin, ownership period, events, outbox
    API-->>I: 201 DRAFT (ETag)
    I->>API: GET /v1/projects/{ref}
    API-->>I: 404 (no project role)
    S->>API: POST /v1/projects/{ref}/submit
    API->>DB: PROPOSED, approval PENDING
    API-->>S: 200 PROPOSED
    R->>API: POST /v1/projects/{ref}/start_review (optional)
    API->>DB: UNDER_REVIEW
    R->>API: POST /v1/projects/{ref}/approve
    API->>DB: approval EXECUTED, project APPROVED, approval_ref stored
    API-->>R: 200 APPROVED
    S->>API: POST /v1/projects/{ref}/activate
    API->>DB: ACTIVE
    API-->>S: 200 ACTIVE
```

## Failure behaviour

| Situation | Result |
|---|---|
| Primary department is not in the owning organization | `422` validation error; nothing is written |
| Sponsor, manager or technical lead is inactive or unknown | `422` or `404`; nothing is written |
| Project code already exists | `409` conflict |
| Repeated create with the same `Idempotency-Key` and body | The original `201` response is replayed |
| Repeated create with the same key and a different body | `422` |
| Directory unavailable | `503` with code `dependency_unavailable` |
| Submit when the project is not `DRAFT` | `409` with code `invalid_transition` |
| Approve when no proposal approval is pending | `409` with code `invalid_transition` |

## Known limitations

- `withdraw` and `return` leave the pending `project.approval` request open. A later submit then fails with `409`, and a later decision on the stale request fails with an invalid transition. Only the requester can cancel it (`POST /v1/approvals/{id}/cancel`). See [Approval stuck](../operations/runbooks/approval-stuck.md). Tracked as a defect; see BACKLOG.
- The specification's approval matrix (section 11.6) and configurable approval policies are not implemented. Each approval needs one decision by a `plm-approver`. see BACKLOG

## Related

- [Approvals](approvals.md)
- [Lifecycle](../product/lifecycle.md)
- [API overview](../api/overview.md)
