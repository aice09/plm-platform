# Approvals

An approval is a recorded request to make a governed change, decided by a platform approver. Approvals are implemented in `services/api/internal/governance`. An approved change is applied in the same database transaction as the decision, and an approval can be applied only once.

## Approval kinds

| Kind | Requested by | Effect when approved | Effect when rejected |
|---|---|---|---|
| `project.approval` | `submit` action (automatic) | Project moves to `APPROVED` (through review if needed) | Project moves to `REJECTED` |
| `project.reinstate` | `POST /v1/projects/{ref}/change-requests` on a `SUSPENDED` project | Project moves to `ACTIVE` | No effect on the project |
| `project.close` | Change request on a `CLOSING` project | Project moves to `CLOSED` | No effect |
| `project.reopen` | Change request on a `CLOSED` project | Project moves to `ACTIVE` | No effect |
| `project.primary_department` | Change request with payload `department_id` | Primary department changes inside the owning organization | No effect |
| `project.classification` | Change request with payload `classification` | Classification changes | No effect |
| `project.unfreeze` | Change request | Governance freeze is lifted | No effect |
| `membership.external_access` | `POST /v1/projects/{ref}/members` for a non-internal user (returns `202`) | External membership is created with the approved validity | No effect |

Kinds `project.approval` and `membership.external_access` cannot be requested through the change request endpoint; they are opened by their own workflows.

## Rules

- **One pending approval per project and kind.** A second request while one is pending returns `409`. External access approvals are exempt, so several can be pending.
- **Decision rights.** The decider needs the required role (`plm-approver` under the current policy). The initiator of the project, the requester of the approval and the requester of the change cannot decide it. Those checks return `403`.
- **Execution is atomic.** The decision, the execution of the change and the approval status update commit together. If the change can no longer be applied (for example the project changed state), the whole decision is rolled back, and the approval stays `PENDING`.
- **Precheck at request time.** When a change is requested, the change is applied to a copy of the project first. An impossible request is refused immediately, so approvers never approve an impossible change.
- **Cancellation.** Only the requester may cancel a pending approval (`POST /v1/approvals/{id}/cancel`). There is no expiry.
- **Visibility.** Approvers and auditors see the approval queue. Other users can list approvals only for a project they can read, and get one approval only if they can read its project.
- **Statuses.** `PENDING`, `APPROVED`, `REJECTED`, `CANCELLED`, `EXECUTED`. An approved change is `EXECUTED` once applied.

## Sequence

```mermaid
sequenceDiagram
    actor Req as Requester (project role)
    actor Apr as Approver (plm-approver)
    participant API as PLM API
    participant DB as PostgreSQL

    Req->>API: POST /v1/projects/{ref}/change-requests {kind, payload, reason}
    API->>API: precheck change on a copy of the project
    API->>DB: approval PENDING (event approval_requested, outbox)
    API-->>Req: 201 approval
    Apr->>API: GET /v1/approvals?status=PENDING
    API-->>Apr: queue
    Apr->>API: POST /v1/approvals/{id}/decision {decision: approve, reason}
    API->>DB: decide, apply change, mark EXECUTED (one transaction)
    API-->>Apr: 200 approval (EXECUTED)
```

For a rejection the decision is recorded and the executor's reject step runs. Only `project.approval` has a reject effect.

## Endpoints

| Method and path | Purpose |
|---|---|
| `GET /v1/approvals` | Queue. Filters: `status`, `project` (project ID or code), `cursor`, `limit` (default 50, maximum 200). |
| `GET /v1/approvals/{id}` | One approval |
| `POST /v1/approvals/{id}/decision` | Body `{"decision": "approve" or "reject", "reason": "..."}`. A rejection needs a reason. |
| `POST /v1/approvals/{id}/cancel` | Requester cancels a pending approval. Optional reason. |
| `POST /v1/projects/{ref}/change-requests` | Opens a governed change. Body `{"kind", "payload", "reason"}`. Returns `201`. |
| `POST /v1/projects/{ref}/approve` and `/reject` | Decide the pending `project.approval` of a project |

## Policy

The policy maps every kind to the `plm-approver` role (`DefaultPolicy`). Approval policies are not configurable and have a single decision step.

!!! warning "Not implemented yet"
    The specification requires configurable approval policies, multi-step approval matrices (section 11.6), delegation and separation-of-duties rules per change type, and approval timeouts. Only the single-step default exists. see BACKLOG (the code comment refers to this as GOV-2).

## Related

- [Project initiation](project-initiation.md)
- [Closure and reopening](closure-and-reopening.md)
- [Approval stuck runbook](../operations/runbooks/approval-stuck.md)
