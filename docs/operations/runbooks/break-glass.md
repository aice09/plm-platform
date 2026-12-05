# Runbook: break-glass access

**Purpose:** the procedure for an emergency use of platform administration. The specification (section 20, item 16) requires break-glass access to be time-bound, justified and audited.

**Status:** this procedure uses only the mechanisms that exist today. The platform has no break-glass elevation, no time-bound role and no emergency write path. The values marked **Default (2026-12-05)** were adopted under the owner's delegated authority, and the owner may change any of them. They are procedural: the platform does not enforce them. Items still marked **Owner decision** are open. Backlog: SEC-24. Threat: T-43 in the [Threat model](../../architecture/threat-model.md).

**Audience:** the owner (decides), holders of the `plm-admin` realm role (use), the on-call operator (records and verifies), and the reviewer of the after-review.

**Prerequisites:**

- Keycloak administration access for the realm `plm`, to assign or remove the realm role `plm-admin`. This is outside this repository.
- An active directory account for the person who will use the role. PLM refuses administration and reads from an inactive account (`authz.CanAdminister` and `authz.Permissions`).
- A ticket in which the emergency is recorded. Default (2026-12-05): a private record kept by the owner, never a public GitHub issue, because the repository is public. Required fields: who, reason, project references, planned actions, correlation ID, grant time, revocation time.

## 1. What break-glass can do today

| Capability | Who holds it | Mechanism |
|---|---|---|
| Read every project, its members, history, finance and resources. `RESTRICTED` projects need an internal identity: an external identity gets no permission on them (`authz.Permissions`) | `plm-admin` and `plm-auditor` | Read-only permission set in `authz.Permissions` |
| Run the hash-chain integrity check of a project (`GET /v1/projects/{ref}/integrity`) | `plm-admin` and `plm-auditor` | Handler `integrity` |
| Place a governance freeze with a reason (`POST /v1/projects/{ref}/freeze`) | `plm-admin` and `plm-approver` | Project service `Freeze` |
| Read and replace approval policies, and manage roles, classifications and project types (`/v1/admin/...`) | `plm-admin` | `authz.CanAdminister` |
| Resolve an RMS `project_conflict` finding with a reason | `plm-admin` | RMS service `ResolveConflict` |

What `plm-admin` cannot do:

- Change project data, transfer a project or change its lifecycle. These need a project permission the role does not carry.
- Add members or grant roles. The grant rule requires `members.manage` on the project.
- Decide approvals. The decision roles are `plm-approver` and `plm-security`, and a policy step may not name `plm-admin` (`service.go`, policy validation).
- Lift a governance freeze. Lifting needs an approved `project.unfreeze` approval.

There is no emergency write path. Default (2026-12-05): none is added. Adding one needs a new owner decision, a code change and review.

## 2. Who may use it

- Only holders of the realm role `plm-admin` may use break-glass. The role must be on the API allowlist, which it is.
- Default (2026-12-05): the owner is the only holder (maximum one). This is the compensating control "`plm-admin` is held by the owner only" in the decision log (ADR-0017). It is not checked by the platform.
- The platform does not enforce separation between `plm-admin` and `plm-approver`. Holding both lets one person change a policy and then decide approvals. See the recommendation in ADR-0017.

## 3. Grant

1. The owner approves the named person, the reason and the time window, in the ticket. Default (2026-12-05): the owner is the approver, and the ticket entry is the approval. Because the owner is also the only holder, this is self-approval; the after-review (section 7) is the check. PLM has no approval step for role grants and does not query Keycloak.
2. A Keycloak administrator assigns the realm role `plm-admin` to the person in the `plm` realm. The steps are in the Keycloak console and are not documented here.
3. The person signs in again, so that the new token carries the role. The API reads realm roles from the token on each request, not from a database.
4. Verify with the person's own token: `GET /v1/me` returns `platform_roles` containing `plm-admin` and `active` set to `true`.

Expected result: the administration call `GET /v1/admin/approval-policies` returns `200` for that person. Before the grant it returns `403` with `administration requires the plm-admin role`.

## 4. Use

1. Record in the ticket, before the action: who acts, the reason, the project code or reference, the planned actions and the start time.
2. Tag the investigation with one correlation ID. Send `X-Correlation-ID` with a value of up to 64 characters on each request. The API echoes it and writes it to the access log, so the requests can be found later.
3. Give a reason to every change. Catalog, role and policy changes need a reason (`a catalog change needs a reason`, `a policy change needs a reason`). A governance freeze needs a reason (`a freeze needs a reason`). Reads have no reason field, so the ticket is the justification for reads.
4. Keep to the capabilities in section 1. If a step needs a capability outside that list, stop and escalate to the owner.
5. Default (2026-12-05): one use lasts at most 4 hours from the grant. When it is exceeded, remove the role (section 5) and record the overrun in the ticket; a further use needs a new ticket entry.

## 5. Time bound and revocation

PLM does not expire platform roles. Access lasts as long as the Keycloak assignment and the directory account stays active. Default (2026-12-05): the time bound is enforced by hand. The holder removes the role at the end of the use, and at the latest 4 hours after the grant. Automatic removal in Keycloak is not set up.

To end access:

1. Remove the realm role `plm-admin` from the person in Keycloak.
2. The role stops counting when the person's current access token expires. The token lifetime is a Keycloak setting that this repository does not contain. Owner decision: confirm the value. The recommendation is 5 minutes or less, so that removal takes effect within minutes.

Verify: `GET /v1/admin/approval-policies` returns `403` for the person's new token, and `GET /v1/me` no longer lists `plm-admin`.

## 6. What is audited

| Action | Record | Where | Content |
|---|---|---|---|
| Policy, role, classification or project type change | `admin_audit` row | Database | `occurred_at`, `actor` (Talaan `user_id`, organization, department), `action` (for example `approval_policy.set`, `role.update`, `classifications.create`), `target`, `reason`, before and after state, `correlation_id` |
| Governance freeze or unfreeze, and other project changes | `project_events` row, hash-chained | Database | `occurred_at`, `type`, `actor`, `reason`, `correlation_id` |
| Every HTTP request | Access log line, message `http` | API standard output | `method`, `route`, `status`, `duration_ms`, `correlation_id`. No user field |
| Reads (project, history, integrity check) | No record in PLM apart from the access line | Not audited | Specification item 11 requires auditing sensitive reads. This is open (BACKLOG) |
| Role grant and revocation in Keycloak | Keycloak administration events, if enabled | Keycloak | Owner decision: enable administration events in the realm `plm` and set how long they are kept. The recommendation is at least 90 days |

Notes:

- `admin_audit` and `project_events` are append-only. Triggers refuse `UPDATE`, `DELETE` and `TRUNCATE`.
- The `actor` in both tables holds the Talaan user ID, not the Keycloak username. Map it through the directory, or through the `username` column of `identity_links`.
- The access log has no user. Link a request to a person through the correlation ID in the ticket.

## 7. After-review

Default (2026-12-05): the owner reviews, within 24 hours of the revocation. The owner is also the only holder, so this is a self-review; that residual risk is accepted until a second reviewer exists.

1. Fix the window from the grant to the revocation, as recorded in the ticket.
2. List the administrative changes in the window (read-only):

    ```sql
    SELECT occurred_at, actor, action, target, reason, correlation_id
    FROM admin_audit
    WHERE occurred_at >= '<window start>' AND occurred_at < '<window end>'
    ORDER BY id;
    ```

3. List the project events of the person in the window (read-only). Replace the placeholder with the person's Talaan user ID:

    ```sql
    SELECT occurred_at, project_id, type, reason, correlation_id
    FROM project_events
    WHERE occurred_at >= '<window start>' AND occurred_at < '<window end>'
      AND actor->>'user_id' = '<talaan-user-id>'
    ORDER BY seq;
    ```

4. For each project that was read or changed, run the integrity check with an auditor or administrator token: `GET /v1/projects/{ref}/integrity`. Expect `"intact": true`.
5. Compare the correlation IDs in the ticket with the access lines in the logs. The access lines show which routes were called. Reads that are not in the database are visible only here.
6. Confirm that the Keycloak role was removed, and that the ticket's reason matches the recorded changes.
7. Record the outcome in the ticket. Changes with no reason in the ticket, or with no matching ticket entry, go to the owner as an incident.

Expected result: every change in the window has an `admin_audit` or `project_events` row with a reason and a correlation ID that appears in the ticket, and every checked project reports `intact: true`.

## 8. Known limits

- Reads are not audited in PLM (see section 6).
- A single `plm-admin` can change an approval policy without a second approver. Dual control is open (SEC-12). `admin_audit` is append-only but not hash-chained or anchored outside the database (T-41; SEC-12, AUD-2). Both are described in ADR-0017.

## 9. Troubleshooting

| Symptom | Cause | Action |
|---|---|---|
| `403` `forbidden` with `administration requires the plm-admin role` | The role is missing from the token, or the token was issued before the grant | Check the role in Keycloak. The person signs in again. Check `GET /v1/me`. |
| `403` `forbidden` with `your account is not in the directory` | No directory account for the person | The owner creates or corrects the directory account. |
| `403` on the freeze endpoint with `governance freezes are placed by active approvers` | The token has neither `plm-approver` nor `plm-admin`, or the directory account is inactive | Check the realm roles and the account in the directory. |
| `403` on the integrity endpoint with `integrity checks are for active auditors and administrators` | The token has neither `plm-auditor` nor `plm-admin`, or the directory account is inactive | Check the realm roles and the account in the directory. |

## 10. Recovery and rollback

- Wrong grant: remove the role in Keycloak (section 5). Record the correction in the ticket.
- Wrong administrative change: do not edit `admin_audit`, which is append-only. Make a new change with a reason that corrects it. The audit log keeps both entries (the code comment says "corrections are new entries").
- Wrong governance freeze: lifting it needs an approved `project.unfreeze` approval. Follow [Approvals](../../workflows/approvals.md).
- Access that should not have been granted and that cannot be fixed by the steps above: escalate to the owner.

## References

- [Approvals](../../workflows/approvals.md)
- [Security](../../architecture/security.md), platform roles and audit sections
- [Threat model](../../architecture/threat-model.md), T-43
- [Decision log](../../DECISIONS.md), ADR-0017
- [Specification](../../PLM_Project_Requirements_and_Architecture.md), section 20, item 16
- [Identity link removal](identity-link-removal.md)
- [Approval stuck](approval-stuck.md)
