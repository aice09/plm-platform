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
| `participation.cross_org` | `POST /v1/projects/{ref}/departments` for a department of another organization (returns `202`) | The department joins the project with the approved validity | No effect |

Kinds `project.approval` and `membership.external_access` cannot be requested through the change request endpoint; they are opened by their own workflows.

## Rules

- **One pending approval per project and kind.** A second request while one is pending returns `409`. External access approvals are exempt, so several can be pending.
- **Decision rights.** The decider needs the role of the current step (`plm-approver` under the default policy) and must be an active `INTERNAL` user. A platform decision role does not need membership of the project. The decision is refused with `403` for the role, the relationship and the separation of duties. An external identity holding `plm-approver` is refused with `403`, whatever its project roles.
- **Separation of duties.** The initiator of the project, the requester of the approval, the requester of the change and the subject of the change (the `user_id` of a membership or external-access request) cannot decide it at any step. The subject exclusion applies even if the directory later records the subject as internal staff. A person decides an approval once: they cannot count for two steps or twice for one step. Those checks return `403`.
- **Cross-organization joins (SEC-9, ADR-0020).** The owner of the joining department's organization decides a `participation.cross_org` approval. "Receiving" is that organization, the one the department belongs to, because its consent is what the join needs. The decider needs the step's role and must be the active owner of that organization, checked at every decision, so a pending approval follows a change of owner. Otherwise the decision is refused with `403`. If the organization has no active owner (none recorded, or the owner's account is inactive or has left the organization), a join is refused with `403` when requested and every decision is refused with `403`; nothing falls back to `plm-admin`. An owner who requested the join or initiated the project is refused with `409`, both when requested and at decision, because the approval could never be decided. Same-organization joins are unchanged. Owners are recorded by an administrator (`PUT /v1/admin/organizations/{org_id}/owner`). Deploy only after owners are recorded.
- **Decisions on a project review.** Starting or returning a proposal review (`POST /v1/projects/{ref}/start_review` and `return`) uses the same decision rules: the reviewer must be an active internal `plm-approver`, and not the initiator.
- **Grant ceiling on external access.** An approved external access is executed only if its requester still holds `members.manage` on the project and the role's permissions are within the requester's permissions, checked at execution. If not, the decision is refused with `403` and the approval stays `PENDING`. If the requester has left the directory, the grant cannot be checked: the decision is refused with `409` `conflict` and the approval stays `PENDING`. See [Security](../architecture/security.md#membership-grants).
- **Steps and quorum.** A policy is an ordered list of 1 to 5 steps, each with a role and a quorum of 1 to 10 distinct approvers (see [Policy](#policy)). An approve that does not meet the quorum is recorded and the approval stays `PENDING`. A rejection at any step rejects the whole approval. The change executes only when the last step is met.
- **Execution is atomic.** The decision, the execution of the change and the approval status update commit together. If the change can no longer be applied (for example the project changed state), the whole decision is rolled back, and the approval stays `PENDING`.
- **Precheck at request time.** When a change is requested, the change is applied to a copy of the project first. An impossible request is refused immediately, so approvers never approve an impossible change.
- **Cancellation.** Only the requester may cancel a pending approval (`POST /v1/approvals/{id}/cancel`). There is no expiry.
- **Visibility.** An active `INTERNAL` approver, auditor, or holder of the current step's role sees the queue and the approval detail of every project, without membership. An external identity sees an approval only as a reader of its project: a project it is a member of and may read. A `RESTRICTED` project is therefore hidden from external subjects. Approvals the caller may not see return `404` on the detail, and are left out of the queue. The list filters by project with `?project=`. An active internal approver or auditor may filter by any project. Anyone else, including a holder of only a step role such as `plm-security`, must read the project as a member. A project they cannot read and a project that does not exist both return `404` with the same message.
- **Scan cap.** One request scans at most 10 times `limit` queue rows, hidden ones included. When the cap is reached, the page can be shorter than `limit` or empty, and `next_cursor` points at the last scanned row, so the next request resumes after it.
- **Cursor.** `next_cursor` is opaque and encrypted (SEC-33). It reveals no approval, hidden or visible, and is not a row id. It is sealed with a key derived from the database password in `PLM_DATABASE_URL`, so a cursor from before a password rotation, or one that was changed, is refused with `422`. Start the queue again without a cursor.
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
    Apr->>API: POST /v1/approvals/{id}/decision (If-Match: version) {decision: approve, reason}
    API->>DB: decide, apply change, mark EXECUTED (one transaction)
    API-->>Apr: 200 approval (EXECUTED)
```

For a rejection the decision is recorded and the executor's reject step runs. Only `project.approval` has a reject effect.

## Endpoints

| Method and path | Purpose |
|---|---|
| `GET /v1/approvals` | Queue. Filters: `status`, `project` (project ID or code), `cursor`, `limit` (default 50, maximum 200). |
| `GET /v1/approvals/{id}` | One approval |
| `POST /v1/approvals/{id}/decision` | Body `{"decision": "approve" or "reject", "reason": "..."}`. A rejection needs a reason. Requires `If-Match` with the approval's `version`: `428` when missing, `412` when stale. |
| `POST /v1/approvals/{id}/cancel` | Requester cancels a pending approval. Optional reason. Requires `If-Match` with the approval's `version`, as for a decision. |
| `POST /v1/projects/{ref}/change-requests` | Opens a governed change. Body `{"kind", "payload", "reason"}`. Returns `201`. |
| `POST /v1/projects/{ref}/approve` and `/reject` | Decide the pending `project.approval` of a project. Needs read access to the project; an approver who is not a member gets `404` and decides through `POST /v1/approvals/{id}/decision` instead (GOV-7) |

## Policy

Each kind has a policy: ordered steps, each with a `role` and a `quorum`. A kind with no stored policy uses one step, `plm-approver` with quorum 1, which is the behaviour before policies existed.

- A step's role must be a decision role: `plm-approver` or `plm-security` today. The list is in code (`DecisionRoles`, `services/api/internal/governance/domain`), so adding a decider is a code change and a review. `plm-auditor` (read-only) and `plm-admin` (policy administration) are refused, and so is any other role. A policy with an unlisted role returns `422`.
- The platform cannot check that a decision role has active holders. Platform roles come from Keycloak, which PLM does not query. Check the holders before saving (see below).
- An approval copies the steps current when it is opened. Changing a policy affects only approvals opened afterwards.
- Administrators read and replace policies (`plm-admin` only; every change is written to the admin audit log):

| Method and path | Purpose |
|---|---|
| `GET /v1/admin/approval-policies` | Policy of every kind; `default: true` where none is stored |
| `GET /v1/admin/approval-policies/{kind}` | Policy of one kind |
| `PUT /v1/admin/approval-policies/{kind}` | Body `{"steps": [{"role", "quorum"}], "reason"}`. Replaces the steps. |

### Steps nobody can decide

An approval waits forever when its current step has no decider. This happens when the step's role is held by nobody active, or when the step's quorum is higher than the number of active holders. The platform does not detect or report this.

- Changing the policy fixes new approvals only. Pending approvals keep the steps they copied when they opened.
- To unblock a pending approval, the requester cancels it (`POST /v1/approvals/{id}/cancel`) and submits the change again. For a proposal, `withdraw` also cancels the pending approval, then `submit` opens a new one under the current policy.
- An administrator cannot cancel someone else's approval: there is no admin cancel endpoint yet. If the requester has left, escalate as described in the [approval-stuck runbook](../operations/runbooks/approval-stuck.md).
- Before saving a policy, check that every step's role has active holders and that each quorum is at most their number.

Policy administrators should not also hold `plm-approver`. See the recommendation in DECISIONS, ADR-0017. Dual control for policy changes is not enforced (known gap, ADR-0017).

Policies are not seeded with the section 11.6 decision-makers. Those rows need the owner's decision on who holds each role (see the assumption in DECISIONS, ADR-0015).

Visibility of the queue follows the steps: a holder of a platform role other than `plm-approver` or `plm-auditor` sees the pending approvals whose current step needs that role, without a project filter. External identities see only the rows of projects they can read as members.

## Related

- [Project initiation](project-initiation.md)
- [Closure and reopening](closure-and-reopening.md)
- [Approval stuck runbook](../operations/runbooks/approval-stuck.md)
