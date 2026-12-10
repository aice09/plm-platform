# Changelog

All notable changes to this project. Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/);
versions follow [Semantic Versioning](https://semver.org/). The chart version always equals the app version.

## [Unreleased]

### Added

- Documentation site on GitHub Pages (DOC-PAGES): `.github/workflows/docs.yml` builds the MkDocs site with the CI docs toolchain (`requirements-docs.txt`, `mkdocs build --strict`) on pushes to `main` that touch `docs/**`, `mkdocs.yml`, `requirements-docs.txt` or the workflow itself, and on manual dispatch, then deploys it from `main` only. The operations status, threat model and backlog stay in the repository and are not published on the site. Site: https://aice09.github.io/plm-platform/

## [0.11.1] - 2026-12-06

### Fixed

- Directory sync: a run that would deactivate every active user is refused with `too_many_removals`, even in a directory of 5 users or fewer, unless the limit is 100. In a small directory, a source answering with other IDs (a wrong base DN or a mapping difference) would otherwise deactivate everyone, the administrators included.

## [0.11.0] - 2026-12-06

### Added

- Local directory administration (ORG-5, ADR-0021): in `local` mode, `plm-admin` creates and edits organizations, departments and users through `/v1/admin/directory/*`, with a reason and an audit row per change. Deactivation replaces deletion, usernames are never reused, and the cutover gate reads the tables while the source is `local`. Lists of all rows (active or not) for administrators and auditors. Every write answers `409` in `ldap` mode. A switch to `local` answers `409` until the administrator is a row of the tables, so run a sync first. Web: the Directory page lists organizations, departments and users, with create and edit dialogs in local mode and read-only tables otherwise.
- Directory source (ORG-4 step B, ADR-0021): `GET` and `PUT /v1/admin/directory/source` for `plm-admin` (`GET` also for auditors). A source is `ldap` (synced by the worker over LDAPS, with a configured CA bundle, paged user search and ADR-0005's mapping) or `local` (no sync). The bind password is write-only and stored encrypted with AES-256-GCM under `PLM_SECRETS_KEY` (optional `PLM_SECRETS_KEY_PREVIOUS` for rotation). Changes are audited as `directory_source.set`, with the password recorded only as `set` or `unchanged`. The server and the worker refuse to start when a stored `ldap` source cannot be opened with the configured key. The Helm chart wires the optional key Secret keys. Migration `0013`.
- Web: a Source card on the Directory page, with an edit dialog that sends the bind password once and never shows it again.
- Directory read model (ORG-4 step A, ADR-0021): PLM keeps organizations, departments and users in its own tables, copied from the directory source by the worker every `PLM_DIRECTORY_SYNC_INTERVAL` (default `10m`, at most `15m`). Reads switch to the tables after the first successful sync. Missing entries are deactivated, never deleted; locked accounts are stored inactive. A run that would deactivate more than `PLM_DIRECTORY_SYNC_MAX_REMOVED_PERCENT` of active users (default 50) fails with `too_many_removals`. API: `POST /v1/admin/directory/sync`, `GET /v1/admin/directory/sync-runs` (codes only), `organization_id` on `GET /v1/directory/users`, and a `directory_sync` block in `GET /v1/admin/operations`. Web: a Directory page. Migration `0012`.
- API: `GET /v1/admin/operations` (counts for `plm-admin` and `plm-auditor`, never cached), `GET /v1/directory/users/{id}`, and `freeze` in a project's `allowed_actions` for those who may freeze an unfrozen, non-terminal project. Web: an Operations page, owners shown by name, the owner picker limited to the organization's members, and the freeze control gated on `allowed_actions` (UI-3, UI-5).
- Web: an Administration area for `plm-admin` (approval policies, roles, catalogs, organizations and their owners), sidebar navigation by platform role, a dashboard rebuilt with shadcn/ui, and a Manage menu on projects driven by the project's `permissions` and `allowed_actions` (UI-1, UI-2, ADR-0022). Every screen calls the existing `/v1` API.

### Changed

- Web: `plm-security` holders now see the approval queue (the API still checks the step role). Classification, department and unfreeze requests are shown only with `governance.request`.

### Documentation

- Approvals: `POST /v1/projects/{ref}/approve` and `/reject` need read access to the project; approvers who are not members decide through `POST /v1/approvals/{id}/decision` (GOV-7).

### Upgrade

- Migrations 0012 (directory tables and sync runs) and 0013 (directory source) are additive. Take a database dump before upgrading, as for every migration. The migration job runs before the new pods start.
- No new secret is needed: with no stored directory source, the worker syncs from the existing `PLM_TALAAN_*` adapter, and reads switch to PLM's tables after the first successful sync (within one `PLM_DIRECTORY_SYNC_INTERVAL`, default 10 minutes). `PLM_SECRETS_KEY` is needed only before storing an `ldap` source. Do not store an `ldap` source until the ID-parity check against the HTTP adapter has passed.
- A sync that would deactivate, or strip of their organization, more than 5 users and more than half of the active users fails with `too_many_removals` and changes nothing. To let an intended bulk change through, raise `worker.directorySyncMaxRemovedPercent` in the chart values, roll out the worker, wait for a successful sync, then revert the value.

## [0.10.0] - 2026-12-05

### Added

- Organization owners (ADR-0020, step 1): migration 0011, and `GET`, `PUT` and `DELETE /v1/admin/organizations/{org_id}/owner` for `plm-admin`, with a required reason and an `admin_audit` row. Nothing enforces owners yet; SEC-9 will, in a later release.

### Upgrade

- Migration 0011 adds the table `organization_owners` and seeds nothing. Take a database dump before upgrading, as for every migration. Record owners before the release that enforces SEC-9: without an owner, cross-organization joins will be refused.

## [0.9.1] - 2026-12-05

### Added

- Helm: `web.lan.externalTrafficPolicy` (`Cluster` or `Local`; unset keeps the Kubernetes default). `Local` keeps the
  client address for the nginx rate limits, the web NetworkPolicy and the API (SEC-44). Unset, the rendered chart is
  unchanged.

### Documentation

- Break-glass runbook: records default decisions (owner may change) on holders, approval, the 4-hour time bound, the after-review and the emergency write path (SEC-24).

## [0.9.0] - 2026-12-05

### Changed

- API: a database deadlock or serialization failure answers `503 retry_later` with `Retry-After: 1` instead of
  `500`; a keyed request frees its `Idempotency-Key`, so a retry runs again (LIN-11).
- **Breaking:** API: the approval queue `next_cursor` is opaque and encrypted. Cursors issued before this release,
  or altered ones, return `422 validation_failed`; restart the queue without a cursor (SEC-33).
- **Breaking:** API: `plm serve` refuses a `PLM_DATABASE_URL` without a password, because the queue cursor key is
  derived from it. Rotating that password makes outstanding queue cursors return `422` (SEC-33).
- **Breaking:** API: `GET /v1/directory/users` needs at least 3 characters; `email` is no longer returned or
  matched. Callers that are not `INTERNAL` see only their own organization in `GET /v1/directory/organizations`,
  and another organization's departments return `404` (SEC-18).

### Fixed

- API: approval decisions, cancels and project approve/reject lock the project rows before the approval, the
  same order as project transitions and reviews, so concurrent calls no longer deadlock (LIN-11).

### Security

- Web: the session cookie is `__Host-`-prefixed over https (Secure, HttpOnly, SameSite=Lax); every existing session
  ends once on upgrade. Sign-out also ends the Keycloak session through RP-initiated logout (`end_session_endpoint`),
  so `plm-web` needs the app origin as a valid post-logout redirect URI (SEC-19).

## [0.8.0] - 2026-12-05

### Added

- API: Data Sharing revalidation stops and alerts instead of revoking when a large share of grantee or sponsor
  directory reads come back missing in one run (`PLM_SHARING_MISSING_THRESHOLD`, default `0.2`; metric
  `plm_sharing_revocations_halted_total`) (SHR-9).

### Changed

- **Breaking:** API: `POST /v1/approvals/{id}/decision` and `POST /v1/approvals/{id}/cancel` require `If-Match` with
  the approval's `version`: `428` when missing, `412` when stale. The web sends it (SEC-42).
- API: approving or rejecting a project proposal checks the project version inside the decision transaction, so a
  project change committed before the decision returns `412` instead of being decided against (SEC-43).

### Fixed

- API: a closure refused when its approval executes is journaled as `closure_refused`, committed with the `409`
  (CLS-3). Repeated `closure_refused` events are coalesced to one per project and blocking set per hour; every
  refused request still gets `409` (CLS-6).
- API: an idempotent POST commits its writes and its idempotency record together. A panic or `5xx` leaves no writes
  and frees the key; a `4xx` rolls back its writes and stores the answer (SEC-38).
- API: Data Sharing revalidation reads each grantee's relationship from the directory, so a person who became
  `EXTERNAL` is revalidated (SHR-11). `Revoke` idempotency per membership is documented and tested (SHR-10).
- API: placing a governance freeze and reading a project's integrity check require an active directory account,
  like the other role-gated actions.

## [0.7.1] - 2026-12-05

### Added

- API: optional `PLM_OIDC_CA_FILE`, a PEM bundle trusted for OIDC discovery and JWKS instead of the system roots,
  for an issuer whose certificate comes from an internal CA (a LAN Keycloak).
- Helm: `oidc.caConfigMap` mounts that CA at `/etc/plm/oidc`, sets `PLM_OIDC_CA_FILE` on the API and
  `NODE_EXTRA_CA_CERTS` on the web, so both trust the issuer. Unset by default; the rendered chart is unchanged.

## [0.7.0] - 2026-12-05

### Changed

- **Breaking:** API: `If-Match` is required (428 missing, 412 stale) on freeze, approve and reject (project version),
  `DELETE` member (membership version) and department leave (participation version). Creates take no version
  (SEC-36).
- Helm: `web.lan.allowFrom` is required when `web.lan.enabled`; the chart refuses to render otherwise. The
  migration hooks carry explicit Argo CD sync waves (SEC-16).

### Security

- API: per-subject rate limit (per client address when unauthenticated), 429 `rate_limited` with
  `Retry-After`; `PLM_RATE_LIMIT_PER_SECOND` (default 10) and `PLM_RATE_LIMIT_BURST` (default 60), from
  `api.rateLimit`. The nginx LAN sidecar limits sign-in pages and every POST (`web.lan.rateLimit`) (SEC-15).
- Helm: a hook NetworkPolicy lets the migration Job reach DNS and Postgres only (SEC-16).
- Web: every governed action sends `If-Match`; a test fails if one drops it (SEC-39).

## [0.6.0] - 2026-12-05

### Added

- Web: closure checklist on the project page, with the blocking items that would refuse a close request; a
  Lineage tab with ancestors and descendants; a read-only Catalogs page for `plm-admin` with the approval
  policy per kind and the role catalog (WEB-3).

### Changed

- API: `If-Match` is required on `PATCH /v1/projects/{ref}`, `POST /v1/projects/{ref}/{action}` and
  `POST /v1/projects/{ref}/responsibilities`. A missing header returns 428; a stale version still returns 412
  (SEC-23).
- Configuration: `PLM_OIDC_AUTHORIZED_PARTIES` is required to serve. Helm renders it from
  `oidc.authorizedParties`, falling back to `web.keycloak.clientId` (SEC-26). In `http` directory mode,
  `PLM_TALAAN_URL` must be `https://`; the API refuses to start otherwise (SEC-17).

### Security

- API: a linked login maps only through its stored link; the token username and the trusted claim can't move
  it. A directory account can be linked to one login only. Platform roles come from an allowlist
  (`plm-admin`, `plm-approver`, `plm-auditor`, `plm-security`) instead of a `plm-` prefix (SEC-14).
- API: a token whose `azp` is not an authorized client is refused with 401. Tokens without `azp` are still
  accepted (SEC-26).
- API: a handler that panics releases its idempotency key, so a retry isn't stuck (SEC-23).

## [0.5.0] - 2026-12-05

### Added

- API: project lineage (LIN-1, ADR-0019, migration 0010). Split, merge and spin-off are governed change
  requests (`project.split`, `project.merge`, `project.spin_off`) through the approval matrix. A split source
  becomes SPLIT and merge predecessors become MERGED; a spin-off parent stays live. Children must be new DRAFT
  projects. Lineage links are append-only and journaled on every involved project.
  `GET /v1/projects/{ref}/lineage?depth=` returns the graph (default depth 3, maximum 10) without projects
  the caller can't read. Members, budgets, resources and grants don't move (owner question LIN-2).
- API: data sharing (SHR-1, ADR-0018, migration 0009). External grants are revalidated when another external
  grant of the project expires, and through an entry point for project transfer. A grant that fails a rule
  (role no longer external-allowed or over the external allowance, RESTRICTED project, inactive grantee,
  sponsor no longer an active internal user, requester above the grant ceiling) is removed and journaled as
  `member_revoked`. An ended external grant owes the Data Sharing system a notice;
  `PLM_DATA_SHARING_MODE=disabled` (default) keeps notices in the database.

### Changed

- API: while a split, merge or spin-off is pending, every other change request on the involved projects is
  refused with 409. Cancel the lineage request to free them.
- API: a split or merge is refused with 409 while a project that ends has external grants that haven't ended,
  open or allocated RMS resources, or other pending approvals. Checked at request and again at execution.

### Security

- API: lineage approvals are visible only to readers of every involved project; the 409 for a pending lineage
  change names no approval or project. Multi-project changes lock project rows in id order, then advisory
  locks in id order, so concurrent requests and decisions can't deadlock.

## [0.4.0] - 2026-12-05

### Added

- API: closure checklist (CLS-1). `GET /v1/projects/{ref}/closure-checklist` lists the checks the spec names
  for closure. Blocking checks: open or allocated RMS resources (`not_checked` when RMS is off), external
  access that has not ended (including access that starts later), and other pending approvals. Deliverables,
  commitments, retention, backup and contractual obligations are manual, non-blocking items. A close request
  or close approval is refused with 409 while a blocking check fails; the refusal and the passing evaluation
  are journaled.
- API: resolve an RMS `project_conflict` finding with a reason, `plm-admin` only, journaled (RMS-3).
- Database: a budget version's currency must equal its budget's (migration 0008, FIN-4).

### Changed

- API: approving an access request whose requester has left the directory returns 409 and leaves the approval
  pending (was 404) (SEC-32).
- Web: the approvals page keeps pagination when a page comes back empty with a cursor.

### Security

- API: the approval queue `?project=` filter skips the membership check only for internal approvers and
  auditors; a missing and an unreadable project both return 404 (SEC-30). Each queue request scans a bounded
  number of rows (SEC-31).

## [0.3.0] - 2026-12-05

### Added

- API: project budgets with original and revised versions, and effective-dated cost allocations by cost center;
  every change goes through an approval and applies atomically (FIN-1, FIN-2, migration 0004, ADR-0014).
- API: a database check that fails at commit (SQLSTATE 23514) returns 422 instead of 500.
- API: multi-step approval matrix per kind: ordered steps, each with a decision role and a quorum. Separation
  of duties applies at every step, one decision per person, and the change executes after the last step. Admin
  API for approval policies (GOV-2, migration 0005, ADR-0015). Every existing kind defaults to today's single
  `plm-approver` step.
- API: admin API for project roles, classifications and project types, with an append-only `admin_audit`
  table (GOV-3, ADR-0017). Only the four existing classifications are seeded (GOV-4 pending).
- API: resource requests to RMS through a port: dispatched queue with retries and idempotency, operation
  tracking, resource projections and reconciliation (RMS-1, RMS-2, migration 0006, ADR-0016). Disabled unless
  `PLM_RMS_MODE` is set; only a mock adapter exists, so n1 keeps it off.
- Web: budget and cost-allocation sections on the project page, with request forms; finance approvals are
  readable in the approvals list.
- Docs: threat model (SEC-1) with backlog items SEC-2 to SEC-29.

### Fixed

- API: cancelling a project, or any other move out of PROPOSED or UNDER_REVIEW except approval execution,
  cancels its pending project approval (GOV-6).
- API: RMS reconciliation no longer resolves `project_conflict` findings by itself.

### Security

- API: approval policy steps accept only decision roles (`plm-approver`, `plm-security`); `plm-auditor` and
  `plm-admin` are refused (SEC-11). External-allowed custom roles may carry only `project.read` and
  `resources.read` (SEC-13).
- Membership grants are capped (SEC-2, threat model F-1). A granter needs `members.manage`, can't grant to
  themselves, can grant `owner` only while holding it, and can grant only permissions they hold. The rule is
  checked again against the requester when an approved external access executes. Responsibility handover
  follows the same rules, so naming yourself as the new holder is now refused.
- Approval decisions are reserved for active INTERNAL holders of the step's role (SEC-3, threat model F-3).
  Separation of duties also excludes the subject of the change. Internal approvers and auditors see the queue
  without project membership. External identities see only approvals of projects they can read, never
  RESTRICTED ones, and get 403 on decisions.
- Journal hash version 2 (SEC-6, threat model F-2, migration 0007). The hash now covers every column, plus
  the hash version, in an unambiguous `jsonb_build_array` encoding. Version 1 joined fields with `|` and
  skipped NULLs, so text could move between `reason` and `approval_ref` unnoticed. Version 1 also didn't hash
  `effective_at`, `correlation_id`, `causation_id`, `correction_of` or `snapshot`. The trigger and the integrity
  check share one SQL function. Existing events stay on version 1 and still verify. Writers can't choose
  version 1.
  - Detected: a change to one row or part of a chain that doesn't recompute every later hash, including
    relabeling a single version-2 event as version 1.
  - Not detected: a database owner who disables the triggers can rewrite and re-hash a whole chain, or relabel
    its whole version-2 suffix as version 1. Catching that needs anchoring outside the database (AUD-2, SEC-12).
- Journal `seq` is drawn under the per-project lock (SEC-29, migration 0007). Before, a writer waiting for
  the lock could get a lower `seq` than the row it then linked to, so the integrity check reported a valid
  chain as broken.

## [0.2.0] - 2026-12-05

### Added

- Helm chart: SLOs for API availability (99.5 % non-5xx) and read latency (95 % of `GET` under 0.25 s), with
  recording rules, multi-window burn-rate alerts and a Grafana dashboard ConfigMap (`monitoring.slo`,
  `monitoring.dashboard`). OPS-4, except the load test.
- Helm chart: optional LAN access to the web UI (`web.lan`): a LoadBalancer Service on 443, a cert-manager
  Certificate, and an nginx sidecar that terminates TLS. Off by default.
- API: a department that participates in a project can't become its primary department (409) (DEP-2).
- API: only one pending cross-organization participation request per department and project (409) (DEP-3).

### Changed

- Web image and CI run on Node 26 (was 22). pnpm is installed with npm, because Node 25+ images no longer ship
  corepack. Supersedes Dependabot PR #1.

### Fixed

- API: list filters and directory reconciliation use the injected clock instead of database `now()` (PLT-1).
- API: withdrawing or returning a proposal cancels its pending project approval, so it can be resubmitted (GOV-5).

### Security

- API: go-jose/v4 4.1.8 → 4.1.9. Supersedes Dependabot PR #2.

## [0.1.2] - 2026-12-05

### Added

- Helm chart: `otel.caConfigMap` mounts the collector's CA and sets `OTEL_EXPORTER_OTLP_CERTIFICATE`, so
  traces can go to a collector that only accepts TLS. Before, such a collector reset every export.

## [0.1.1] - 2026-12-05

### Fixed

- Helm chart: the migration Job now honours `migration.nodeSelector`, `tolerations`, `affinity` and
  `topologySpreadConstraints`, like the Deployments. Before, a cluster that pins PLM to certain nodes ran
  migrations elsewhere.

### Added

- Manual workflow `Export release images`: copies released images, digests preserved, into OCI archives
  for clusters that cannot pull from GHCR.

### Changed

- Release workflow: the reusable CI call gets the permissions it needs, and cosign logs in to GHCR
  before signing the chart.

## [0.1.0] - 2026-12-05

First release, non-production.

### Added

- Project lifecycle with governed transitions, immutable provenance and ownership history.
- Approvals with separation of duties, executed in the decision's transaction.
- Membership with roles and effective dates; external collaborators with sponsor, expiry and approval.
- Participating departments, with approval for other organizations.
- Append-only, hash-chained journal, transactional outbox and signed webhooks.
- Keycloak authentication mapped to Talaan identities; Talaan directory adapter and reconciliation.
- REST API with ETags, idempotency keys and an OpenAPI 3.1 contract.
- Web app (Next.js, Auth.js with Keycloak).
- Helm chart, CI/CD with signed, digest-pinned images, MkDocs documentation site.

### Security

- The project list applies the same access rules as reading a project: external members never see
  RESTRICTED projects listed.
