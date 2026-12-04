# Closure, suspension, cancellation and reopening

These lifecycle paths are implemented with the state machine in `services/api/internal/project/domain/lifecycle.go`. Governed steps use approvals.

## Suspension and reinstatement

1. A person with `project.lifecycle` calls `POST /v1/projects/{ref}/suspend` with a reason. The project moves from `ACTIVE` or `ON_HOLD` to `SUSPENDED`. A governance freeze does not block this step.
2. To return to work, the requester opens a change request: `POST /v1/projects/{ref}/change-requests` with `{"kind": "project.reinstate", "reason": "..."}`.
3. An approver decides the request. The project moves to `ACTIVE`.

Existing memberships are not changed by suspension. The specification (section 13.3) requires explicit rules for workloads, resources, access and spending. Those rules are not implemented. see BACKLOG

## Closure

1. `POST /v1/projects/{ref}/start_closure` with a reason. The project moves from `ACTIVE`, `ON_HOLD` or `SUSPENDED` to `CLOSING`. Editing details is blocked in `CLOSING`.
2. The requester opens `POST /v1/projects/{ref}/change-requests` with `{"kind": "project.close", "reason": "..."}`.
3. An approver decides the request. The project moves to `CLOSED`, and the closure time is recorded.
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

## Not implemented yet

!!! warning "Not implemented yet"
    The closure checklist in specification section 13.1 (deliverable acceptance, outstanding commitments, resource inventory and disposition, external grant review, retention and legal hold, backup requirements, final compliance approvals) is not enforced. Closure requires only the approval. Reopening checks in section 13.4 (funding, RMS quota, resource condition, membership validity) are not performed. see BACKLOG

## Related

- [Lifecycle](../product/lifecycle.md)
- [Approvals](approvals.md)
