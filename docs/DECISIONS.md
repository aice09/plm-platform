# Architecture Decision Records

Each record states the context, the decision, the alternatives considered and the consequences.
Status values: **Accepted**, **Superseded**, **Proposed**. New decisions are appended; accepted
records are never rewritten. A superseding record links back.

| ADR | Title | Status |
|---|---|---|
| [0001](#adr-0001-modular-monolith-with-ddd-and-hexagonal-architecture) | Modular monolith with DDD and hexagonal architecture | Accepted |
| [0002](#adr-0002-postgresql-backed-workflows-instead-of-temporal-for-now) | PostgreSQL-backed workflows instead of Temporal (for now) | Accepted |
| [0003](#adr-0003-transactional-outbox-delivered-as-signed-webhooks) | Transactional outbox delivered as signed webhooks | Accepted |
| [0004](#adr-0004-keycloak-subject-mapped-to-a-stable-talaan-identity) | Keycloak subject mapped to a stable Talaan identity | Accepted |
| [0005](#adr-0005-talaan-directory-contract-and-reconciliation-by-polling) | Talaan directory contract and reconciliation by polling | Accepted |
| [0006](#adr-0006-append-only-hash-chained-journal-with-state-snapshots) | Append-only, hash-chained journal with state snapshots | Accepted |
| [0007](#adr-0007-governed-changes-execute-in-the-approval-transaction) | Governed changes execute in the approval transaction | Accepted |
| [0008](#adr-0008-project-codes) | Project codes | Accepted |
| [0009](#adr-0009-authorization-in-application-code-behind-one-policy-type) | Authorization in application code behind one policy type | Accepted |
| [0010](#adr-0010-integrations-without-a-real-backend-are-ports-plus-test-doubles) | Integrations without a real backend are ports plus test doubles | Accepted |
| [0011](#adr-0011-first-deployment-target) | First deployment target | Accepted |
| [0012](#adr-0012-department-participation) | Department participation | Accepted |
| [0013](#adr-0013-json-wire-format) | JSON wire format | Accepted |
| [0014](#adr-0014-finance-budgets-and-cost-allocations) | Finance: budgets and cost allocations | Proposed |
| [0015](#adr-0015-approval-matrix-ordered-steps-with-quorum) | Approval matrix (ordered steps with quorum) | Accepted |
| [0016](#adr-0016-resource-requests-through-a-port-a-dispatched-request-queue-and-a-projection) | Resource requests through a port, a dispatched request queue and a projection | Accepted |
| [0017](#adr-0017-governance-catalogs-and-administrative-audit) | Governance catalogs and administrative audit | Proposed (GOV-4 taxonomy pending) |
| [0019](#adr-0019-project-lineage-governed-split-merge-and-spin-off) | Project lineage: governed split, merge and spin-off | Accepted (owner questions open, BACKLOG LIN-2 to LIN-6) |

---

## ADR-0001: Modular monolith with DDD and hexagonal architecture

**Context.** The specification (§24, §30) mandates DDD and Ports and Adapters and warns against
premature microservices. The team is small and the bounded contexts share one database.

**Decision.** One Go module (`services/api`), one binary with three commands: `plm serve` (REST API),
`plm worker` (outbox, expiry, reconciliation) and `plm migrate`. Each bounded context is a package tree
`internal/<context>/{domain,application,adapters}`. A shared kernel (`internal/kernel`) holds ids, error
codes, the event envelope and the unit-of-work port. The composition root (`internal/bootstrap`) is the only
place that knows concrete adapters. `tests/architecture_test.go` fails the build when a domain or
application package depends on adapters, transport, platform, SQL drivers, `net/http`, OIDC, Prometheus
or OpenTelemetry.

**Alternatives.** Service per context (rejected: operational cost, no ownership boundary yet). A
layered-only structure (rejected: the spec requires bounded contexts).

**Consequences.** A context can be extracted later behind its ports. Aggregates are kept small
(Project, Membership, Approval, Participation are separate aggregates) so no operation loads the whole
project graph.

## ADR-0002: PostgreSQL-backed workflows instead of Temporal (for now)

**Context.** The target cluster has no Temporal, and two of its nodes run at 91–100 % memory. The spec
(§19.4) allows a PostgreSQL state machine if it is durable, retryable, idempotent and recoverable.

**Decision.** Long-running processes (approvals now; project transfer later) are persisted state
machines in PostgreSQL. The worker advances them with `FOR UPDATE SKIP LOCKED` polling. Every step is
idempotent and recorded as a journal event. A `WorkflowEngine` port will be introduced with the transfer
workflow (BACKLOG TRF-1) so Temporal can replace the implementation without touching the domain.

**Consequences.** No new platform dependency. Workflow visibility comes from PLM's own tables and
metrics, not from a Temporal UI. Revisit when transfer execution spans more than three external systems
or needs timers longer than days (decision owner: system architect).

## ADR-0003: Transactional outbox delivered as signed webhooks

**Context.** Downstream systems (RMS, Data Sharing, MLP) need PLM events. There is no message broker,
and the spec (§18.5) says not to add Kafka just because events exist.

**Decision.** Each domain event is written to `project_events` and `outbox` in the same transaction as
the state change. The worker posts each outbox row as a CloudEvents-shaped JSON envelope to the
configured webhook URLs, with `X-PLM-Event-Id`, `X-PLM-Event-Type` and
`X-PLM-Signature: t=<unix>,v1=<hex HMAC-SHA256(secret, "<t>.<body>")>`. Failed deliveries back off
exponentially, capped at one hour. Delivery is at-least-once: consumers deduplicate by event id and must
tolerate out-of-order delivery. With no subscribers configured, rows are marked delivered (the journal
remains the source for replay).

**Consequences.** Lag and failures are observable (`plm_outbox_pending`,
`plm_outbox_oldest_pending_seconds`, `plm_outbox_delivery_failures_total`). A broker can replace the
HTTP delivery later without changing producers.

## ADR-0004: Keycloak subject mapped to a stable Talaan identity

**Context.** Keycloak `sub` is Keycloak's own identifier (spec §3.2, §18.2). The cluster's Keycloak does
not federate users from Talaan, so no Talaan UUID is in the token by default.

**Decision.** The API validates signature (JWKS), issuer, audience (`plm-api`) and expiry. It then
resolves the caller to a Talaan `entryUUID`:

1. the remembered link in `identity_links (issuer, subject) → talaan_user_id`, once it exists it is the identity;
2. otherwise a first link: the trusted claim `PLM_OIDC_TALAAN_CLAIM` if the token carries it, else a one-time
   lookup of `preferred_username` as Talaan `uid`. A directory account is linked to one login only.

Amended by SEC-14: the trusted claim no longer overrides a stored link, and a second login for a linked
directory account is refused.

Organization, department, relationship and active status always come from the directory, never from
token claims. Platform roles come from realm roles, and only the allowlist (`plm-admin`, `plm-approver`,
`plm-auditor`, `plm-security`) is honoured. Project roles never go into tokens.

**Consequences.** Step 3 trusts that usernames in the `plm` realm cannot be self-chosen. The realm must
have self-registration off and `editUsernameAllowed=false`. A renamed Keycloak user keeps their link.

## ADR-0005: Talaan directory contract and reconciliation by polling

**Context.** Talaan is authoritative for people, organizations and departments. Its HTTP search API
supports LDAP filters and `asOf`. Its change feed (`/api/v1/events`) is limited to the admin and directory
managers, which a read-only service account must not be.

**Decision.** Directory contract:

- users: `inetOrgPerson` under `ou=people,<base>`; id = `entryUUID`; `employeeType` ∈
  `INTERNAL|EXTERNAL|RESEARCHER` (missing = `EXTERNAL`, fail-safe); `departmentNumber` = the department's
  `entryUUID`; disabled = `pwdAccountLockedTime` present;
- organizations: `objectClass=organization` under `ou=organizations,<base>`;
- departments: `objectClass=organizationalUnit` directly under an organization.

PLM reads with a read-only service account and caches for 60 s. The worker reconciles every 15 minutes.
It compares every department referenced by a live project with the directory, and records
`directory_drift_detected` on affected projects when a department is missing or now belongs to another
organization. It never rewrites ownership (spec §6).

**Consequences.** Change detection has up to 15 minutes of latency and no push. When Talaan offers a
scoped read-only change feed, `Directory.Changes` switches to it (BACKLOG ORG-3).

## ADR-0006: Append-only, hash-chained journal with state snapshots

**Context.** The spec requires immutable history, tamper evidence, corrections as new events and
point-in-time reconstruction (§14). Full event sourcing of every table is not required.

**Decision.**

- Current-state tables serve queries.
- `project_events` is append-only: update, delete and truncate are refused by triggers.
- Each row carries `prev_hash` and `hash = sha256(prev_hash | event fields)`, computed by a trigger under a
  per-project advisory lock. `GET /v1/projects/{ref}/integrity` recomputes the chain.
- Project-aggregate events store a `snapshot` of the project after the change. `history/at` returns the
  latest snapshot at or before the instant.
- Memberships and participations are effective-dated rows queried "as of".
- Projects, origins, memberships, participations and approvals are never deleted, which triggers enforce.
- Provenance (`project_origins`) is immutable, except that the first approval date is filled in once.

**Consequences.** The hash chain detects edits by anyone who bypasses the triggers but has no
external anchor. A DBA who can rewrite the whole chain is not detected (BACKLOG AUD-2: periodic anchoring
of chain heads outside the database).

## ADR-0007: Governed changes execute in the approval transaction

**Context.** Approvals must be separated from requesters (§20.15). A change must never be applied
without its approval, and an approval must never be "used" twice.

**Decision.** Governed changes are opened as an `Approval` (kind, payload, reason), and the request is
validated against a copy of the aggregate first. An eligible approver's decision applies the change and
marks the approval `EXECUTED` in the same transaction. If the change can no longer be applied, nothing is
recorded and the approver sees why. Separation of duties: the requester and the project initiator can
never decide, which a database `CHECK` also enforces for the requester. One step per kind with a required
platform role (`plm-approver`). Multi-step approval matrices (§11.6) are BACKLOG GOV-2.

**Consequences.** No "approval reference" strings travel through clients. The approval id is the
reference recorded on the resulting events.

## ADR-0008: Project codes

**Decision.** PLM is the numbering authority. Format `PREFIX-YYYY-NNNN`, where the prefix is
configurable (`PLM_PROJECT_CODE_PREFIX`, default `PRJ`). Client-supplied codes may not use that prefix, so an imported code can never collide with an allocated one. Numbers come from a counter row per prefix and
year inside the creation transaction. Codes are unique, immutable (trigger) and never reused, because
projects are never deleted. A client may supply a code that matches the format, for example when
importing from a source system.

## ADR-0009: Authorization in application code behind one policy type

**Decision.** `internal/authz.Authorizer` combines RBAC and ABAC. RBAC is the configurable roles in
`project_roles` (key → permissions; system roles seeded). ABAC covers active subject, relationship,
effective membership dates, classification (external subjects never see `RESTRICTED`) and project state
(terminal projects are read-only). Direct responsibilities (sponsor, manager, technical lead) carry the
matching role. Department membership grants nothing. A project the caller cannot read answers
`404`, not `403`, so its existence is not revealed. OPA can replace the implementation later without
changing callers (§19.5).

## ADR-0010: Integrations without a real backend are ports plus test doubles

**Context.** RMS and Data Sharing do not exist in the target environment.

**Decision.** Each gets a port in the inner layer and, when its phase starts, a contract-faithful mock
adapter for tests and local development. The server refuses mock adapters unless
`PLM_ALLOW_MOCKS=true`, and the Helm chart defaults to real adapters with `allowMocks: false`. No
configuration exists for a capability before its code does.

## ADR-0011: First deployment target

**Context.** The owner's existing cluster has no staging environment.

**Decision (owner, 2026-12-04).**

- Deploy to the existing cluster in a dedicated non-production namespace `plm`, with its own
  single-instance CloudNativePG cluster and Argo CD applications, synced selectively.
- The first deployment is cluster/LAN-only; public exposure is a later, separate decision.
- Identity uses a new Keycloak realm `plm` with clients `plm-web` and `plm-api`.
- A read-only Talaan service account is created, and organization and department entries are seeded for
  testing.
- Object storage for database backups needs a further approval.

## ADR-0012: Department participation

**Context.** Spec §5 lets departments other than the primary one take part in a project. Joining a
department of another organization crosses an organization boundary.

**Decision.** Participation is its own aggregate with effective dates (`valid_from`, `valid_until`) and
an exclusion constraint against overlapping periods.

- The primary department cannot also participate.
- A department of the owning organization joins directly (`201`).
- A department of another organization needs an approval of kind `participation.cross_org` (`202`).
  Such requests are independent per department, so several may be pending (migration 0003). The approved
  join is validated again when it executes: the department must still be active, in the same organization,
  with no overlap.
- Leaving needs a reason, takes effect now and is never backdated. It sets `valid_until`; nothing is deleted
  and ownership is unchanged.
- Reads need `project.read`; writes need `departments.manage` (owner, manager). A frozen project
  refuses join and leave (`423`).
- The approver is recorded as the actor of an approved join; the requester stays on the approval.

**Consequences.** A primary-department change refuses a department that participates now or in a later period (`409`, BACKLOG DEP-2, tested). The check runs both when the change is requested and when its approval executes.

## ADR-0013: JSON wire format

**Decision.** Every JSON key on the API, in webhooks and in stored snapshots is `snake_case` and set by
explicit struct tags; Go field names never reach the wire. Journal events use `id`, `type`,
`occurred_at`, … and omit empty optional strings. Set before the first release, so no client is broken.
`services/api/tests/openapi_test.go` fails when the OpenAPI schemas and the Go tags drift.

## ADR-0014: Finance: budgets and cost allocations

**Status: Proposed.** The spec (§8, §9, Phase 5) does not decide the points below. Each one is an
assumption, chosen as the most conservative option. The owner can change any of them; a change
supersedes the matching bullet with a new record.

**Context.** FIN-1 and FIN-2 need budgets with versions, governed changes and effective-dated cost
allocations. Spec §9 says budgets are financial limits, not quotas, and that old values are never
rewritten.

**Decision.** `internal/finance` is its own bounded context. Budgets and allocation plans are
append-only in the database. Changes are governed by the `finance.budget_change` and
`finance.cost_allocation` approval kinds, which execute in the approval transaction (ADR-0007).

- Assumption: money is an integer count of minor units with an ISO 4217 code. Only the code's shape
  (`^[A-Z]{3}$`) is checked. The code is not checked against the ISO list, and the minor-unit exponent is
  not checked.
- Assumption: one budget per project. Its currency is fixed, and the database refuses to change the currency or the
  project of an existing budget. No exchange rates.
- Assumption: the original budget is approved through the same path as a revision. A change with
  `base_version` 0 creates version 1 when the project has no budget. A stale `base_version` is refused,
  both when requested and when executed. A revision must change the amount. Amounts must be positive.
- Assumption: every budget change carries an impact assessment, which is free text written by the requester
  (max 2000 characters). The approval payload also records the previous amount and the delta, computed when the
  request is made. The platform does not assess the impact on other budgets or resources.
- Assumption: at most one pending budget change and one pending cost allocation change per project. This
  follows the existing governance rule (`approvals_one_pending`); no migration exemption was added.
- Assumption: allocations are percentages only, in basis points (1 to 10000). Every plan's lines total
  exactly 10000, checked by the domain and by deferred database triggers on the plan and on each line. Allocation
  by amount is not supported.
- Assumption: a plan has at most 50 lines (1 to 50). The 50-line cap is a conservative guess, not a spec number.
  The domain refuses more, and a deferred database trigger refuses more too. The owner can raise it.
- Assumption: a plan replaces the previous plan in full from its approval time. It is never backdated, and
  the previous plan is closed at that instant.
- Assumption: each line records the organization and department that were current when the plan was
  approved, and the department must be active then. Attribution is never recomputed after a primary
  department transfer.
- Assumption: cost centers are opaque references of up to 64 characters. No source system exists to
  validate them.
- Assumption: finance requests use the existing `finance.request` permission (owner and manager); reads
  use `finance.read`. No new roles are added. The approval decision keeps the platform approver role until
  GOV-2 adds approval matrices.
- Assumption: frozen or non-editable projects refuse requests (423 or 409) and refuse execution, which then
  leaves the approval pending.
- Assumption: approval payloads store integers as decimal strings, so no money passes through floats.
- Assumption: API responses carry `amount_minor` as a JSON number. That is exact in JavaScript up to 2^53 − 1 minor
  units (about 90 trillion in a two-decimal currency); larger budgets would need it as a string.
- Assumption: RMS quota is not modelled here. Budget is never used as a quota.
- Not decided: actuals, commitments, forecasts and remaining budget (FIN-3). No port or adapter exists.

**Alternatives considered.** Direct writes to the budget by the project owner (rejected: spec §9 requires a
formal change with approval). Amount-based allocations stored alongside percentages (deferred until the
owner decides how the two combine).

**Consequences.** Adding a kind to the governance `Kinds` list also requires the OpenAPI `ApprovalKind`
enum to list it (`TestOpenAPIEnumsMatchCode`). Schema changes for finance are forward-only in one
migration file.
## ADR-0015: Approval matrix (ordered steps with quorum)

**Context.** Spec §11.6 names who must decide each change, sometimes more than one party in turn. Until now every
kind had one step decided by `plm-approver` (BACKLOG GOV-2). The owner has not yet confirmed the §11.6 decision-makers.

**Decision.** A policy is an ordered list of 1 to 5 steps per approval kind. Each step has a platform role and a
quorum of 1 to 10 distinct approvers.

- The policy is stored in `approval_policies`. A kind without a row uses the default: one step, `plm-approver`,
  quorum 1. That default is the behaviour before this ADR, so current approvals are unchanged.
- An approval copies its steps when it opens (`approvals.steps`) and keeps them. A later policy change never moves an
  open approval to other steps.
- An approve records a decision (`approval_decisions`, one per person per approval). When the quorum of the
  current step is met, the next step opens and `required_role` becomes its role. The change executes, and the
  approval becomes `EXECUTED`, only when the last step is met, in the same transaction as the last decision.
- Separation of duties applies at every step: the requester and the project initiator never decide, and a person
  who has already decided this approval cannot decide it again, even for another step. The database key on
  `(approval_id, decided_by)` backs this rule.
- A rejection at any step ends the approval and applies the reject effect.
- The queue (`GET /v1/approvals`) shows a holder of a non-approver platform role the approvals whose current step
  needs that role. `GET /v1/approvals/{id}` allows the current step's role.
- Administrators read and replace policies through `/v1/admin/approval-policies`. A policy change is audited.
- A step role must be in the code allowlist `DecisionRoles` (`plm-approver`, `plm-security`). `plm-auditor` (read-only)
  and `plm-admin` (policy administration) are not in it, so neither can gain decision rights through a policy (T-26).
  The platform cannot check that a decision role has holders, because platform roles come from Keycloak. Operators
  check holders before saving a policy.

**Consequences.** Steps use platform roles, not project roles or scopes. The §11.6 rows are not seeded, because
they name business decision-makers that the owner has not confirmed. Approvals opened before migration 0005 have one
step and no recorded decisions. Their decided status is unchanged.

A step whose role nobody holds, or whose quorum is above the number of active holders, leaves its approvals
`PENDING` with no decider. Changing the policy does not move those approvals: they keep the steps they copied. The
requester cancels and resubmits (see the approval-stuck runbook). The platform does not detect this state.

Policy changes of one kind are serialized by a transaction-scoped advisory lock, so each `admin_audit` row's before
state is the previous change's after state. `TestConcurrentPolicyChangesAuditTheirPredecessor` fails without the lock.

Policy changes are not published to the outbox (see ADR-0017).

## ADR-0017: Governance catalogs and administrative audit

**Context.** Roles, classifications and project types are fixed in code or in SQL CHECK constraints. Spec §11.6 and
§20 (role escalation, classification changes) need them to be administered and reviewed. The owner's classification
taxonomy (GOV-4) has not been provided.

**Decision.**

- Project roles (`project_roles`) can be created, changed and deleted by administrators. System roles are the
  platform's fixed definitions: they cannot be changed or deleted. A permission must be one of the authz
  permissions. A role that a membership holds cannot be deleted (conflict). The role cache is dropped after each
  committed change, so the next read sees it.
- Classifications (`classifications`) replace the CHECK list on `projects.classification` (a foreign key now).
  The four seeded values are system values: they keep their key, and cannot be deactivated. `RESTRICTED` drives
  access control. The domain only checks the shape of a key. The application checks that the key is an active
  catalog entry on create, on reclassification and at approval execution.
- Project types (`project_types`) are checked on create and details update, normalized to upper case. `GENERAL` is
  a system value. Project types already in the data that match the key format are seeded, so no current project
  refers to an unknown type. Other types are refused on the next write that sets a type (422).
- Every administrative change writes one row to `admin_audit` in the same transaction: actor, action, target,
  reason, before and after state. The table is append-only.
- All administration needs the `plm-admin` role (`authz.CanAdminister`).
- An external-allowed role may carry only `project.read` and `resources.read` (`authz.ExternalPermissions`). Any other
  permission returns `422`, so an external collaborator's role cannot manage members or request governance (T-28).

**Assumption (GOV-4 pending).** The owner has not confirmed the classification taxonomy. The seed is the existing
four values and nothing else, so no business classification is invented. Administrators add values through the API.
Until the owner confirms, the names and their order are provisional. When the owner confirms, add the agreed values
and deactivate the ones that are not wanted. Do not rename `RESTRICTED`, which the access rules depend on.

**Decision on the outbox.** Administrative changes are not emitted to the outbox now. The `admin_audit` row, written in
the same transaction as the change, is the audit record. A `plm.admin.<action>.v1` topic is added only when a consumer
needs it. The outbox cannot carry these events without a project (`outbox.event_id` references `project_events`).
Hash-chaining `admin_audit` is part of AUD-2.

**Consequences.** Catalog changes are not project events, so they are not in the journal and are not published.
Role changes take effect in this instance at once and in other instances within the 30-second catalog cache TTL.

**Known gap: dual control for policy changes (SEC-12).** A single `plm-admin` can change a policy and no second
person approves it. `admin_audit` is append-only but not hash-chained or anchored outside the
database (T-41), so a privileged database user could alter it. The compensating controls are: `plm-admin` is held by the owner only, and every change
is recorded in `admin_audit` with actor, reason and before and after state. Dual control, a hash chain and its anchoring belong
to AUD-2 (anchor chain heads outside the database). Until then this gap stays open.

**Recommendation.** Hold `plm-admin` and `plm-approver` with different people. The platform does not enforce this. It
only forbids `plm-admin` as a step role, so one person holding both can edit a policy and then decide approvals.

## ADR-0016: Resource requests through a port, a dispatched request queue and a projection

**Context.** Specification sections 10 and 18.3 require project resource requests that RMS validates,
provisions and reports asynchronously, with PLM holding only references and projections. RMS does not
exist in the target environment, so ADR-0010 applies. The transactional outbox (ADR-0003) cannot hold
RMS commands: its rows reference journal events, and its publisher marks rows delivered when no webhook
subscriber is configured.

**Decision.**

- **Port.** `internal/rms/application.Port` has four operations: `Check` (quota and capacity), `Submit`,
  `Operation` (status poll) and `Resources` (what RMS reports for a project). Its contract is written in
  [integrations.md](architecture/integrations.md#resource-management-system-rms). The only adapter is
  `internal/rms/adapters/mock`. `PLM_RMS_MODE` is `disabled` by default, and `mock` needs `PLM_ALLOW_MOCKS`.
  While disabled, every resource endpoint answers `503` with `dependency_unavailable`.
- **Request, then dispatch.** The create transaction writes the request row and its
  `resource_requested` journal event, which also goes to the outbox for webhook subscribers. The worker
  then submits it to RMS. The dispatch columns on the request row (`attempts`, `next_attempt_at`,
  `last_error`) play the outbox's role. Rows are claimed with `FOR UPDATE SKIP LOCKED`, and backoff is the
  outbox's (2^n seconds, capped at one hour). Business time comes from the injected clock.
- **Idempotency.** The request id is the idempotency key sent to RMS on every submission. Retries after
  a transient error reuse it, so RMS returns the same operation. The `Idempotency-Key` header replays a
  repeated POST as for every other route.
- **Status.** `PENDING` (recorded, not accepted by RMS), `RUNNING` (accepted, polled), `SUCCEEDED` (RMS
  confirmed) and `FAILED`. Only an RMS-reported failure, a permanent refusal (`validation_failed` from
  `Submit`) or ten failed submissions end a request as `FAILED`. A transient error never does.
- **Projection.** A resource row is created only from a `SUCCEEDED` operation. The read model is
  `rms_resources`.
- **Reconciliation.** The worker compares every project with succeeded requests or projections against
  RMS every 15 minutes. Each divergence is recorded in `rms_drift`: `missing_in_rms`, `unknown_to_plm` or
  `state_mismatch`. A new finding writes one journal event. A mismatched projection takes the RMS
  values, because RMS is authoritative. Missing and unknown resources are only recorded. Reconciliation
  never creates or deletes projections. Each project is checked in its own transaction, with its
  projections read inside it. If RMS fails for one project, that project is skipped, keeps its open
  findings, and the pass continues.
- **Transactions.** Dispatch gives each request its own transaction. A request is claimed with
  `FOR UPDATE SKIP LOCKED`, advanced and saved, or rolled back alone. One failing row therefore cannot
  stall the batch, and the failure is returned after the batch.
- **Ownership.** A resource already owned by another project is never moved. It is recorded as a
  `project_conflict` finding.
- **Stuck operations.** Polling never gives up, so a RUNNING request accepted more than 24 hours ago is
  exported as the gauge `plm_rms_requests_running_stale` for alerting.
- **Permissions.** Existing permissions only: `resources.request` to create, `resources.read` to read.
  `internal/authz` is unchanged.

**Alternatives.**

- *Reuse the webhook outbox as the command queue.* Rejected: its rows reference journal events, its
  `delivered_at` semantics assume webhook delivery, and it would couple the publisher to RMS.
- *Synchronous provisioning.* Rejected: the specification requires asynchronous operations with status.
- *A Temporal-style workflow engine.* Rejected for now (ADR-0002): one submit-and-poll step does not
  justify it.
- *A governance approval kind for resource requests.* Deferred (see Assumption A3).

**Consequences.** Creation depends on RMS answering the check, so an RMS outage refuses new requests
(`503`) and never records one it cannot place. The mock keeps state in one process, so it only runs
inside one process (the tests). Drift needs review; reconciliation resolves a finding only when the
divergence disappears.

**Assumptions.** Where the specification is silent, the conservative option was chosen.

- **A1.** Only an `ACTIVE` project that is not governance-frozen can request resources. `ON_HOLD`,
  `SUSPENDED` and other states are refused with `invalid_transition` (`409`).
- **A2.** The requester needs `resources.request` on the project. The seeded roles with it are owner,
  manager and technical lead. A sponsor and a project with no role cannot.
- **A3.** There is no PLM approval step for resource requests. Specification section 10 shows one, but
  no approval kind exists for it, and `internal/governance` is owned by another change. RMS policy and
  quota are the gate for now. Adding the approval is a follow-up that needs an owner decision.
- **A4.** Quota and capacity belong to RMS. PLM holds no quota figures. `Check` runs before a request is
  recorded, `Submit` checks again, and a refusal records nothing. Quantities are units and never money,
  so finance (`internal/finance`) is not touched.
- **A5.** The request carries `resource_type`, `quantity`, `region` and `purpose`. The owner, cost
  center, classification, start and end dates from section 10 are not sent or stored until the RMS
  contract defines them.
- **A6.** Ten submission attempts, a backoff of 2^n seconds capped at one hour, and a 30-second poll
  interval. These mirror the outbox, except for the attempt limit, which the outbox does not have.
- **A7.** RMS being unable to answer a check gives `503`. A refusal by RMS gives `422`.
- **A8.** Reconciliation takes RMS values for a mismatched projection, and only records missing and
  unknown resources (see Decision).
- **A9.** The mock progresses each operation by one step per poll: `PENDING`, then `RUNNING`, then a
  final state. It is not a model of RMS timing.

## ADR-0018: Data Sharing port and revalidation of external grants

**Context.** Specification 18.4 says Data Sharing owns sharing agreements and grant lifecycle, and must
enforce expiry and revocation. Specification 7.3 says PLM records membership validity and emits events. The
transfer rule in 18.4 requires revalidating external users. The Data Sharing contract is not defined in
the repository, and no Data Sharing system exists in the target environment, so ADR-0010 applies. The
external grants PLM revalidates are the external `project_members` rows (specification 4.4).

**Decision.**

- **Port.** `internal/sharing/application.Port` has one operation, `Revoke`, which tells Data Sharing that an
  external grant ended. The membership id is the idempotency key. Adapters: `internal/sharing/adapters/mock`
  (a fake). `PLM_DATA_SHARING_MODE` is `disabled` by default, and `mock` needs `PLM_ALLOW_MOCKS`. The
  contract is in [integrations.md](architecture/integrations.md#data-sharing).
- **Revalidation in PLM.** `RevalidateProject` checks each ACTIVE external grant against five rules, in
  order: role external-allowed and within `ExternalPermissions` (SEC-13, SEC-28), not RESTRICTED, grantee
  active, sponsor an active internal user (specification 4.4 and 11.5), and the requester still allowed to
  grant the role (SEC-2). The first failing rule ends the grant: status `REMOVED`, the rule as the removal
  reason, and a `member_revoked` journal event. The pure rule table is in `internal/sharing/domain`.
- **Entry points.** The expiry job revalidates a project after its expiry commits. Transfer (TRF-1) will call
  the same `RevalidateProject`. Expiry, removal and revalidation all owe a notice.
- **Owed notices.** `project_members.sharing_notice_pending` (migration 0009) is set in the same transaction
  as the end of an external grant. The worker sends the owed notices through the port and clears the flag in
  the same transaction, with the row locked. A refused notice stays owed. Delivery is journaled as
  `sharing_notice_sent`. With no adapter configured, notices wait in the database and nothing is lost.
- **Failure rule.** A dependency that cannot answer (directory, database) is an error, not a failed rule. No
  grant is ended because a dependency was down.

**Alternatives.**

- *Only publish events and let Data Sharing subscribe.* Already true for the journal and the outbox. Rejected
  as the only channel, because the owed notice is a durable, acknowledged handoff that the outbox does not
  give (ADR-0016 explains why the outbox cannot hold commands).
- *Call the port inside the expiry transaction.* Rejected: a slow or down Data Sharing would hold back expiry
  and the grant's end.
- *Make a notice fail the expiry or the revocation.* Rejected: PLM's own revocation is authoritative, and an
  outage must not keep access open.

**Consequences.** PLM ends access by its own rules even when Data Sharing is absent. Data Sharing enforces
its side only once an adapter exists and receives the notices. Revalidation runs inside the expiry job, so a
long directory outage delays revalidation of the other grants until the next expiry or transfer (SHR-5).

**Assumptions.** Where the specification is silent, the safer option was chosen. Each one is an owner
question in the backlog.

- **A1.** An external grant whose requester has left the directory is ended (SHR-6).
- **A2.** An inactive sponsor ends the grant (specification 4.4 and 11.5; SHR-6).
- **A3.** Revalidation only ends grants. It never extends one, and a grant that is ended is not reinstated (SHR-6).
- **A4.** The expiry job revalidates the other external grants of the project. The grant that expired is
  itself ended by its expiry, and its notice is owed from that moment.
- **A5.** Grants are not refused at grant time for RESTRICTED or for a role outside the allowance. Revalidation
  ends them later, so those grants can exist for a while (SHR-3).
- **A6.** Agreements and classification are not revalidated; PLM stores no agreement reference (SHR-4).
- **A7.** The notice payload and the Data Sharing authentication are placeholders until the contract is agreed
  (SHR-2).

## ADR-0019: Project lineage: governed split, merge and spin-off

**Context.** Spec section 12 requires split, merge and spin-off relationships. A split creates new project records and
marks the original `SPLIT` or another appropriate state. A merge links predecessors to a survivor. Predecessor identity
and history are never erased. The spec does not say which members, budgets, resources or grants move, nor whether the
closure checklist (section 13) applies. The lifecycle already has the `SPLIT` and `MERGED` states, marked only by the
lineage workflow (`docs/product/lifecycle.md`).

**Decision.**

- Three approval kinds, `project.split`, `project.merge` and `project.spin_off`, use the GOV-2 policy like every other
  kind. The change request is made on the anchor project: the source for a split or spin-off, the survivor for a merge.
  Its payload names the other projects in `child_ids` (split, spin-off) or `predecessor_ids` (merge). The approval
  records every involved project in `project_ids`.
- The children of a split or spin-off must already exist as new projects (DRAFT, no lineage). Normal initiation creates
  them, so each keeps its own provenance. The approval execution never creates projects.
- Outcome of an approved change: a split marks the source `SPLIT`; a merge marks each predecessor `MERGED`; the survivor
  stays live. A spin-off leaves its parent live, because the spec gives the parent no state.
- Links are stored in `project_lineage` (append-only, migration 0010). Each link has a relation (`SPLIT_FROM`,
  `MERGED_INTO`, `SPUN_OFF_FROM`), an ancestor (source, predecessor or parent) and a descendant (child or survivor).
  Every involved project journals `lineage_recorded` with the links that touch it.
- The request validates the rules and writes nothing except the approval. The approval execution checks the rules
  again, in the decision's transaction.
- Lock order (LIN-9). Every path locks in one global order: project rows first, in ascending id order, then advisory
  locks, in ascending id order. A lineage request (`requestLineage`) locks the anchor and every involved row in id
  order inside its unit of work, then `governance.Open` takes a transaction-scoped advisory lock per involved project
  before its pending checks. A decision (`Decide`) reads, and so row-locks, the involved projects in id order and takes
  no advisory lock: overlapping changes are still refused by `Open`'s pending checks, and a decision in flight keeps its
  approval `PENDING` until it commits. Single-project callers of `Open` lock their own row first, as before. Two
  overlapping changes that share a project serialize: one opens, the other is refused with `409`. Tests: overlapping
  requests, the row/advisory inversion of review (`TestLineageRowAndAdvisoryLocksDoNotInvert`, which deadlocked before
  the fix), and row-order tests for the request and the decision. Reverting either sort, or adding the old advisory
  lock to `Decide`, is caught by mutation check.
- Lock order between approvals and projects (LIN-11). The order is: project rows (ascending id), then the approval row,
  then advisory locks. Every route that touches an approval follows it:
  - Decision routes (`POST /v1/approvals/{id}/decision`, `/cancel`, and `POST /v1/projects/{ref}/approve|reject`) read
    the approval without locks to learn its projects, lock those project rows in id order, then lock the approval and
    check that its project set did not change (else `409`). The keyed pre-reads of the handlers take no locks
    (`kernel.OutsideUnitOfWork`).
  - Project transitions and reviews lock the project row (`load`), then cancel the pending approval
    (`CancelPending`): the same order, so they never wait on a decision that waits on them.
  - A residual deadlock (`40P01`) or serialization failure (`40001`) rolls the request back and answers `503` with
    `retry_later` and `Retry-After: 1`. A keyed request frees its key, so a retry with the same key runs again.
  Tests: `tests/lin11_lock_order_test.go` (one NOWAIT probe per decision route, and the keyed 503 retry);
  `tests/keyed_decision_locks_test.go`; `internal/platform/database/contention_test.go`.
- Rules: each source, survivor and predecessor is ACTIVE, ON_HOLD or SUSPENDED. Each child is a new DRAFT project with
  no lineage. A merge may not make a project its own ancestor. A change involves at most 20 projects. The requester needs
  `governance.request` and read access on every involved project. The decider needs the step's role, must not be the
  requester, and must not be the initiator of any involved project (SoD). No involved project may have another pending
  approval, and no lineage change may start while another one involves the same project.
- Closure facts (LIN-3). A split or merge refuses to end a project (the split source, the merge predecessors) while it
  has blocking closure facts: external grants not ended, open or allocated RMS resources, or other pending approvals
  (not counting this one). The refusal is `409`, the request is refused, and the approval stays `PENDING` if the check
  fails at execution. A spin-off leaves its parent live and is not refused for these facts. The full closure checklist
  (spec 13.1) is still an owner question. Members, budgets, resources and grants are not moved (LIN-2 to LIN-5).
- `GET /v1/projects/{ref}/lineage?depth=` walks ancestors and descendants breadth-first, with a default depth of 3 and a
  maximum of 10. Each direction has its own visited set. Projects the caller cannot read are left out with their links.

**Alternatives.** Creating children inside the execution: rejected. The decider would be the initiator of record, or the
requester would be recorded without creating the project, and the children would skip the normal initiation rules. A
separate lineage bounded context with its own executor: deferred. The change is a project-aggregate concern and the
executor routing by prefix already reaches the project service; revisit when lineage grows. Links as columns on the
project row: rejected. A merge has many predecessors, and the links must be append-only.

**Consequences.** Until the owner answers LIN-2 to LIN-5, a spin-off parent with active external grants or open resource
requests stays live with those still attached. A split or merge is refused while its ending projects carry blocking
closure facts (LIN-3). Lineage approvals are visible only to a reader of every involved project, and the refusal for
another change on an involved project names neither the approval nor a hidden project id (LIN-6, closed). Locks follow the
global order of the lock-order bullet above (rows in id order, then advisory locks in id order), and the tests cover
it (LIN-9). The children of a split are not activated by the split: each goes through its own approval.

**Behaviour change outside lineage.** While a lineage change involving a project is pending, `governance.Open` refuses
every other approval kind on that project with `409` (for example `membership.external_access`,
`participation.cross_org`, finance change requests, and the `project.approval` that `submit` opens). This is deliberate:
a split or merge ends the source's life, so another change on it could not be applied after the decision. The
membership and participation code is unchanged, but its flows see this refusal.

## ADR-0020: Organization owners

**Status.** Proposed, 2026-12-05. Adopted under the owner's delegated authority; the owner may change it.

**Context.** SEC-9 needs the receiving organization's owner to decide cross-organization participation and transfer
(threat T-30). SEC-5 needs the current and the receiving owners to decide a transfer. The approval matrix (spec 11.6) lists
"Organization ownership transfer: current owner and receiving owner". Talaan (the directory) has no owner attribute for
an organization, and PLM stores none today. A `participation.cross_org` approval is decided by any holder of the policy
step's role, whatever their organization.

**Decision.**

- PLM stores organization owners in its own table `organization_owners` (migration 0011): the Talaan organization ID,
  the owner's Talaan user ID, who set it, when, and the reason. An organization has at most one owner. Removing an owner
  is a recorded change, not a deletion of history: every set and clear writes an `admin_audit` row
  (`org_owner.set`, `org_owner.clear`) with before and after state.
- Only `plm-admin` sets or clears an owner, through `PUT` and `DELETE /v1/admin/organizations/{org_id}/owner`, guarded by
  `authz.CanAdminister`, with a required reason. `GET /v1/admin/organizations/{org_id}/owner` reads it. No new audit
  path: `DB.Audit` in the same transaction.
- The owner must be an active directory account in that organization when set. When checked, an owner whose account is
  inactive, who has left the organization, or whose organization is dissolved (ORG-2) counts as **no owner**.
- **No owner means refuse.** A check that needs an organization's owner refuses with `403` when there is none. Nothing
  falls back to `plm-admin`.
- **Staged rollout.** The first change ships the table, the admin endpoints and the audit, and enforces nothing.
  Migration 0011 creates no owners. SEC-9 enforcement ships in a later release, after owners are recorded on n1. Its
  release notes say so, because without owners every cross-organization join is refused.
- SEC-9, when it ships: the decider of a `participation.cross_org` approval must also be the receiving organization's
  owner. The check runs at decision time, so approvals already pending when SEC-9 deploys are checked too: a pending
  approval whose decider is not the owner is refused, and the owner decides it instead.
- SoD with the owner. A decider may not be the requester or the project's initiator. If the receiving organization's
  owner is either, the approval could never be decided, so the request is refused at request time with `409`. The
  check runs again at decision time, because the owner can change while the approval is pending.
- Lock order. Owner rows are read without `FOR UPDATE` and take no place in the LIN-9/LIN-11 order. A change of owner
  that races a decision is resolved by the decision's read: the decision sees the owner as committed when it reads.
  The admin write locks only the owner row.

**Sequence.** Owner model (this ADR) → SEC-9 → TRF-1 → SEC-4 and SEC-5. TRF-2 stays blocked on SEC-7, SEC-8 and SEC-10.

**Alternatives.** An owner attribute in Talaan: rejected for now, because PLM would need a Talaan change and a release
before any enforcement, and ORG-3 (change feed) is not done. An owner Keycloak role per organization: rejected; roles
would be per organization and the API reads only realm roles from the token. Falling back to `plm-admin` when there is
no owner: rejected; it would let the sole administrator decide every cross-organization change.

**Consequences.** The sole `plm-admin` can make themselves the owner of every organization. This residual risk is
accepted, with the same compensating control as ADR-0017: `plm-admin` is held by the owner only, and every owner change
is in `admin_audit`. An owner cannot step down without an administrator; that is accepted until a request flow exists.

## ADR-0021: Directory sources: LDAP sync or a PLM-managed directory

**Status.** Accepted, 2026-12-05, under the owner's delegation.

**Context.** The owner wants to configure the directory from PLM itself: connect an LDAP directory and sync it, or run
without LDAP. Today the directory is fixed at deploy time (`PLM_TALAAN_*` variables) and read through on every lookup
from Talaan's HTTP search API (ADR-0005). Organization owners (ADR-0020), identity links, SEC-9 and drift references
(ORG-2) all hold directory IDs, so whatever changes must keep those IDs stable.

**Decision.**

- **One read model.** PLM always reads organizations, departments and users from its own tables (`directory_*`,
  a new migration). The `organization.Directory` port gets a Postgres adapter over these tables, and that adapter is the
  only one the server uses. Switching source never swaps the read path, so no reference is orphaned.
- **Two sources, chosen by an administrator through the API.**
  - `ldap`: a sync job copies entries from an LDAP directory into the tables. The mapping is ADR-0005's (entryUUID as ID,
    `employeeType`, `departmentNumber`, locked accounts are inactive), so Talaan works unchanged and IDs equal today's.
  - `local`: administrators create and edit organizations, departments and users through the API. IDs are generated
    UUIDs.
  - In `ldap` mode, local edits are refused with `409`, so they never fight the sync. Switching from `ldap` to `local`
    keeps every row and its ID; switching back runs a sync that matches rows by ID.
- **Sync never deletes.** An entry missing from LDAP is marked inactive; ORG-2 reconciliation raises the drift. A sync
  run is recorded (start, end, counts, error) and can be started by an administrator or by the worker on a schedule.
- **Connection and secrets.**
  - `ldaps://` only, with a configured CA bundle (PEM). The egress NetworkPolicy must allow the LDAP host (infra).
  - The bind password is write-only: no response returns it. It is stored encrypted with AES-256-GCM under a key from
    a Kubernetes Secret (`PLM_SECRETS_KEY`, 32 bytes, base64), not derived from the database password.
  - Every change of the source is audited in `admin_audit` with a **redacted** view: the password is replaced by
    `"set"` or `"unchanged"`. A test proves no audit row contains the password.
- **Endpoints** (all `plm-admin`, reasons required on changes): `GET`/`PUT /v1/admin/directory/source`,
  `POST /v1/admin/directory/sync`, `GET /v1/admin/directory/sync-runs`, and in `local` mode `POST`/`PUT` for
  `/v1/admin/directory/organizations`, `.../departments` and `.../users` (deactivation instead of deletion).
- **Migration on n1.** The first deploy seeds the source from the current `PLM_TALAAN_*` settings and runs one sync
  before the new adapter serves reads, so n1 keeps working. The HTTP Talaan adapter stays as the sync client until the
  LDAP client is proven against Talaan's LDAPS; then it is removed.
- **Sign-in stays in Keycloak.** In `local` mode each directory user still needs a Keycloak user with the same username;
  identity linking (ADR-0009) is unchanged. Managing Keycloak users from PLM is out of scope.
- **Cutover gate.** Until the first sync succeeds, the server keeps reading through the configured HTTP Talaan adapter;
  the tables serve reads only once a successful run is recorded. An empty table never answers `404` for a known user.
  Rollback: redeploy the previous release; the new tables are additive and unused by it.
- **Where sync runs.** Only the worker talks to LDAP. `POST /v1/admin/directory/sync` enqueues a run; the API pod gets
  no LDAP egress. On n1 the worker uses the in-cluster Talaan service on port 636, not the load-balancer address; the
  Talaan ingress NetworkPolicy must admit the PLM worker (Talaan team).
- **Freshness.** The sync interval is at most 15 minutes. The worker exports the time of the last successful run, and an
  alert fires when it is older than three intervals. Threat model: a stale directory keeps a deactivated user's access
  for up to that window (T-56).
- **Secret key.** `PLM_SECRETS_KEY` carries a key ID; ciphertext stores the ID, and a second (previous) key may be
  configured for rotation, with re-encryption on the next source update. Database dumps hold only ciphertext, so
  disaster recovery needs the key from its own Secret backup. In `ldap` mode the server and worker refuse to start when
  the key is missing or invalid.
- **Errors.** Sync failures are stored and shown as codes (`bind_failed`, `tls_failed`, `unreachable`, `timeout`,
  `mapping_failed`, `too_many_removals`), never as the bind DN or the raw LDAP error, including on the operations
  page for auditors.
- **Bulk-removal guard** (added in the step A review): a run that would deactivate, or strip of their
  organization, more than `PLM_DIRECTORY_SYNC_MAX_REMOVED_PERCENT` of the active users (default 50; up to 5 are always allowed, but never every
  active user unless the limit is 100) fails with
  `too_many_removals` and changes nothing, so a partial read of the source cannot remove access in bulk. A source
  answer with no departments is refused like one with no organizations or users.
- **Usernames.** The table keeps active usernames unique, checked at commit, so in `ldap` mode the source can give a
  removed person's username to a new entry, or swap two, in one run. In `local` mode the API never reuses a username
  for a different ID, even after deactivation (checked by the local administration service, ORG-5).
- **Switching to `local`** (added with ORG-5, 2026-12-06, under the owner's delegation): `PUT
  /v1/admin/directory/source` answers `409` unless the administrator making the change is an active user in the
  directory tables. Otherwise an installation that never synced would lock its own administrator out once local
  mode serves reads from the tables; run a sync first. A sync whose write starts after the switch takes the source
  lock, sees `local` and fails without writing.
- **HTTP adapter removal** only after an ID-parity check on n1: every organization, department and user from the LDAP
  sync has the same ID as through the HTTP adapter (release/infra).

**Alternatives.** Swapping read-through adapters at runtime: rejected, IDs and caches would diverge. Keeping LDAP
settings only in Helm values: rejected, the owner asked for in-app control. Deriving the secret key from the database
password (as SEC-33 does for cursors): rejected for credentials, the key would sit beside the data it protects.

**Consequences.** Directory reads no longer depend on Talaan being up, but data is as fresh as the last sync (the
schedule and "sync now"). ORG-3 (event-driven sync) becomes an optimisation of the sync job.

## ADR-0022: Administration and operations console, views by role

**Status.** Accepted, 2026-12-05, under the owner's delegation.

**Context.** The web app has project pages, the approval queue and one catalog page. Administrators have no console,
operators no status page, and every user sees the same navigation.

**Decision.**

- **The API is the source.** Every console action calls a documented `/v1` endpoint through `lib/api`; the web app has
  no direct database or directory access and no role logic of its own. A control is shown only when the API says the
  caller may use it: navigation from `GET /v1/me` `platform_roles`, project controls from the project's `permissions`
  and `allowed_actions`. The API still enforces every rule.
- **Views.**
  - Everyone: dashboard (my projects, my pending approvals, recent activity) and projects.
  - `plm-approver`, `plm-security`: the approval queue.
  - `plm-auditor`: read-only operations and audit views.
  - `plm-admin`: the Administration area: directory source and sync, organizations and their owners, approval
    policies, roles, classifications and project types; and the Operations page.
  - Project owners and managers: the controls their project permissions allow (members, departments, lifecycle).
- **Operations page** reads one endpoint, `GET /v1/admin/operations` (`plm-admin`, `plm-auditor`): version, last directory
  sync, outbox backlog, RMS dispatch queue, open drift findings, owed sharing notices. Counts come from the database.
- **UI kit.** shadcn/ui components (sidebar, table, tabs, dropdown, card), added with the shadcn CLI into
  `components/ui`; no other UI library.

**Consequences.** New screens wait for their endpoints; screens over existing endpoints ship first. Every PR changes
OpenAPI, `docs/api/overview.md` and the affected docs page together with the code.
