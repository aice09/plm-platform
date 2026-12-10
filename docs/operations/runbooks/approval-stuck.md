# Runbook: approval stuck

**Symptoms:** a change request is rejected with `409` `conflict`; a governed action stays in `PENDING`; the requester cannot resubmit; a project is frozen (`423` `governance_frozen`) while the approval is open.

**Audience:** requester, the approver with the required role, and the on-call operator. **Approval:** the decision itself is a human business decision. The operator does not decide approvals and does not edit `approvals` rows.

## How approvals work

- A governed action creates a row in `approvals` with `status` `PENDING`, a `kind`, the `required_role` and the `requested_by` identity.
- A database rule allows only one `PENDING` approval per project and kind (`approvals_one_pending`). A second request of the same kind is refused with `409` `conflict` until the first is decided. Approvals of kind `membership.external_access` and `participation.cross_org` are excluded from this rule.
- The decider must differ from the requester. The database enforces this with a check on `decided_by` and `requested_by`.
- An executed approval has `executed_at` set.

## Check

1. List open approvals through the API with an authorized token: `GET /v1/approvals`. Read one with `GET /v1/approvals/{id}`.

2. Or read the queue directly (read-only).

    ```sql
    SELECT id, project_id, kind, required_role, requested_by, requested_at
    FROM approvals
    WHERE status = 'PENDING'
    ORDER BY requested_at;
    ```

3. Find the approver holding `required_role`. If nobody with that role is active, the request cannot be decided. Escalate to the governance owner.

## Actions by role

| Who | Action | Endpoint |
|---|---|---|
| Approver with `required_role` | Approve or reject | `POST /v1/approvals/{id}/decision` |
| Requester | Cancel their own pending request | `POST /v1/approvals/{id}/cancel` (only the requester may cancel) |
| Operator | Read the queue and report the case to the governance owner | Read-only queries above |

## Step with no decider (policy)

A multi-step approval (see [Approvals](../../workflows/approvals.md#policy)) waits forever when the current step's role has no active holder, or its quorum is above the number of holders. The approval stays `PENDING` with `current_step` pointing at that step, and `required_role` shows its role.

1. Read the approval: `GET /v1/approvals/{id}` (auditor or step-role token). Note `current_step`, `required_role` and `steps`. The `steps` are the copied policy of this approval.
2. Check the holders of that role. Find the approval's steps in `GET /v1/admin/approval-policies` (current policy, for comparison).
3. Fix the policy, not the approval: `PUT /v1/admin/approval-policies/{kind}` with `plm-admin`, a reason, and steps whose roles have holders. This changes new approvals only.
4. Unblock the pending approval: the requester cancels it (`POST /v1/approvals/{id}/cancel`) and submits again. An administrator cannot cancel another person's approval; there is no admin cancel endpoint yet. If the requester has left the directory, the decision returns `409` `conflict` and the approval stays `PENDING`; the requester cannot be re-checked. Escalate to the governance owner.
5. Record the policy change reason and the cancelled approval id in the incident notes.

Verify: the new approval shows the corrected `steps`, and its `current_step` is decided by a holder of the step's role.

## Known gap

Withdrawing or returning a proposal cancels its pending `project.approval`, so that case does not get stuck. A `PENDING` approval that remains blocks a resubmission of the same kind. Only the requester can cancel it. There is no operator path in the API. Report this case to the owner of the workflow. See [Approvals](../../workflows/approvals.md) and the open items in [BACKLOG](https://github.com/aice09/plm-platform/blob/main/docs/BACKLOG.md).

## Mitigation

- Ask the approver to decide, or the requester to cancel, through the API.
- If the requester is unavailable and the approval blocks work, escalate to the governance owner. The owner decides whether another process is used. Do not change rows in `approvals` directly.
- A freeze (`423` `governance_frozen`) is cleared through the approval flow described in [Approvals](../../workflows/approvals.md). Read `freeze_reason` on the project first.

## Verify

- The read-only queue no longer lists the case, or lists it with a recorded decision.
- The project's `status` and `governance_frozen` fields show the expected state after the decision.
- The requester can submit a new request if one is still needed.

## References

- [Approvals](../../workflows/approvals.md)
- [Lifecycle](../../product/lifecycle.md)
- [Troubleshooting](../troubleshooting.md)
