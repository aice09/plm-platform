# Integrations

This page records each integration contract as the code implements it. Where a specification requirement has no code, the status says so.

## Talaan

Talaan is the authoritative directory of people, organizations and departments. PLM reads it; PLM never writes to it.

### Implemented contract

The adapter `services/api/internal/organization/adapters/talaan/talaan.go` calls the Talaan HTTP search API:

- Request: `GET {PLM_TALAAN_URL}/api/v1/search` with query parameters `base`, `scope`, `filter` and `attrs`.
- Authentication: HTTP basic authentication with `PLM_TALAAN_USERNAME` and `PLM_TALAAN_PASSWORD`. The account is read-only.
- TLS: the system trust store is used unless `PLM_TALAAN_CA_FILE` names a PEM file.
- Response: a JSON array of entries, each with `dn` and `attributes`. A `404` response means the base entry does not exist and is treated as an empty result.
- Timeout: 5 seconds per request. Errors other than not-found become `dependency_unavailable`.
- Cache: lookups are cached for 1 minute in memory.

### Read model and sync (ORG-4, ADR-0021)

PLM keeps its own copy of the directory in the tables `directory_organizations`, `directory_departments` and `directory_users`. The ID of every row is the source ID (the Talaan `entryUUID`), so references stay valid.

- **Sync.** The worker copies the source into the tables every `PLM_DIRECTORY_SYNC_INTERVAL` (default `10m`, at most `15m`). An administrator can request a run now with `POST /v1/admin/directory/sync`; the worker picks it up within about 15 seconds. Each run is recorded in `directory_sync_runs` with its status, counts and, on failure, an error code: `unreachable`, `timeout`, `tls_failed`, `bind_failed`, `mapping_failed`, `too_many_removals` or `internal`. Raw error text and DNs are never stored. A source answer with no organizations, departments or users fails as `mapping_failed`. A run that would deactivate, or strip of their organization (a missing department), more than `PLM_DIRECTORY_SYNC_MAX_REMOVED_PERCENT` of the active users (default 50; up to 5 users are always allowed) fails as `too_many_removals` and changes nothing. Removing every active user is refused whatever the floor, unless the limit is 100. Only active usernames are unique, so the source can give a removed person's username to a new entry, and two usernames can swap in one run. The Talaan adapter caches search results for one minute, so a run can copy data up to a minute old. Only one run can hold the sync lock at a time; a second run is skipped with "already running".
- **Upsert, never delete.** A row the source no longer returns is marked inactive and keeps its ID. A returning row is reactivated under the same ID. Usernames are unique in the users table.
- **Cutover.** Reads go to the Talaan adapter until the first sync succeeds. After that they go to the tables. The server checks for a successful run every 30 seconds until it finds one, then keeps using the tables. An inactive organization or department answers `not_found`, as the directory does for an entry that is gone, so reconciliation still reports a dissolved department. A user looked up by ID or username is returned with its `active` flag; searches return active users only.
- **Rollback.** The tables are additive. The previous release never reads them, so rolling back the release restores the direct Talaan reads; the table rows and sync runs stay in the database and are harmless.
- **Search.** `GET /v1/directory/users` with `organization_id` filters by organization in the query itself. Against the source the filter is part of the LDAP query; against the tables it is part of the SQL. Either way a member is found even when more than 20 others match.
- **Freshness.** The worker exports `plm_directory_sync_last_success_timestamp_seconds`. The `PLMDirectorySyncStale` alert fires when the last success is older than three intervals.

### Attribute mapping

| Object | Location in the directory | Attributes used | Notes |
|---|---|---|---|
| User | `ou=people` under the base DN, `inetOrgPerson` | `entryUUID` (ID), `uid` (username), `cn` and `displayName`, `employeeType`, `departmentNumber`, `pwdAccountLockedTime` | `employeeType` must be `INTERNAL` or `RESEARCHER`; any other or missing value is treated as `EXTERNAL` (fail-safe). `departmentNumber` holds the department's entry UUID. The user is inactive when `pwdAccountLockedTime` is set. |
| Organization | `ou=organizations` under the base DN, `organization` class | `entryUUID`, `o` | Active is always reported as true because the directory has no such flag in this mapping. |
| Department | `organizationalUnit` directly under an organization | `entryUUID`, `ou` | The owning organization comes from the parent entry. Active is always reported as true. |

The base DN is configured with `PLM_TALAAN_BASE_DN`. The adapter builds `ou=people,<base>` and `ou=organizations,<base>`.

### Directory source (ORG-4 step B, ADR-0021)

An administrator chooses the source through `GET` and `PUT /v1/admin/directory/source`. The stored source takes precedence over the deploy-time `PLM_TALAAN_*` adapter, which is used only while no source is stored.

- **`ldap` mode.** The worker builds an LDAP client for each run from the stored source, so a change takes effect at the next run without a restart. The client is `services/api/internal/organization/adapters/ldap` (go-ldap v3). It accepts `ldaps://` only and trusts the configured CA bundle alone; it never skips certificate verification. Each call dials, binds with the stored bind DN and password, reads and closes. Users are read in pages. The mapping is the one in the table above, with `entryUUID` as the ID and the same locked-account and `employeeType` rules. Failures are stored as sync codes only: `unreachable`, `timeout`, `tls_failed`, `bind_failed` or `mapping_failed`. Neither the bind DN, the password nor raw LDAP text reaches a stored code or a message. Only the worker contacts the directory; the API pod has no LDAP egress.
- **`local` mode.** The worker starts no run and records nothing. The tables are then the directory: administrators create and edit organizations, departments and users through `/v1/admin/directory/*` (ORG-5). Every change needs a reason, is audited in `admin_audit` with its before and after state, and is refused with `409` unless the stored source is `local`. IDs are new UUIDs. Nothing is deleted: a user, department or organization is deactivated (`active: false`), and a parent with active children is not deactivated. A username is never reused, even after deactivation. A department moved to another organization moves its users with it. The cutover gate answers from the tables while the source is `local`. A switch to `local` needs the caller to be an active row of the tables, so a sync runs first; otherwise every sign-in would be refused, the administrator's own included, and the switch is refused with `409`. Switching back to `ldap` keeps the rows and the next successful sync matches them by ID. A never-synced install reads from the deploy-time source again after such a switch back, and one that synced before keeps the tables. A row a sync does not find is deactivated then, so a locally created user that is not in the LDAP directory is deactivated by the first sync after the switch back.
- **Bind password.** Write-only. It is sealed with AES-256-GCM under `PLM_SECRETS_KEY` (see the configuration docs). No response, audit row or stored column holds it in clear. The audit view records `set` or `unchanged`.
- **Start-up.** The server and the worker refuse to start when the stored source is `ldap` and its password cannot be opened with the configured keys. A missing `PLM_SECRETS_KEY` is accepted while no `ldap` source is stored.
- **Not verified in CI.** No LDAP server runs in CI. The mapping and the error codes are unit tests. The connection to a live directory and the ID parity with the HTTP adapter are checked only on the target cluster. Until that check passes, do not store an `ldap` source there: once one is stored, runs read from LDAP, not from the HTTP adapter (ADR-0021, the removal of the HTTP adapter follows that check). The check is planned as a read-only comparison of IDs, not by storing a source (ORG-4 in the backlog).
- **Known limits.** The LDAP client opens one connection per call and reuses none: a run makes one connection for the organizations, one per organization for its departments, and one for the users. `POST /v1/admin/directory/sync` answers `409` in `local` mode. A sync that was already reading when the source changed to `local` fails at its write: the write takes the source lock and re-checks the mode, so it cannot deactivate rows created in `local` mode. The stored bind DN, base DN and CA bundle are shown to auditors, and the bind password is shown to no one.

### Known limits

- The adapter's change feed (`Changes`) exists but no caller uses it. Organizational changes are detected only by the periodic reconciliation, which compares every department reference. Deleted and moved departments are therefore found within about 15 minutes. Once the tables serve reads, reconciliation compares against the tables, so a change in the source is found up to one sync interval later. The `talaan` integration health check probes the source directly, not the tables.
- The user search matches username and display name only, and returns neither `mail` nor any e-mail address (SEC-18). Talaan has no size parameter in this contract, so every match is fetched before the 20-result cap is applied.
- The source reports organization and department active flags as always `true`. Once the tables serve reads, a department or organization the source no longer returns is inactive there and answers `not_found`, so a dissolved department is detected as missing.
- A locked user (`pwdAccountLockedTime` set) is stored inactive and answers `active: false`, as the source does. A user the source no longer lists also answers `active: false` in table mode, where the source answered `not_found`. Every caller refuses an inactive user, so access is the same.
- The user search on the tables matches `display_name` (the source's `displayName`, or `cn` when that is empty), not `cn` alone.
- The specification's requirement to consume organizational events (section 6) is not met. see BACKLOG

## Keycloak

Keycloak is the OpenID Connect issuer. PLM validates access tokens; it does not issue them.

### Implemented contract

| Item | Behaviour |
|---|---|
| Discovery | `serve` calls OIDC discovery for `PLM_OIDC_ISSUER` at startup. Failure stops the process. |
| Signature | Checked against the issuer's published keys. Accepted algorithms: `RS256`, `ES256`, `PS256`. |
| Issuer | Must equal the discovered issuer of `PLM_OIDC_ISSUER`. |
| Audience | Must contain `PLM_OIDC_AUDIENCE` (default `plm-api`). |
| Authorized party | When the token has an `azp`, it must be one of `PLM_OIDC_AUTHORIZED_PARTIES` (the web client). Tokens without `azp` are accepted. |
| Expiry | Checked by the verifier. |
| Subject | Mapped to a Talaan user ID (see [Configuration](../getting-started/configuration.md), section "Subject mapping"). |
| Platform roles | Realm roles on the allowlist are copied into the subject: `plm-admin`, `plm-approver`, `plm-auditor`, `plm-security`. Other realm roles are ignored. |
| Organization and department | Taken from the directory on every request, not from token claims. |

Key rotation is handled by the verifier library; this repository does not test it.

### Not implemented

- Client-side OIDC and session handling in the web frontend (`apps/web`, NextAuth route under `app/api/auth`). These run outside the API and are not covered here.
- Pushing project group or role projections to Keycloak. The specification allows this (section 7.2); there is no code for it. see BACKLOG

## Webhook subscribers

Journal events are delivered by the worker to each URL in `PLM_OUTBOX_WEBHOOK_URLS`.

### Request format

| Part | Value |
|---|---|
| Method | `POST` |
| `Content-Type` | `application/cloudevents+json` |
| `X-PLM-Event-Id` | Event UUID (use for deduplication) |
| `X-PLM-Event-Type` | Topic, for example `plm.project.created.v1` |
| `X-PLM-Signature` | `t=<unix seconds>,v1=<hex HMAC-SHA256 of "<t>.<raw body>">`, keyed with `PLM_OUTBOX_SIGNING_SECRET` |

Body (JSON envelope):

| Field | Meaning |
|---|---|
| `id` | Event UUID, the same as `X-PLM-Event-Id` |
| `type` | Topic (same as `X-PLM-Event-Type`) |
| `source` | `plm` |
| `specversion` | `1.0` |
| `time` | When the event occurred |
| `subject` | Project UUID |
| `correlation_id` | Request correlation ID, when present |
| `data` | `project_id`, `aggregate_type`, `aggregate_id`, `actor` (user, organization, department), `effective_at`, `reason`, `approval_ref` and `payload` (event-specific before and after values) |

### Topics emitted today

All journal events use the prefix `plm.project.` and the schema version 1. Examples of the event types in code: `created`, `details_updated`, `status_changed`, `responsibility_changed`, `primary_department_changed`, `classification_changed`, `governance_frozen`, `governance_unfrozen`, `approval_requested`, `approval_step_recorded` (an approve that does not finish the approval), `approval_decided`, `approval_cancelled`, `approval_executed`, `member_added`, `member_removed`, `member_expired`, `member_revoked` (an external grant ended by revalidation, with the failed rule), `sharing_notice_sent` (Data Sharing accepted the notice of an ended grant), and `directory_drift_detected`, `resource_requested`, `resource_request_status_changed`, `resource_drift_detected` and `resource_drift_resolved` (RMS, see above), `closure_refused` (a close request refused by the closure checklist) and `closure_checklist_evaluated` (the checklist at the moment a close executes). The event type `owner_changed` is defined in the domain but only the unreachable transfer method emits it today.

Because the topic prefix is the same for every event, subscribers filter on the suffix of `type` as well. The specification's list (section 18.5) uses different names, for example `plm.project.owner_changed.v1`. The names above are the ones the code emits.

### Delivery semantics

- At-least-once. A consumer may receive the same event more than once and must deduplicate by `id`.
- Each event is posted to the URLs in configured order. Delivery stops at the first failing URL and the event is retried from the start. Subscribers listed before the failing one therefore receive duplicates, and subscribers listed after it receive the event only once the earlier URLs succeed.
- A non-2xx answer or a network error counts as a failure. The retry wait doubles with each attempt, from 1 second up to 1 hour.
- With no URLs configured, events are marked delivered without any request. Nothing is held back for a later subscriber.
- The signature has no tolerance window in PLM. Subscribers choose the acceptable timestamp age.

## Resource Management System (RMS)

RMS provisions resources and owns quota, capacity and allocation status. PLM only requests resources and
keeps references and a read-only projection (spec sections 10 and 18.3). Decision record: ADR-0016.

RMS is built as a separate project. It connects to PLM as a driven adapter behind this port, the same way Talaan does behind the directory port. PLM does not change shape when RMS arrives: only a new adapter and its configuration (BACKLOG RMS-4).

**Status.** The port and an in-memory mock exist (`services/api/internal/rms/application/ports.go`,
`services/api/internal/rms/adapters/mock`). There is no real adapter: RMS does not exist in the target
environment. `PLM_RMS_MODE` selects the adapter. `disabled` (the default) answers every resource endpoint
with `503 dependency_unavailable`. `mock` needs `PLM_ALLOW_MOCKS=true` and must not run in a deployed
environment.

### Port contract

| Operation | Purpose | Success | Errors |
|---|---|---|---|
| `Check(request)` | Quota and capacity for a request, before it is recorded | A decision: allowed, or refused with a reason | `dependency_unavailable` when RMS cannot be asked (the request is refused) |
| `Submit(request)` | Hand the request to RMS. The request id is the idempotency key: a repeated key returns the same operation id and creates nothing new | The RMS operation id | `validation_failed`: RMS refuses the request for good (PLM marks it `FAILED`). `dependency_unavailable` or any other error: transient, retried with the same key |
| `Operation(id)` | Status of one operation | `PENDING`, `RUNNING`, `SUCCEEDED` (with the resources allocated) or `FAILED` (with the reason) | Any error: PLM keeps waiting and retries later |
| `Resources(project)` | Resources RMS currently reports for a project | Resource list: `rms_resource_id`, `project_id`, `resource_type`, `quantity`, `region`, `status` | Any error: reconciliation records nothing |

Retries use exponential backoff (2^n seconds, capped at one hour). After ten failed submissions the
request ends `FAILED`. The worker drives `Submit` and `Operation` every worker interval. It runs
`Resources` for every project with succeeded requests or projections every 15 minutes.

### Contract not yet defined

The RMS side of the contract does not yet define owner, cost center, classification, start and end
dates, or the approval that authorized a request. PLM does not send or store these (ADR-0016, A5).

### PLM endpoints

| Method and path | Operation |
|---|---|
| `POST /v1/projects/{ref}/resource-requests` | Request resources (`202`; repeat with `Idempotency-Key`) |
| `GET /v1/projects/{ref}/resource-requests` | List requests |
| `GET /v1/projects/{ref}/resource-requests/{id}` | One request, with its operation status |
| `GET /v1/projects/{ref}/resources` | Projection of the resources RMS reports |

### Known limits

- The mock keeps its state in one process. The API and the worker do not share it, so mock mode runs
  inside one process, which is what the tests do.
- Reconciliation finds drift and records it as `rms_drift` and as a journal event. Kinds: `missing_in_rms`,
  `unknown_to_plm`, `state_mismatch` and `project_conflict` (RMS reports a resource another project owns).
  A finding needs a person to review it. The projection is never deleted or created by reconciliation, and a
  resource is never moved to another project.
- Each project is reconciled in its own transaction. If RMS fails for one project, that project keeps its
  open findings and the other projects are still checked.

## Data Sharing

Data Sharing owns sharing agreements and the grant lifecycle, and enforces expiry and revocation on its side (specification sections 3.1, 7.3 and 18.4). PLM stays authoritative for project membership. It ends an external grant that no longer satisfies the authorization rules, and it tells Data Sharing that the grant ended. Decision record: ADR-0018.

**Status.** The port and an in-memory fake exist (`services/api/internal/sharing/application/ports.go`, `services/api/internal/sharing/adapters/mock`). There is no real adapter: the Data Sharing contract is not defined in this repository (see BACKLOG SHR-2). `PLM_DATA_SHARING_MODE` selects the adapter. `disabled` (the default) sends nothing. Grants are still ended in PLM, and each notice waits in the database (`project_members.sharing_notice_pending`) until an adapter is connected. `mock` needs `PLM_ALLOW_MOCKS=true` and must not run in a deployed environment.

### Port contract

| Operation | Purpose | Success | Errors |
|---|---|---|---|
| `Revoke(revocation)` | Tell Data Sharing that an external grant ended: membership id, project id, user id, role, status (`REMOVED` or `EXPIRED`), reason, end time | Accepted | Any error: the notice stays owed and the worker sends it again. The membership id is the idempotency key. |

**Idempotency (SHR-10).** `Revoke` must treat a repeated call with the same `membership_id` as the same notice: it answers accepted and keeps one record for that membership. PLM relies on this. The notice is sent and then cleared in one transaction, so if the commit fails after Data Sharing accepted the call, the row stays owed and the next dispatch sends the same membership id again. The in-memory fake (`adapters/mock`) keeps one notice per membership id and is tested for this (`TestRevokeIsIdempotentPerMembership`). The real contract is still SHR-2.

### External grant revalidation

`sharing.Service.RevalidateProject(ctx, projectID, reason)` checks every ACTIVE external grant of a project whose validity has not ended. It is the entry point for two triggers:

- **Expiry.** When an external grant expires, the expiry job revalidates the project after its own commit, so the other external grants of that project are checked in the same run.
- **Transfer.** Project transfer (TRF-1) will call the same entry point. TRF-1 is not built, so the entry point is tested directly.

The rules run in this order. The first one that fails ends the grant: status `REMOVED`, the rule text as removal reason, a `member_revoked` journal event, and a notice owed to Data Sharing.

| Rule | Source | The grant ends when |
|---|---|---|
| Role external-allowed | SEC-13 and SEC-28; `authz.ExternalRoleWithinAllowance` | the role is no longer external-allowed, or carries a permission beyond `ExternalPermissions` |
| RESTRICTED | Security, Attribute rules (`authz.Permissions`) | the project is classified RESTRICTED |
| Subject active | Specification 4.3 | the grantee is inactive in the directory or missing from it |
| Sponsor | Specification 4.4 and 11.5 | the sponsor is missing, inactive, or not an active INTERNAL user |
| Grant ceiling | SEC-2; `authz.CanGrant` | the requester of the grant's approval no longer may grant the role on the project |

A failed dependency (directory or database) is returned as an error and ends nothing, so a directory outage does not revoke access by mistake. Each grant is checked in its own transaction, so one failure does not stop the others. A grant whose validity has already ended is left to the expiry job.

**Relationship comes from the directory (SHR-11).** Whether a grant is external is decided by the grantee's relationship in the directory at the time of the run, not by the relationship stored on the membership. So a person who became EXTERNAL in the directory is revalidated even if the row was stored as INTERNAL, and a person the directory now reports as INTERNAL is not treated as external. A grant that ends this way is recorded as `REMOVED` and owes a notice; the stored relationship column is not changed. A sponsor is read only when the grant has one, so an INTERNAL-origin row with no sponsor fails the sponsor rule without a lookup.

**Manager removed (SHR-11).** A person who loses `members.manage` ends the external grants they requested: the grant ceiling rule (SEC-2) fails for them at the next run.

**Circuit breaker (SHR-9).** Before any revocation, a run reads the directory for the grantee of every ACTIVE membership of the project. The share counts only external grants (by the directory's relationship, or the stored one when the person is missing): their grantees and their sponsors. Internal members can't be revoked here, so they don't dilute the share. If at least 2 of the counted reads are missing and their share reaches `PLM_SHARING_MISSING_THRESHOLD` (default `0.2`, a value above 0 and at most 1), the run revokes nothing, returns `ErrRevocationsHalted`, logs at error level and increments `plm_sharing_revocations_halted_total`. A directory ACL or base-DN change looks like this. The fixed floor of 2 lets a single departure in a small project be revoked normally. A directory outage during the read stops the run with the error, as for any other dependency failure.

Internal memberships are revalidated only in the sense above: an internal membership is ended only when the directory now reports its grantee as EXTERNAL.

### Notices

Every external grant that ends owes Data Sharing one notice: by expiry, by removal, or by revalidation. The worker sends owed notices every worker interval, in batches of 50 and only when an adapter is configured. Each notice is sent and cleared in one transaction, with the row locked, so a notice is never cleared unless the port accepted it. A refused notice stays owed. Delivery is journaled as `sharing_notice_sent`.

### Known limits

- The Data Sharing contract is not defined, so payload and authentication are placeholders until SHR-2 is decided.
- A grant made after the project became RESTRICTED, or with a role outside the external allowance, is still accepted at grant time. Revalidation ends it at the next run.
- Agreements and classification are not revalidated. No agreement model exists (specification 11.5 names them). see BACKLOG SHR-4
- A revalidation that fails after an expiry is not retried. The grants it did not reach wait for the next expiry or transfer. see BACKLOG SHR-5
- A refused notice is retried on every worker tick with no backoff. see BACKLOG SHR-7

## Database

PostgreSQL 17 is the tested version in CI. The application uses the `pgx` driver with a connection pool of 10 connections. Migrations need permission to create the `btree_gist` extension. See [Data model](data-model.md).

## Related

- [Context map](context-map.md)
- [Configuration](../getting-started/configuration.md)
- [Outbox backlog runbook](../operations/runbooks/outbox-backlog.md)
