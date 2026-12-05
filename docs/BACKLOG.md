# Backlog

Prioritised in the order of spec §23 and §35. **Status** values:

- `todo`
- `doing`
- `implemented`: code exists
- `tested`: automated tests pass
- `deployed`: running on the cluster
- `verified`: checked in the running environment

Acceptance criteria (AC) numbers refer to spec §22.2.

## Foundation and core (MVP)

| ID | Item | Depends on | Status | Acceptance |
|---|---|---|---|---|
| FND-1 | Repository, Go module, single binary `serve/worker/migrate` | — | tested | `go test ./...` green |
| FND-2 | Forward-only migrations under an advisory lock | FND-1 | tested | Migrations apply twice without changes (integration tests) |
| FND-3 | Structured logs, Prometheus metrics, OTLP tracing, admin port | FND-1 | implemented | `/metrics`, `/livez`, `/readyz` |
| FND-4 | CI (lint, tests, migrations, OpenAPI, Helm, docs, security, images) | FND-1 | implemented | All jobs green on `main` |
| FND-5 | Architecture test for the dependency rule | FND-1 | tested | `TestHexagonalDependencyRule` |
| PRJ-1 | Project aggregate, lifecycle state machine | — | tested | AC 2, 15, 16 (domain) |
| PRJ-2 | Immutable provenance and ownership history | PRJ-1 | tested | AC 1, 6, 12 |
| PRJ-3 | Project API with semantic actions, ETag/If-Match, idempotency | PRJ-1 | tested | AC 21 |
| PRJ-4 | Point-in-time state and membership | PRJ-2 | tested | AC 19 |
| AUD-1 | Append-only, hash-chained journal, outbox in the same transaction | PRJ-1 | tested | AC 20, integrity endpoint |
| IDN-1 | Keycloak JWT validation, mapping to Talaan identity | — | tested | AC 22 |
| ORG-1 | Talaan read adapter and mock | — | tested (contract test against live Talaan, opt-in) | Live check on the cluster |
| ORG-2 | Reconciliation of dissolved or moved departments | ORG-1 | tested | AC 13 |
| MEM-1 | Membership with roles, effective dates, overlap prevention | PRJ-1 | tested | AC 4, 5, 23 |
| MEM-2 | External collaborators: sponsor, expiry, approval, expiry events | MEM-1, GOV-1 | tested | AC 14 |
| GOV-1 | Approvals with separation of duties; governed changes executed atomically | PRJ-1 | tested | AC 2, 8 (rejected changes leave no mutation) |
| DEP-1 | Participating departments, primary department invariant | PRJ-1 | tested | AC 3 (`tests/participation_test.go`) |
| DEP-2 | Refuse a participating department as the new primary department | DEP-1 | tested | `tests/participation_test.go` (TestParticipatingDepartmentCannotBecomePrimary) |
| DEP-3 | Refuse a second pending cross-organization request for the same department | DEP-1 | tested | `tests/participation_test.go` (TestSinglePendingCrossOrgRequestPerDepartment) |
| GOV-5 | Withdrawn or returned proposals cancel their pending project approval (today only the requester can cancel it) | GOV-1 | tested | `tests/governance_test.go` (TestWithdrawOrReturnCancelsPendingProposalApproval) |
| GOV-6 | Project cancel (and any other non-approval exit from PROPOSED/UNDER_REVIEW) cancels the pending project approval | GOV-5 | tested | `tests/governance_test.go` (TestCancelCancelsPendingProposalApproval) |
| GOV-7 | `POST /v1/projects/{ref}/approve` and `/reject` answer `404` to a platform approver who cannot read the project (not a member), because the route checks project visibility first. `POST /v1/approvals/{id}/decision` works for them and is what the web approval queue uses. Decide: let a decider of the pending approval pass, or keep the queue as the only path for non-members (documented) | GOV-2 | todo (found in OPS-7 testing on n1, 2026-12-05) |
| WEB-2 | Live login check: chunked session cookies, concurrent token refresh against the realm's refresh-token rotation, deep-link `callbackUrl` (same-origin only) | WEB-1, OPS-3 | todo | Manual login on n1, then a Playwright test |
| WEB-3 | Web: closure checklist on the project page with the refusal reasons for a close request; lineage tab (ancestors and descendants, read-only); admin catalogs page (approval policy per kind, role catalog, read-only) | WEB-1, CLS-1, LIN-1, GOV-2, GOV-3 | tested (unit; live login pending, WEB-2) | `apps/web` unit tests (`lib/domain/closure`, `lineage`, `approval-policy`, `components/lifecycle-actions.test.tsx`); lint, typecheck |
| WEB-4 | Web follow-ups: lineage request forms for split, merge and spin-off (needs a project picker); edit forms for approval policies and roles; RMS `project_conflict` resolve UI (the API has no GET for findings, so no page can list them yet) | WEB-3, RMS-3, GOV-2, GOV-3 | todo | Forms and admin edits need the API contract as is; findings view needs an API read endpoint first |
| PLT-1 | Use the injected clock instead of database `now()` in reconciliation and list filters | — | tested | `tests/clock_test.go` (advanced clock); integration run |
| API-1 | OpenAPI 3.1 contract kept in sync with the router by a test | PRJ-3 | tested | `tests/openapi_test.go`, Redocly lint |
| WEB-1 | Web app: projects, members, history, approvals (Keycloak via Auth.js) | API-1 | tested (unit; live login pending, WEB-2) | Build, lint, tests |
| DOC-1 | MkDocs site, `mkdocs build --strict` in CI | — | tested (local strict build) | CI docs job |
| OPS-1 | Helm chart (api, web, worker, migration Job, NetworkPolicy, monitoring) | FND-1 | implemented | lint, template, kubeconform |
| OPS-3 | Deploy to the `plm` namespace via GitOps; smoke tests | OPS-1, IDN-1, ORG-1 | deployed, verified (except a user login, OPS-7) | Health, migrations, login, Talaan, API, UI, metrics, traces |
| OPS-6 | Registry pull token with `read:packages` for `aice09/plm-*`; then unpin pods from the control-plane node (logs reach Loki again) | OPS-3 | todo (owner) | Pods pull from GHCR on workers |
| OPS-7 | PLM people in Talaan and matching Keycloak users; then a browser login test | OPS-3 | todo (owner) | Sign in, create a project, approve it |

## Next phases

| ID | Item | Depends on | Status |
|---|---|---|---|
| GOV-2 | Multi-step approval matrix per kind (spec §11.6), with policy table and admin API | GOV-1 | tested | `tests/approval_matrix_test.go`; ADR-0015 |
| GOV-3 | Admin API for roles, classifications, project types | GOV-1 | tested | `tests/admin_catalog_test.go`; ADR-0017 (neutral seed, GOV-4 pending) |
| GOV-4 | Owner confirms classification taxonomy | — | todo (owner) |
| FIN-1 | Budgets: original/revised versions, change requests with approval | GOV-1 | tested |
| FIN-2 | Effective-dated cost allocations by cost center; historical attribution after transfer | FIN-1 | tested |
| FIN-3 | Actuals, commitments, forecasts import (source system to be chosen by the owner) | FIN-1 | todo |
| FIN-4 | Database backstop: a budget version's currency must equal its budget's (composite FK on `(budget_id, currency)`); the domain already enforces it | FIN-1 | tested (`TestBudgetVersionCurrencyBackstop`, migration 0008) |
| RMS-1 | RMS port, contract, mock; project-linked resource requests | GOV-1 | tested | `services/api/tests/rms_test.go` (requests, authorization, quota refusal, inactive project, 503 without RMS); contract in `architecture/integrations.md`; ADR-0016 |
| RMS-2 | Asynchronous operation tracking, resource projections, reconciliation | RMS-1 | tested | `services/api/tests/rms_test.go` (lifecycle to SUCCEEDED and FAILED, idempotent retry, lost response, drift); `internal/rms/domain` unit tests |
| RMS-3 | An endpoint (admin or resource owner) to resolve a `project_conflict` drift finding with a reason; today only the database can close one | RMS-2 | tested (`TestAdministratorResolvesProjectConflict`; admin only, no resource owner in the model) |
| TRF-1 | Project Transfer Request: impact assessment, approval matrix, disposition plan (TRANSFER/RETAIN/DECOMMISSION) | GOV-2, RMS-1, FIN-2 | todo |
| TRF-2 | Durable transfer execution: steps, retries, compensation, manual recovery, reconciliation | TRF-1, SEC-2 to SEC-10 | todo |
| SHR-1 | Data Sharing port, external grant revalidation on transfer and expiry | MEM-2 | tested | `services/api/tests/sharing_test.go` (TestRevalidationEndsGrantWhenRoleLeavesExternalAllowance, ...RolePermissionsExceedAllowance, ...EndsExternalGrantOnRestrictedProject, ...GranteeIsInactive, ...SponsorLeaves, ...RequesterLostRights, TestRevalidationKeepsCompliantGrant, TestExpiryRevalidatesOtherExternalGrants, TestNoticeIsSentOnceAndCleared, TestNoticesWaitWhileDataSharingIsDisabled, TestRefusedNoticeStaysOwed, TestSharingNoticeBackfillOnUpgrade); `internal/sharing/domain/revalidation_test.go`; spec 3.1, 4.4, 7.3, 11.5, 18.4; ADR-0018; the Data Sharing system itself is not integrated (SHR-2) |
| SHR-2 | Data Sharing contract: the notice payload, idempotency, authentication and endpoint are written from specification 18.4 only; the owner decides them, and then a real adapter is built | SHR-1 | todo (owner) | Contract written in `architecture/integrations.md`; adapter passes a contract test against Data Sharing |
| SHR-3 | Refuse at grant time what revalidation would end: an external grant on a RESTRICTED project, and a role outside the external allowance (both accepted today and ended only at the next revalidation) | SHR-1 | todo (owner) | `Add` and `ExecuteApproval` refuse with 422 before a grant is recorded; one test per rule |
| SHR-4 | Revalidate agreements and classification (specification 11.5), which needs an agreement model that does not exist; the spec's non-goals exclude agreement authority from PLM | SHR-1 | todo (owner) | Owner decides whether PLM stores agreement references; then rule and test |
| SHR-5 | A revalidation that fails after an expiry is not retried: the grants it did not reach wait for the next expiry or transfer. Add a durable revalidation queue | SHR-1 | todo | Injected directory outage during expiry; the grants are checked on a later run |
| SHR-6 | Owner decisions on the SHR-1 defaults: a requester who left the directory ends the grant (today); a sponsor who is not active ends it; revalidation only ends grants, never extends them | SHR-1 | todo (owner) | Decision recorded in ADR-0018; tests follow the decision |
| SHR-7 | A refused notice is retried on every worker tick with no backoff, and logs an error each time. Add the outbox's backoff | SHR-1 | todo | Refused port keeps the notice owed with increasing waits; one log line per attempt window |
| SHR-8 | Revalidation triggers beyond expiry and transfer: on a project classification change, on role catalog update (SEC-28 flips) and a daily sweep, so a sponsor who leaves is enforced | SHR-1 | todo |
| SHR-9 | Circuit breaker for directory-presence revokes: if a large share of grantees or sponsors read as missing (directory ACL or base-DN change), stop and alert instead of revoking. Required before any sweep (SHR-8) | SHR-1 | done (`tests/sharing_breaker_test.go`; `PLM_SHARING_MISSING_THRESHOLD`, default 0.2, minimum 2 missing; metric `plm_sharing_revocations_halted_total`) |
| SHR-10 | Document and test that the Data Sharing `Revoke` call is idempotent per `membership_id`; a commit failure after an accepted notice resends it | SHR-2 | done (`TestRevokeIsIdempotentPerMembership`; `docs/architecture/integrations.md`). Verified against the in-memory port only until SHR-2 |
| SHR-11 | Revalidation reads the relationship stored on the membership, so an INTERNAL to EXTERNAL change in the directory is never revalidated; read the directory's current relationship. Also document that a manager losing `members.manage` ends the external grants they requested | SHR-1 | done (directory relationship read each run; `TestRevalidationReadsDirectoryRelationshipFor*`). A grant whose person became INTERNAL stands; the stored relationship is not rewritten. Closure facts still count externals by the stored relationship |
| SHR-12 | External grants on a project that becomes SPLIT or MERGED run to expiry, because SHR-1 rules ignore project status; LIN-1 now refuses the change while such grants exist, so this applies only to grants added later by other paths | SHR-1, LIN-1 | todo |
| LIN-1 | Split, merge, spin-off relationships with lineage graph | GOV-1 | tested | `services/api/tests/lineage_test.go` (each kind, approval gating, refusals, authz, graph depth and cycles, append-only); `services/api/internal/project/domain/lineage.go`; spec 12; ADR-0019 |
| LIN-2 | Owner decision: which members, budgets, resources, grants and obligations move to a child or survivor in a split or merge (spec 12 says "define" and "reconcile" with no rule). Today nothing moves; lineage is recorded only | LIN-1 | todo (owner) |
| LIN-3 | Owner decision: whether split and merge run the closure checklist (spec 13.1) on the ending projects. Decided in ADR-0019: a split source and merge predecessors are refused (409, at request and again at execution) while they have blocking closure facts (external grants not ended, open or allocated RMS resources, other pending approvals); spin-off is unaffected. The full checklist is still an open owner question | LIN-1, CLS-1 | partly decided (owner: full checklist) |
| LIN-4 | Owner decision: the state of a spin-off parent (spec 12 gives none; today it stays live) and the state children reach after a split (today DRAFT, then their own approval) | LIN-1 | todo (owner) |
| LIN-5 | Owner decision: whether a split creates its children (today they must be existing new DRAFT projects, so each keeps its own provenance) | LIN-1 | todo (owner) |
| LIN-6 | Approval payloads of lineage changes name every involved project by id; a reader of the anchor project sees ids of projects they cannot read | LIN-1, SEC-30 | tested (closed: lineage approvals are visible only to readers of every involved project; the 409 refusal names neither the approval nor a hidden project; `services/api/tests/lineage_guard_test.go`) |
| LIN-7 | Cross-organization split, merge and spin-off (spec 12 is silent; relates to SEC-9) | LIN-1, SEC-9 | todo |
| LIN-8 | Relations SUCCESSOR_OF and DERIVED_FROM (listed in spec 12, outside LIN-1) | LIN-1 | todo |
| LIN-9 | Concurrency of multi-project changes. Global lock order: project rows in ascending id order, then advisory locks (`Open`) in ascending id order. `requestLineage` locks the anchor and involved rows in id order; `Decide` reads the involved rows in id order and takes no advisory lock. Tested: overlapping requests (one 201, one 409), lineage plus other change on one project, the row/advisory inversion from review (deadlocked before the fix), row-order tests for request and decision, and lock-wait tests for `Open`; reverting each sort, or re-adding the advisory lock to `Decide`, is caught by mutation check | LIN-1 | tested |
| LIN-10 | Audit every other path that locks two or more project rows (cross-organization participation, and TRF-1 when it lands) for the LIN-9 global lock order Also: `sharing.grantorCovers` reads a decided approval with `FOR UPDATE` in the worker | LIN-9 | todo |
| LIN-11 | Lock order between approval and project rows: the decision routes (`POST /v1/approvals/{id}/decision`, `/cancel`, and `POST /v1/projects/{ref}/approve` and `reject`) lock the approval row, then project rows; project transitions and reviews lock the project row, then cancel the pending approval. Fixing one decision route alone moves the deadlock between the two decision routes. Concurrent calls can deadlock (Postgres `40P01`, today a `500`). Pick one order, and map `40P01` to a retryable error | LIN-9, SEC-43 | done (global order: project rows ascending, then the approval, then advisory locks; `tests/lin11_lock_order_test.go` NOWAIT probe per route fails on 0.8.0; 40P01/40001 → `503 retry_later`). Open: executor row locks (membership, finance, participation) against this order stay under LIN-10 |
| CLS-1 | Closure checklist (deliverables, commitments, resources, grants, retention) before CLOSE | RMS-1 | tested | `services/api/tests/closure_checklist_test.go` (TestClosureChecklistShape, TestClosureChecklistNeedsCloseRight, TestClosureRefusedWhileBlockingItemFails, TestClosureRefusedWhenTheApprovalExecutes, TestClosureSucceedsWhenChecklistPasses, TestInternalMembershipDoesNotBlockClose, TestCloseOnActiveProjectIsNotARefusal, TestFutureDatedExternalGrantBlocksClose); `services/api/internal/project/domain/closure_test.go` (TestEvaluateClosureRules, TestNonBlockingStatusesNeverBlock, TestReasonsCountItems); spec 13.1; `GET /v1/projects/{ref}/closure-checklist` |
| CLS-2 | Owner decision on the closure blocking policy: whether `manual` items and a `not_checked` resource item should block; whether active internal memberships should also block (today only external grants do); whether the checklist read (`governance.request` today) should also be open to `project.read` or need `resources.read` | CLS-1 | todo (owner) |
| CLS-3 | Journal a closure refusal made at approval execution. The decision transaction rolls back with the refusal, so only request-time refusals are journaled today; governance would need to record the refused decision outside that transaction | CLS-1 | done (`tests/closure_refusal_test.go`: `TestClosureRefusedAtExecutionIsJournaled`) |
| CLS-4 | Deliverable and acceptance model and outstanding commitments, so the `manual` checklist items can be computed (commitments follow FIN-3) | CLS-1, FIN-3 | todo |
| CLS-5 | Resource disposition (transfer, retain or decommission) recorded per resource, so allocated resources can pass the `resources` item | CLS-1, TRF-1 | todo |
| CLS-6 | `closure_refused` events have no dedup or rate limit: each refused `project.close` request writes a journal event and an outbox row. Limit or coalesce them (rate limit with the other abuse controls) | CLS-1, SEC-15 | done (one per project and blocking set per hour, constant window; `TestClosureRefusalsAreCoalesced`, `TestClosureRefusalWithIdempotencyKey`. Two refusals at the same moment can both be journaled: the check takes no lock, to keep the lock set unchanged) |
| AUD-2 | Anchor journal chain heads outside the database | AUD-1 | todo |
| AUD-3 | Retention and legal-hold rules (owner decision), permission-controlled export | AUD-1 | todo |
| ORG-3 | Event-driven directory sync when Talaan offers a scoped change feed | ORG-2 | todo |
| OPS-2 | CNPG backups to object storage and a tested restore (**needs owner approval** for a bucket and user) | OPS-3 | todo (owner) |
| OPS-4 | SLOs, Grafana dashboard, load test | OPS-3 | implemented (SLO rules, burn-rate alerts, dashboard; load test todo) |
| OPS-5 | Public exposure via the tunnel (**owner decision**) | OPS-3 | todo (owner) |
| DOC-2 | Documentation hosting decision (private repo: Pages unavailable on the plan; Backstage TechDocs?) | DOC-1 | todo (owner) |
| SEC-1 | Threat model: transfer, ownership change, role escalation, cross-organization exposure | — | implemented ([threat model](architecture/threat-model.md)) |
| SEC-2 | Membership role ceiling: grant only roles within your own permissions; only owners grant `owner`; no self-grant; checked at request and again when an approval executes the change (F-1) | — | tested |
| SEC-3 | Approval eligibility: INTERNAL relationship and project readability, inside `CanDecideApproval` so every matrix step checks it, and the same filter in approval Get and List; SoD also excludes the change's subject (F-3) | GOV-2 | tested |
| SEC-4 | Transfer executor verifies the approval aggregate (kind, status, project, payload, version, single use) and revalidates the receiving org and department | TRF-1 | todo |
| SEC-5 | Transfer SoD: decisions by the current and the receiving organization's owners, requester excluded | TRF-1 | todo |
| SEC-6 | Journal hash: canonical `jsonb_build_array` encoding over every column, `hash_version`, one shared SQL function for trigger and `VerifyChain`, tamper tests incl. separator shift (F-2) | — | tested (`tests/journal_hash_test.go`, migration 0007) |
| SEC-7 | Database role split: migrator role for the Job only, app role without DDL, TRUNCATE or trigger rights, separate secrets | — | todo |
| SEC-8 | Access audit for sensitive reads and exports (spec §20.11) | — | todo |
| SEC-9 | Cross-organization participation and transfer need the receiving organization's owner | SEC-3 | todo |
| SEC-10 | RMS identity scoped to ownership change; per-step idempotency; reconcile before COMPLETED | RMS-2 | todo |
| SEC-11 | Decider-role allowlist for approval policy steps; refuse `plm-auditor` and `plm-admin` | GOV-2 | tested (`TestApprovalPolicyDefaultsAndValidation`, `tests/approval_matrix_test.go`) |
| SEC-12 | Dual control for approval policy changes; hash-chain `admin_audit` (with AUD-2) | GOV-2 | todo |
| SEC-13 | Permission allowlist for external-allowed custom roles | GOV-3 | tested (`TestRoleAdministration`, `tests/admin_catalog_test.go`) |
| SEC-14 | Identity mapping: no username lookup after first link; platform-role allowlist; trusted-claim lock | — | tested (`TestLinkedLoginIgnoresUsernameChanges`, `TestSecondLoginCannotInheritALinkedAccount`, `TestTrustedClaimCannotMoveALinkedLogin`, `TestTrustedClaimLinksAFirstLogin`, `TestPlatformRolesComeFromAnAllowlist`, `TestDecisionRolesAreKnownPlatformRoles`, `TestRelationshipIsLockedToTheDirectory`, `tests/identity_hardening_test.go`); residual risk in SEC-37 |
| SEC-15 | Rate limits in nginx and the API | — | tested (API: `TestRateLimitAnswers429WithRetryAfterPerSubject`, `TestRateLimitIsPerSubject`, `TestRateLimitAppliesToUnauthenticatedRequestsPerAddress`, `internal/transport/http/ratelimit_test.go`, `internal/platform/config/ratelimit_test.go`; nginx and chart: `deploy/helm/plm/tests/rules.sh`); residual in SEC-42 |
| SEC-16 | `web.lan.allowFrom` required when LAN is enabled; NetworkPolicy for the migration Job | — | tested (`deploy/helm/plm/tests/rules.sh`); n1 values action in SEC-43 |
| SEC-17 | Require `https://` for Talaan | — | tested (`TestTalaanURLMustBeHTTPS`, `internal/platform/config/config_test.go`) |
| SEC-18 | Directory hardening: minimum query length, size limit, no `mail` unless needed, audit; scope org and department lists | — | done with residuals (`tests/directory_hardening_test.go`: minimum 3 characters, cap 20, no `mail`, org and department lists scoped to the caller; search logged without the query text). Open: the Talaan search has no size parameter, so every match is fetched before the cap; external viewers see other organizations as ids on project pages |
| SEC-19 | Session: refresh-token rotation, cookie prefix and SameSite check, Keycloak `end_session` on sign-out | — | done (`__Host-` cookie, SameSite=Lax; refresh keeps the rotated refresh and id tokens; sign-out via the discovered `end_session_endpoint`; tests in `apps/web/auth.test.ts`, `lib/auth/*.test.ts`). Open: refresh-token reuse detection is a Keycloak setting, not verified |
| SEC-20 | Digest-only deploys, admission signature check, base images pinned by digest | — | todo |
| SEC-21 | Webhook key id and dual-key rotation window | — | todo |
| SEC-22 | Secret rotation: External Secrets, restart on checksum, runbooks | — | todo |
| SEC-23 | Idempotency key cleanup on panic; `If-Match` required on governed writes | — | tested (`TestPanickingHandlerReleasesIdempotencyKey`, `internal/transport/http/idempotency_panic_test.go`; `TestIfMatchIsRequiredOnGovernedProjectWrites`, `tests/identity_hardening_test.go`); governed set is PATCH, lifecycle and responsibilities, see SEC-36 |
| SEC-24 | Break-glass procedure (spec §20.16) | — | partly done (`docs/operations/runbooks/break-glass.md` from existing mechanisms). Owner decisions open: holders, time bound, grant approval, review cadence, any emergency write path; no time-bound elevation in code |
| SEC-25 | Documentation corrections found by SEC-1 (`security.md`, ADR-0012 consequences) | — | done (`security.md`, ADR-0012 consequences, `integrations.md`, `troubleshooting.md` corrected against the code) |
| SEC-26 | Token hygiene: `azp` check; audience mapper in the realm export | — | partly tested: `azp` (`TestTokenAZPMustBeAnAuthorizedClient`); the audience mapper is in kubernetes-infra, open as SEC-34 |
| SEC-27 | CI hygiene: `id-token` scope; read-only export token | — | todo |
| SEC-28 | A role flipped from external-allowed to internal-only while external people hold it: refuse with 422, or document that their memberships stop being effective; test either way | GOV-3 | todo |
| SEC-29 | Journal `seq` drawn under the per-project lock, so concurrent writers can't break the chain order | SEC-6 | tested (`TestJournalSeqFollowsLock`, migration 0007) |
| SEC-30 | Approval queue `?project=` filter: an INTERNAL holder of any `plm-*` role gets 404 or 200, so a `plm-security`-only holder can tell which RESTRICTED project codes exist. Limit the filter to roles that may see the project, or return an empty page | SEC-3 | tested (`TestQueueFilterRevealsNoProjectExistence`, `tests/approval_queue_test.go`) |
| SEC-31 | Approval queue paging scans hidden rows with no cap per request; cap the rows scanned and return a cursor | SEC-3 | tested (`TestQueueScanIsCappedPerRequest`, `tests/approval_queue_test.go`) |
| SEC-32 | `ExecuteApproval` returns 404 when the requester has left the directory; return 409 or 422 with a clear reason | SEC-2 | tested (`TestApprovalWhoseRequesterLeftIsConflictAndStaysPending`, `tests/authz_sec_test.go`) |
| SEC-33 | Approval queue cursor can name a hidden approval (UUIDv7 reveals that it exists and its time); use an opaque or HMAC cursor, or require `?project=` for non-INTERNAL users | SEC-31 | done (AES-GCM cursor, key derived from the database password; `tests/approval_cursor_test.go`, `internal/transport/http/queue_cursor_test.go`) |
| SEC-34 | Realm export (kubernetes-infra, not this repo): add an audience mapper so `plm-web` access tokens carry `plm-api` in `aud`; confirm their `azp` is `plm-web`. Owner: infra. Required before SEC-26 is complete | SEC-26 | todo |
| SEC-35 | n1 before this build ships: the Talaan URL must be `https://` (startup refuses `http://`); set `oidc.authorizedParties` (or confirm `web.keycloak.clientId` is `plm-web`); confirm `PLM_OIDC_TALAAN_CLAIM` is empty or admin-only | SEC-14, SEC-17, SEC-26 | todo |
| SEC-36 | Governed writes without `If-Match` (freeze, members, departments, change-requests, approve/reject): decide whether they take a version; the web callers would need the header | SEC-23 | tested (`TestFreezeRequiresTheProjectVersion`, `TestProposalDecisionRequiresTheProjectVersion`, `TestMemberRemovalRequiresTheMembershipVersion`, `TestDepartmentLeaveRequiresTheParticipationVersion`, `TestCreatesTakeNoVersion`, `tests/if_match_test.go`). Versioned: freeze, approve/reject (project), DELETE member (membership), leave (participation). Unversioned, by design: POST members, POST departments, change-requests. Approval decision and cancel are not covered, see SEC-42 |
| SEC-37 | Second-link refusal is logged only as a 403 and has no alert or admin procedure; add a metric or log alert and a runbook for removing a stale `identity_links` row. A first login by username can still link a new account if an admin creates it before the owner logs in | SEC-14 | partly done (`docs/operations/runbooks/second-link-refusal.md`). Open: a 403 metric or log alert, and the first-login-by-username residual |
| SEC-38 | A panic after the business write commits frees the idempotency key, so a retry re-runs the write; make the write and the key record atomic | SEC-23 | done (handler runs in the same transaction as the key record; `internal/transport/http/idempotency_atomic_test.go`) |
| SEC-39 | Web regression guard: `apps/web` `lifecycleAction` sends `If-Match` and must keep doing so; add a web test that fails when it is dropped (apps/web is owned by another agent) | SEC-23 | tested (`apps/web/app/(app)/actions.test.ts`: every governed action sends the version it is given; creates send none) |
| SEC-40 | Tokens without `azp` are accepted; refuse them once every client is known to set it | SEC-26 | todo |
| SEC-41 | No endpoint removes a stale identity link (SQL only); add an admin endpoint or a runbook with the exact statement, audit and approval | SEC-14, SEC-37 | partly done (`docs/operations/runbooks/identity-link-removal.md` with the exact SQL; no endpoint). Open: approver and the audit row are owner decisions |
| SEC-42 | `POST /v1/approvals/{id}/decision` and `/cancel` take no `If-Match`, though an approval has a `version`. Not in the SEC-36 list; needs the approval's version in the web approval UI (`decideApprovalAction`) | SEC-36 | done (`tests/approval_if_match_test.go`, `apps/web/app/(app)/actions.test.ts`); breaking for API clients |
| SEC-43 | The project `If-Match` on approve/reject is a pre-check: `Decide` commits in its own transaction, so a project change between the check and the decision is not caught. Move the version check into the decision transaction | SEC-36 | done (`Governance.DecideProposal`; `tests/proposal_version_test.go` fails on 0.7.1, passes here) |
| SEC-44 | nginx and API limits key on the address the peer sees. With the LoadBalancer on `externalTrafficPolicy: Cluster` (not set in the chart) that is usually the node, so the nginx limits are shared by everyone behind it. Decide the traffic policy with the n1 owner; the API never trusts forwarded headers | SEC-15 | todo |
| SEC-45 | n1 values (kubernetes-infra, not in this repo): `web.lan.allowFrom` non-empty when `web.lan.enabled`; `networkPolicy.egress.postgres.to` set (the migration Job now needs it too). Owner: infra | SEC-16 | done (set in kubernetes-infra n1 values; confirmed by infra review of #40) |
