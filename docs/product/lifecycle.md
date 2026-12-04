# Project lifecycle

The lifecycle is implemented as a transition table in `services/api/internal/project/domain/lifecycle.go`. The diagram and tables below are derived from that table. Every transition is validated in the domain layer, and every transition records an event with the actor, timestamp and reason.

## State diagram

Labels show the action name. `(approval)` means the transition needs an approval reference. `(reason)` means a non-empty reason is required. `(lineage)` marks transitions that only the lineage workflow may perform. A split marks its source `SPLIT`, and a merge marks each predecessor `MERGED`. Both happen only as the approved execution of a `project.split` or `project.merge` change request (see [Lineage](../workflows/lineage.md)).

```mermaid
stateDiagram-v2
    [*] --> DRAFT
    DRAFT --> PROPOSED: submit
    PROPOSED --> DRAFT: withdraw (reason)
    PROPOSED --> UNDER_REVIEW: start_review
    UNDER_REVIEW --> DRAFT: return (reason)
    UNDER_REVIEW --> APPROVED: approve (approval)
    UNDER_REVIEW --> REJECTED: reject (approval, reason)
    APPROVED --> ACTIVE: activate
    ACTIVE --> ON_HOLD: hold (reason)
    ON_HOLD --> ACTIVE: resume
    ACTIVE --> SUSPENDED: suspend (reason)
    ON_HOLD --> SUSPENDED: suspend (reason)
    SUSPENDED --> ACTIVE: reinstate (approval, reason)
    ACTIVE --> CLOSING: start_closure (reason)
    ON_HOLD --> CLOSING: start_closure (reason)
    SUSPENDED --> CLOSING: start_closure (reason)
    CLOSING --> ACTIVE: abort_closure (reason)
    CLOSING --> CLOSED: close (approval, reason)
    CLOSED --> ACTIVE: reopen (approval, reason)
    CLOSED --> ARCHIVED: archive
    REJECTED --> ARCHIVED: archive
    CANCELLED --> ARCHIVED: archive
    DRAFT --> CANCELLED: cancel (reason)
    PROPOSED --> CANCELLED: cancel (reason)
    UNDER_REVIEW --> CANCELLED: cancel (reason)
    APPROVED --> CANCELLED: cancel (reason)
    ACTIVE --> CANCELLED: cancel (reason)
    ON_HOLD --> CANCELLED: cancel (reason)
    SUSPENDED --> CANCELLED: cancel (reason)
    ACTIVE --> SPLIT: mark_split (lineage)
    ON_HOLD --> SPLIT: mark_split (lineage)
    SUSPENDED --> SPLIT: mark_split (lineage)
    ACTIVE --> MERGED: mark_merged (lineage)
    ON_HOLD --> MERGED: mark_merged (lineage)
    SUSPENDED --> MERGED: mark_merged (lineage)
    ARCHIVED --> [*]
    SPLIT --> [*]
    MERGED --> [*]
```

The `CLOSING` state blocks details edits. Terminal states (`CLOSED`, `ARCHIVED`, `REJECTED`, `CANCELLED`, `SPLIT`, `MERGED`) allow no changes except archival of closed, rejected and cancelled projects.

## Actions

Who may call an action follows the project roles. `lifecycle` means the caller needs `project.lifecycle` on the project: the `sponsor`, `owner` and `manager` roles have it. `reviewer` means a platform `plm-approver` who is not the initiator.

| Action | From | To | Who | Approval | Reason |
|---|---|---|---|---|---|
| `submit` | DRAFT | PROPOSED | lifecycle | opens a `project.approval` request | no |
| `withdraw` | PROPOSED | DRAFT | lifecycle | no | yes |
| `start_review` | PROPOSED | UNDER_REVIEW | reviewer | no | no |
| `return` | UNDER_REVIEW | DRAFT | reviewer | no | yes |
| `approve` | UNDER_REVIEW | APPROVED | decision on the `project.approval` request | yes | no |
| `reject` | UNDER_REVIEW | REJECTED | decision on the `project.approval` request | yes | yes |
| `activate` | APPROVED | ACTIVE | lifecycle | no | no |
| `hold` | ACTIVE | ON_HOLD | lifecycle | no | yes |
| `resume` | ON_HOLD | ACTIVE | lifecycle | no | no |
| `suspend` | ACTIVE or ON_HOLD | SUSPENDED | lifecycle | no | yes |
| `reinstate` | SUSPENDED | ACTIVE | change request `project.reinstate` | yes | yes |
| `start_closure` | ACTIVE, ON_HOLD or SUSPENDED | CLOSING | lifecycle | no | yes |
| `abort_closure` | CLOSING | ACTIVE | lifecycle | no | yes |
| `close` | CLOSING | CLOSED | change request `project.close` | yes | yes |
| `reopen` | CLOSED | ACTIVE | change request `project.reopen` | yes | yes |
| `archive` | CLOSED, REJECTED or CANCELLED | ARCHIVED | lifecycle | no | no |
| `cancel` | any state before CLOSING | CANCELLED | lifecycle | no | yes |
| `mark_split`, `mark_merged` | ACTIVE, ON_HOLD or SUSPENDED | SPLIT or MERGED | change request `project.split` or `project.merge` (lineage workflow only) | yes | yes |

Notes that come from the code:

- Calling `POST /v1/projects/{ref}/approve`, `/reject`, `/reinstate`, `/close` or `/reopen` directly does not change state. It returns `409` with the code `approval_required`. Use the change request endpoint or the approval decision endpoint instead.
- `mark_split` and `mark_merged` are refused by the domain outside the lineage workflow. The API can reach them only through the generic action route, which returns `409`.
- An action that is invalid for the current state returns `409` with the code `invalid_transition` and lists the allowed actions in the message.
- A governance freeze blocks every action except `hold` and `suspend`.
- A `project.close` change request is refused with `409` and the code `conflict` while a blocking item of the closure checklist fails. `GET /v1/projects/{ref}/closure-checklist` shows the checklist. See [Closure and reopening](../workflows/closure-and-reopening.md#closure-checklist).

## Terminal and read-only rules

- Closed, archived, rejected, cancelled, split and merged projects are read-only for everyone (the authorizer removes write permissions).
- Projects are never deleted. The database refuses `DELETE` on `projects`.

## Related

- [Approvals workflow](../workflows/approvals.md)
- [Closure and reopening](../workflows/closure-and-reopening.md)
- [Acceptance criteria](acceptance-criteria.md)
