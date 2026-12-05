# API overview

The API is a versioned REST API under the `/v1` prefix, served by `plm serve` on `PLM_HTTP_ADDR` (default `:8080`). Every endpoint under `/v1` requires a bearer token. The formal contract is the OpenAPI document; see [OpenAPI contract](openapi.md). This page is the summary reference for the endpoints the server implements.

Examples use `https://plm.example.org` as the base URL. The real base URL depends on how the service is exposed; see [Helm chart](../deployment/helm.md).

## Authentication and headers

| Header | Direction | Meaning |
|---|---|---|
| `Authorization: Bearer <token>` | request | Required. Access token from the OIDC issuer. |
| `X-Correlation-ID` | both | Optional request ID (up to 64 characters). Generated when missing or too long. Always echoed in the response and included in errors and logs. |
| `Idempotency-Key` | request, `POST` only | Optional. Up to 128 characters. See below. |
| `If-Match` | request | Required on project updates (`PATCH`), lifecycle actions and responsibility changes. The project version as an integer, quoted or unquoted. `0` is refused. |
| `ETag` | response | Project responses carry the version as a quoted integer. |
| `Location` | response | On `201` for project creation. |
| `Idempotent-Replayed: true` | response | Set when a stored response is replayed. |

Requests are limited to 1 MiB. Request bodies must be JSON. Unknown fields are refused with `422`.

## Errors

Errors use one envelope:

```json
{
  "error": {
    "code": "invalid_transition",
    "message": "cannot activate a project that is DRAFT (allowed: [submit cancel])",
    "correlation_id": "6f1c2a1e-0000-4000-8000-000000000000"
  }
}
```

| HTTP status | Code | When |
|---|---|---|
| 401 | `unauthenticated` | Missing or invalid token |
| 403 | `forbidden` | Authenticated, but not allowed (role, separation of duties, inactive subject, not in directory) |
| 404 | `not_found` | Unknown resource, or a project the caller cannot read |
| 409 | `conflict` | Duplicate or overlapping record, or an approval of the same kind is already pending |
| 409 | `invalid_transition` | The lifecycle action is not allowed from the current state |
| 409 | `approval_required` | The action needs an approval; use the change request endpoint |
| 412 | `version_mismatch` | `If-Match` does not match the current version, or the project changed concurrently |
| 428 | `precondition_required` | A governed project write (`PATCH`, lifecycle action, responsibility change) has no `If-Match` header |
| 422 | `validation_failed` | Invalid input, unknown field, or a rule was broken |
| 404 | `not_found` | Also returned for an unknown lifecycle action name |
| 423 | `governance_frozen` | The project is under a governance freeze |
| 503 | `dependency_unavailable` | Talaan or another dependency cannot be reached |
| 500 | `internal` | Unclassified failure. Quote the correlation ID when reporting it. |

The `message` field is for people. Clients should branch on `code` and the HTTP status.

## Idempotency

A `POST` with an `Idempotency-Key` is recorded per authenticated user and key:

- A repeat with the same key and the same method, path and body returns the stored response, including its status, with `Idempotent-Replayed: true`.
- A repeat with the same key and a different body returns `422`.
- A repeat while the first request is still running returns `409`.
- If the first request failed with a server error (`5xx`), the key is released so the client can retry.
- The request's writes and its stored response commit in one transaction. The response is sent only after that commit. A request that panics or fails with `5xx` leaves no writes and no key, so a retry runs it again. A `4xx` rolls back its writes and its response is replayed; the one deliberate exception is a refusal that is journaled (such as a closure refused at approval), which commits its journal entry with the replayed `409`.

## Pagination

List endpoints return `{"items": [...], "next_cursor": "..."}`. Pass `next_cursor` back as `cursor` to get the next page. The field is absent on the last page.

| Endpoint | Default limit | Maximum | Cursor |
|---|---|---|---|
| `GET /v1/projects` | 50 | 200 | project code of the last item |
| `GET /v1/approvals` | 50 | 200 | opaque and encrypted (SEC-33); a cursor that does not open is `422`. A request scans at most 10 times `limit` rows, so a page can be short or empty while `next_cursor` is set |
| `GET /v1/projects/{ref}/history` | 100 | 500 | sequence number of the last event |

## Dates

Timestamps are RFC 3339 (for example `2026-12-05T09:00:00Z`). Query parameters `at`, `timestamp`, and body fields `valid_from` and `valid_until` accept RFC 3339 values.

## Project references

Endpoints that take `{ref}` accept either the project UUID or the project code (for example `PRJ-2026-0001`). A reference the caller cannot read returns `404`.

## Endpoints

| Method and path | Purpose |
|---|---|
| `GET /v1/me` | Current subject: user ID, username, relationship, organization, department, active flag, platform roles |
| `GET /v1/projects` | List visible projects. Filters: `status`, `owner_organization_id`, `department_id`, `classification`, `q` (name or code), `cursor`, `limit` |
| `POST /v1/projects` | Create a project in `DRAFT` (`201`) |
| `GET /v1/projects/{ref}` | Project detail, with `allowed_actions` and `permissions` for the caller. `allowed_actions` includes `freeze` exactly when the caller may place a governance freeze (active `plm-approver` or `plm-admin`), the project is not terminal and it is not already frozen. Freeze is not a lifecycle transition: it has its own endpoint below. |
| `PATCH /v1/projects/{ref}` | Update `name`, `description`, `objective` or `type`. Requires `If-Match`. |
| `POST /v1/projects/{ref}/{action}` | Lifecycle action (see the list below). Optional body `{"reason": "..."}`. Requires `If-Match`. |
| `POST /v1/projects/{ref}/approve` | Approve the pending proposal. Requires `If-Match` with the project's version. Optional `reason`. Needs read access to the project; other approvers use `POST /v1/approvals/{id}/decision` (GOV-7). |
| `POST /v1/projects/{ref}/reject` | Reject the pending proposal. Requires `If-Match` with the project's version, and `reason`. Needs read access to the project; other approvers use `POST /v1/approvals/{id}/decision` (GOV-7). |
| `POST /v1/projects/{ref}/responsibilities` | Hand over `sponsor`, `manager` or `technical_lead`: body `{"responsibility", "user_id", "reason"}` |
| `POST /v1/projects/{ref}/freeze` | Place a governance freeze. Body `{"reason"}`. Approvers and admins only. Freezing a frozen project is a no-op that answers `200`. |
| `POST /v1/projects/{ref}/change-requests` | Open a governed change: body `{"kind", "payload", "reason"}`. Returns `201` with the approval. Lineage kinds `project.split`, `project.merge` and `project.spin_off` are described in [Lineage](../workflows/lineage.md). |
| `GET /v1/projects/{ref}/lineage` | Lineage graph: ancestors and descendants. Query: `depth` (default 3, at most 10). Only projects the caller can read are included. |
| `GET /v1/projects/{ref}/members` | Members. Query: `at` (effective at an instant), `include_ended=true`. |
| `POST /v1/projects/{ref}/members` | Add a member: body `user_id`, `role`, optional `valid_from`, `valid_until`, `sponsor_id`, `justification`, `reason`. `201` for internal users, `202` with an approval for external users. |
| `DELETE /v1/projects/{ref}/members/{id}` | End a membership. Reason in the query string: `?reason=...` (required). |
| `GET /v1/projects/{ref}/departments` | Department participations of the project |
| `POST /v1/projects/{ref}/departments` | Join a department: body `department_id`, `purpose` (required), optional `valid_from` and `valid_until`. A department of another organization returns `202` with an approval. |
| `POST /v1/projects/{ref}/departments/{department_id}/leave` | End a participation: body `reason` (required) |
| `GET /v1/projects/{ref}/resource-requests` | Resource requests of the project, with RMS operation status. `503` while `PLM_RMS_MODE` is `disabled`. |
| `POST /v1/projects/{ref}/resource-requests` | Request resources: body `resource_type`, `quantity` (required), optional `region`, `purpose`. Only for an active project. Returns `202`; RMS processes it asynchronously. |
| `GET /v1/projects/{ref}/resource-requests/{id}` | One resource request of the project |
| `GET /v1/projects/{ref}/resources` | Resources RMS reports for the project (projection) |
| `POST /v1/projects/{ref}/resource-conflicts/{rms_resource_id}/resolve` | Closes a `project_conflict` finding. Body `{"reason"}` (required). Only `plm-admin`; journalled as `resource_drift_resolved`. `503` while RMS is disabled. |
| `GET /v1/projects/{ref}/history` | Journal events, oldest first. Query: `cursor`, `limit`. |
| `GET /v1/projects/{ref}/history/at` | Project state and members at `timestamp` (required, RFC 3339) |
| `GET /v1/projects/{ref}/integrity` | Hash-chain check of the journal. Auditors and admins only. |
| `GET /v1/events/{id}` | One journal event, if the caller can read its project |
| `GET /v1/approvals` | Approval queue. Filters: `status`, `project`, `cursor`, `limit`. |
| `GET /v1/approvals/{id}` | One approval |
| `POST /v1/approvals/{id}/decision` | Body `{"decision": "approve" or "reject", "reason"}` |
| `POST /v1/approvals/{id}/cancel` | Requester cancels a pending approval. Optional `reason`. |
| `GET /v1/roles` | Project role catalog |
| `GET /v1/admin/approval-policies`, `GET`/`PUT /v1/admin/approval-policies/{kind}` | Approval policy (ordered steps with role and quorum). Platform administrators only. |
| `POST /v1/admin/roles`, `PUT`/`DELETE /v1/admin/roles/{key}` | Configurable project roles. System roles cannot be changed or deleted. Administrators only. |
| `GET`/`POST /v1/admin/classifications`, `PUT /v1/admin/classifications/{key}` | Classification catalog. System values cannot be deactivated. Administrators only. |
| `GET /v1/admin/operations` | Operations counts for the console: `version` and `commit`, outbox `pending`, `failed` and `oldest_pending_age_seconds`, RMS dispatch `pending` and `failed` requests, open `directory_drift` findings, `directory_sync` (`last_succeeded_at`, `last_status`, `last_error_code`, `age_seconds`), `sharing_notices_owed`, `generated_at`. Counts only, never rows or identities. Auditors and administrators. Sent with `Cache-Control: no-store`. |
| `POST /v1/admin/directory/sync` | Asks the worker to sync the directory now (ADR-0021). Records a run in status `REQUESTED` and answers `202` with `{"id","status":"REQUESTED"}`. The worker claims it within about 15 seconds. A request while one is waiting answers the waiting run. No reason is required. Administrators only. Answers `409` in local mode, where no run would serve the request. |
| `GET /v1/admin/directory/sync-runs` | The latest 20 directory sync runs, newest first: `id`, `started_at`, `finished_at`, `status` (`REQUESTED`, `RUNNING`, `SUCCEEDED`, `FAILED`), `error_code` (`unreachable`, `timeout`, `tls_failed`, `bind_failed`, `mapping_failed`, `too_many_removals`, `internal`; codes only), `added`, `updated` and `deactivated`. Administrators and auditors. Sent with `Cache-Control: no-store`. |
| `GET /v1/admin/directory/source` | The stored directory source (ADR-0021): `mode` (`ldap` or `local`), `url`, `bind_dn`, `base_dn`, `ca_pem`, `password_set` and `updated_at`. The password and its ciphertext are never returned. `404` when no source is stored (the deploy-time adapter is the source). Administrators and auditors. Sent with `Cache-Control: no-store`. |
| `GET /v1/admin/directory/organizations`, `.../departments`, `.../users` | Every directory row, active or not (ORG-5). `items` and `truncated` (true above 5000 rows). Administrators and auditors. Sent with `Cache-Control: no-store`. |
| `POST /v1/admin/directory/organizations` `{name, reason}`, `PUT /v1/admin/directory/organizations/{id}` `{name, active, reason}` | Create or change an organization (ORG-5, local mode only). Deactivation is refused with `409` while it has active departments or users. Administrators only. Audited as `directory_organization.create` or `.update`. |
| `POST /v1/admin/directory/departments` `{organization_id, name, reason}`, `PUT /v1/admin/directory/departments/{id}` `{organization_id, name, active, reason}` | Create or change a department (local mode only). Its organization must exist, and be active when the department is active. Moving it moves its users. Deactivation is refused with `409` while it has active users. Audited as `directory_department.*`. |
| `POST /v1/admin/directory/users` `{username, display_name, department_id, relationship, reason}`, `PUT /v1/admin/directory/users/{id}` `{display_name, department_id, relationship, active, reason}` | Create or change a directory user (local mode only). The username matches `^[a-z0-9._-]{1,64}$`, is fixed, and is never reused. The organization follows the department. Audited as `directory_user.*`. Every ORG-5 write answers `409` unless the source is `local`. An administrator cannot deactivate their own entry (`409`). |
| `PUT /v1/admin/directory/source` | Replaces the directory source. In `ldap` mode, `url` (`ldaps://` only), `bind_dn`, `base_dn` and `ca_pem` are required and a bind password must be stored. `bind_password` is write-only: omitted keeps the stored one. `409` when `ldap` is asked for without `PLM_SECRETS_KEY`, and when `local` is asked for while the caller is not an active row of the directory tables (run a sync first, so no administrator is locked out). A reason is required. Audited as `directory_source.set`, with the password recorded only as `set` or `unchanged`. Administrators only. |
| `GET`/`POST /v1/admin/project-types`, `PUT /v1/admin/project-types/{key}` | Project type catalog, checked on project create and details update. Administrators only. |
| `GET`/`PUT`/`DELETE /v1/admin/organizations/{org_id}/owner` | Recorded owner of an organization (ADR-0020, step 1). PUT takes `{"user_id","reason"}` and needs an active member of the organization; DELETE needs a JSON body `{"reason"}`. Every change is audited. Administrators only. Nothing enforces the owner yet. PUT takes no `If-Match`: it replaces the whole record, the last write wins, and `admin_audit` keeps the before and after state of each change. |
| `GET /v1/directory/organizations` | Organizations from the directory. Internal callers see all; others see only their own organization (SEC-18) |
| `GET /v1/directory/organizations/{id}/departments` | Departments of one organization. Another organization than the caller's is `404` for non-internal callers (SEC-18) |
| `GET /v1/directory/users?q=...&organization_id=...` | User search for internal users by username or display name. `q` needs at least 3 characters (surrounding spaces ignored). Optional `organization_id` keeps only that organization's users before the 20-result cap, so a member is found even when more than 20 others match; an unknown organization is `404`. Returns up to 20 results, without e-mail addresses (SEC-18) |
| `GET /v1/directory/users/{id}` | One directory user by Talaan ID, with the same rule as the search: internal callers only (`403` otherwise), no e-mail address. An unknown ID is `404` |
| `GET /v1/integrations/health` | Status of `postgres` and `talaan`. `200` when all are ok, otherwise `503`. |

### Lifecycle actions

`{action}` in `POST /v1/projects/{ref}/{action}` may be one of:

`submit`, `withdraw`, `start_review`, `return`, `activate`, `hold`, `resume`, `suspend`, `start_closure`, `abort_closure`, `archive`, `cancel`.

`freeze` appears in `allowed_actions` for callers who may freeze, but it is not a value of `{action}`: use `POST /v1/projects/{ref}/freeze`.

Actions that need an approval (`approve`, `reject`, `reinstate`, `close`, `reopen`) return `409` with `approval_required` when called here. Use the endpoints above. To check whether a project can be closed, read `GET /v1/projects/{ref}/closure-checklist`. An unknown action returns `404`. Lifecycle rules are in [Lifecycle](../product/lifecycle.md).

### Examples

Create a project:

```bash
curl -s -X POST https://plm.example.org/v1/projects \
  -H "Authorization: Bearer $PLM_TOKEN" \
  -H "Content-Type: application/json" \
  -H "Idempotency-Key: create-atlas-001" \
  -d '{
    "name": "Atlas",
    "objective": "Map the research data estate",
    "justification": "Needed for the 2027 plan",
    "classification": "INTERNAL",
    "owner_organization_id": "<talaan organization id>",
    "primary_department_id": "<talaan department id>",
    "sponsor_id": "<talaan user id>"
  }'
```

Submit with optimistic concurrency:

```bash
curl -s -X POST https://plm.example.org/v1/projects/PRJ-2026-0001/submit \
  -H "Authorization: Bearer $PLM_TOKEN" \
  -H "If-Match: \"1\""
```

Expected result for the create request: `201` with the project JSON, including `code`, `status` set to `DRAFT`, and `origin`. The `ETag` header holds the version.

## Not implemented yet

The following endpoints from specification section 16 do not exist: `PATCH /v1/projects/{ref}/members/{id}`; the department endpoints (`GET` and `POST /v1/projects/{ref}/departments` and the leave action); the budget endpoints (`GET /v1/projects/{ref}/budgets` and `POST /v1/projects/{ref}/budget-change-requests`); all transfer request endpoints; the relationship endpoints (`GET` and `POST /v1/projects/{ref}/relationships`); and `POST /v1/integrations/reconcile`. The implemented paths use `{ref}` where the specification uses `{project_id}`. see BACKLOG

## Related

- [Security](../architecture/security.md)
- [Workflows](../workflows/project-initiation.md)
