# Closure, suspension, cancellation and reopening

These lifecycle paths are implemented with the state machine in `services/api/internal/project/domain/lifecycle.go`. Governed steps use approvals.

## Suspension and reinstatement

1. A person with `project.lifecycle` calls `POST /v1/projects/{ref}/suspend` with a reason. The project moves from `ACTIVE` or `ON_HOLD` to `SUSPENDED`. A governance freeze does not block this step.
2. To return to work, the requester opens a change request: `POST /v1/projects/{ref}/change-requests` with `{"kind": "project.reinstate", "reason": "..."}`.
3. An approver decides the request. The project moves to `ACTIVE`.

Existing memberships are not changed by suspension. The specification (section 13.3) requires explicit rules for workloads, resources, access and spending. Those rules are not implemented. see BACKLOG

## Closure

1. `POST /v1/projects/{ref}/start_closure` with a reason. The project moves from `ACTIVE`, `ON_HOLD` or `SUSPENDED` to `CLOSING`. Editing details is blocked in `CLOSING`.
2. The requester opens `POST /v1/projects/{ref}/change-requests` with `{"kind": "project.close", "reason": "..."}`. The closure checklist is evaluated first (see below). If a blocking item fails, the request is refused with `409` and the code `conflict`, and the refusal is journaled as `closure_refused`. No approval is opened. Refusals with the same blocking items are coalesced: one `closure_refused` event per project and blocking set per hour (no extra journal or outbox row); every refused request still gets its `409`.
3. An approver decides the request. The checklist is evaluated again at execution. If a blocking item fails then, the decision is refused with `409`, the approval stays `PENDING`, and the refusal is journaled as `closure_refused` in the same committed transaction. The decision itself is not saved. When the checklist passes, the project moves to `CLOSED`, the evaluation is journaled as `closure_checklist_evaluated` in the same transaction, and the closure time is recorded.
4. Calling `POST /v1/projects/{ref}/close` directly returns `409` with `approval_required`.
5. A closed project is read-only. Its history and data remain. Nothing is deleted; the database refuses deletes on projects.
6. `POST /v1/projects/{ref}/archive` moves a closed, rejected or cancelled project to `ARCHIVED`.

If closure is not wanted after all, `POST /v1/projects/{ref}/abort_closure` with a reason returns the project to `ACTIVE`.

## Cancellation

`POST /v1/projects/{ref}/cancel` with a reason moves a project from any state before `CLOSING` to `CANCELLED`. Cancellation is a lifecycle action, not a governed change. Resources and memberships are not changed by cancellation today.

## Reopening

1. A closed project is reopened by a change request: `{"kind": "project.reopen", "reason": "..."}` on `POST /v1/projects/{ref}/change-requests`.
2. An approver decides the request. The project moves to `ACTIVE`, and the closure time is cleared.

## Sequence

```mermaid
sequenceDiagram
    actor Mgr as Manager (project.lifecycle)
    actor Req as Requester
    actor Apr as Approver (plm-approver)
    participant API as PLM API

    Mgr->>API: POST /v1/projects/{ref}/start_closure {reason}
    API-->>Mgr: 200 CLOSING
    Req->>API: POST /v1/projects/{ref}/change-requests {kind: project.close}
    API-->>Req: 201 approval PENDING
    Apr->>API: POST /v1/approvals/{id}/decision approve
    API-->>Apr: 200 EXECUTED, project CLOSED
    Mgr->>API: POST /v1/projects/{ref}/archive
    API-->>Mgr: 200 ARCHIVED
```

## Closure checklist

`GET /v1/projects/{ref}/closure-checklist` evaluates the checklist of specification section 13.1 now. Nothing is stored. It needs `governance.request` on the project, the right to request a close (sponsor, owner, manager). Readers without it get `403`; non-readers get `404`. The response has `closable`, the keys of the `blocking` items that fail, and one entry per item with `key`, `source`, `blocking`, `status` and `reason`.

| Key | Spec 13.1 item | Blocking | Status logic |
|---|---|---|---|
| `resources` | Resource inventory and disposition | yes | `fail` when any resource request is `PENDING` or `RUNNING`, or when RMS reports any allocated resource for the project (no disposition is recorded for it yet). `not_checked` when RMS is disabled (`PLM_RMS_MODE=disabled`). Not `pass`. |
| `access_and_grants` | Access and external grant review | yes | `fail` when an external grant has not ended (a membership of a person outside the organization, such as an external collaborator or researcher). A grant that starts later counts, because it will take effect on the project. Internal memberships do not block; they stay in the project history. `pass` otherwise. |
| `pending_approvals` | Final approvals | yes | `fail` when another approval on the project is `PENDING`. The close approval being decided does not count. |
| `deliverables` | Deliverable and acceptance status | no | `manual`. No deliverable model exists. |
| `commitments` | Outstanding financial commitments | no | `manual`. Commitments are not modelled (FIN-3). |
| `retention_legal_hold` | Data retention and legal hold | no | `manual`. No model exists (AUD-3). |
| `backup_snapshot` | Backup and snapshot requirements | no | `manual`. Not modelled (OPS-2). |
| `contractual_obligations` | Contractual and compliance obligations | no | `manual`. Not modelled. |

Rules for reading the result:

- Only a `fail` on a blocking item refuses the close. `not_checked` and `manual` never refuse it, so a `closable: true` answer does not mean that the manual items were confirmed. Confirm them outside PLM.
- A `not_checked` resource item is reported, not counted as passed, when RMS is off.
- Closure does not delete data or resources (spec 13.1). The checklist does not change them either.

Reopening checks in section 13.4 (funding, RMS quota, resource condition, membership validity) are not performed. see BACKLOG

## Related

- [Lifecycle](../product/lifecycle.md)
- [Approvals](approvals.md)
