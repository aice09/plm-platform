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

### Attribute mapping

| Object | Location in the directory | Attributes used | Notes |
|---|---|---|---|
| User | `ou=people` under the base DN, `inetOrgPerson` | `entryUUID` (ID), `uid` (username), `cn` and `displayName`, `mail`, `employeeType`, `departmentNumber`, `pwdAccountLockedTime` | `employeeType` must be `INTERNAL` or `RESEARCHER`; any other or missing value is treated as `EXTERNAL` (fail-safe). `departmentNumber` holds the department's entry UUID. The user is inactive when `pwdAccountLockedTime` is set. |
| Organization | `ou=organizations` under the base DN, `organization` class | `entryUUID`, `o` | Active is always reported as true because the directory has no such flag in this mapping. |
| Department | `organizationalUnit` directly under an organization | `entryUUID`, `ou` | The owning organization comes from the parent entry. Active is always reported as true. |

The base DN is configured with `PLM_TALAAN_BASE_DN`. The adapter builds `ou=people,<base>` and `ou=organizations,<base>`.

### Known limits

- The adapter's change feed (`Changes`) exists but no caller uses it. Organizational changes are detected only by the periodic reconciliation, which compares every department reference. Deleted and moved departments are therefore found within about 15 minutes.
- Department and organization active flags are always `true`. A dissolved department is detected as missing, not as inactive.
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
| Expiry | Checked by the verifier. |
| Subject | Mapped to a Talaan user ID (see [Configuration](../getting-started/configuration.md), section "Subject mapping"). |
| Platform roles | Realm roles whose names start with `plm-` are copied into the subject. Used roles: `plm-admin`, `plm-approver`, `plm-auditor`. |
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

All journal events use the prefix `plm.project.` and the schema version 1. Examples of the event types in code: `created`, `details_updated`, `status_changed`, `responsibility_changed`, `primary_department_changed`, `classification_changed`, `governance_frozen`, `governance_unfrozen`, `approval_requested`, `approval_step_recorded` (an approve that does not finish the approval), `approval_decided`, `approval_cancelled`, `approval_executed`, `member_added`, `member_removed`, `member_expired`, and `directory_drift_detected`. The event type `owner_changed` is defined in the domain but only the unreachable transfer method emits it today.

Because the topic prefix is the same for every event, subscribers filter on the suffix of `type` as well. The specification's list (section 18.5) uses different names, for example `plm.project.owner_changed.v1`. The names above are the ones the code emits.

### Delivery semantics

- At-least-once. A consumer may receive the same event more than once and must deduplicate by `id`.
- Each event is posted to the URLs in configured order. Delivery stops at the first failing URL and the event is retried from the start. Subscribers listed before the failing one therefore receive duplicates, and subscribers listed after it receive the event only once the earlier URLs succeed.
- A non-2xx answer or a network error counts as a failure. The retry wait doubles with each attempt, from 1 second up to 1 hour.
- With no URLs configured, events are marked delivered without any request. Nothing is held back for a later subscriber.
- The signature has no tolerance window in PLM. Subscribers choose the acceptable timestamp age.

## RMS and Data Sharing

No code calls RMS or Data Sharing. The chart has network policy placeholders for both (see [Helm chart](../deployment/helm.md)). The contracts in specification section 18.3 and 18.4 are not defined in the repository. see BACKLOG

## Database

PostgreSQL 17 is the tested version in CI. The application uses the `pgx` driver with a connection pool of 10 connections. Migrations need permission to create the `btree_gist` extension. See [Data model](data-model.md).

## Related

- [Context map](context-map.md)
- [Configuration](../getting-started/configuration.md)
- [Outbox backlog runbook](../operations/runbooks/outbox-backlog.md)
