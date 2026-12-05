# Threat model (SEC-1)

Static review of `main` at `d0772df`, plus the then-open PRs #22 (approval matrix, admin API) and #24 (RMS),
dated 2026-12-05. No active testing. Evidence tags: **[V path:line]** verified by reading the code at that
ref; **[A]** an assumption about something outside the repository (Keycloak realm, Talaan ACLs, deployed
values, cluster admission, database role ownership); **[Doc]** taken from documentation only. Paths are
relative to the repository root. Line numbers refer to the reviewed commit and will drift.

This page does not certify the system as secure. It lists the threats, the controls that exist, and the
gaps, with backlog items for each gap.

## Verified findings

None of these is reachable without authentication.

- **F-1 (Medium). A project manager can grant any role, including `owner`, to anyone, including
  themselves.** `membership/application/service.go` `Add` checks only that the role key exists;
  `membership/domain/membership.go` checks only the external-access rules. There is no ceiling on the granted
  role's permissions and no refusal of self-grants. The gain today is small (`owner` adds `history.export`,
  which has no endpoint yet), but any later owner-gated rule, including project transfer, would inherit the gap.
  Fix: SEC-2.
- **F-2 (Medium). The journal hash does not cover every column.** The trigger in `migrations/0001_core.sql` and
  `VerifyChain` in `platform/database/journal.go` hash id, project, aggregate, type, actor, occurred_at,
  reason, approval_ref and payload, but not `effective_at`, `snapshot`, `schema_version`, `correlation_id`,
  `causation_id` or `correction_of`. Someone able to bypass the append-only triggers (database-owner access)
  could change those columns without `GET /integrity` noticing. This is a detection gap, not a remote path.
  The encoding is weak too: both hash `concat_ws('|', …)`. The `|` separator isn't escaped, so text can move
  between `reason`, `approval_ref` and `payload` without changing the hash, and `concat_ws` skips NULLs, so
  field positions are ambiguous. Fix: SEC-6 (a canonical `jsonb_build_array(...)::text` encoding over every
  column, a `hash_version` with old rows kept on v1, one shared SQL function used by both the trigger and
  `VerifyChain`, and tamper tests including the `|` shift), and SEC-7.
- **F-3 (Medium, conditional). Approval decisions and the approval queue ignore relationship and
  classification.** `authz.CanDecideApproval` checks only that the subject is active and holds the platform
  role; `governance` `Decide` and `List` don't check project readability. An external identity that held the
  `plm-approver` realm role could decide approvals in any organization and read RESTRICTED payloads. Whether
  an external identity can get that role depends on Keycloak administration [A]. Fix: SEC-3.

Documentation drift found during the review (fixed by SEC-25): `security.md` says the project list ignores the
RESTRICTED rule (the code applies it per item), and that directory state is read on every request (Talaan
lookups are cached for 60 s); ADR-0012 says DEP-2 isn't done (it is).

## Assets and actors

| Asset | Where it lives |
|---|---|
| Projects, membership, responsibilities | `project_*`, `project_members` |
| Approvals, decisions, policies | `approvals`, `approval_decisions`, `approval_policies` |
| Journal, outbox, admin audit | `project_events` (hash chain), `outbox`, `admin_audit` |
| Role and classification catalogs | `project_roles`, `classifications`, `project_types` |
| Directory data (names, usernames; no e-mail since SEC-18) | Talaan, cached in the API process |
| Identity links | `identity_links (issuer, subject → talaan_user_id)` |
| Session tokens | Encrypted Auth.js JWT cookie |
| Secrets | `AUTH_SECRET`, `AUTH_KEYCLOAK_SECRET`, `PLM_DATABASE_URL` (shared by the migration Job and the API), `PLM_OUTBOX_SIGNING_SECRET`, `PLM_TALAAN_PASSWORD` |
| Release artifacts | GHCR images and chart, cosign keyless signatures by digest |

Actors: an anonymous host on the LAN; internal users (sponsor, owner, manager, contributor, technical lead);
external collaborators (`project.read` only); the platform roles `plm-approver`, `plm-auditor` and `plm-admin`;
Keycloak and Talaan administrators; the database owner; cluster operators; CI and release maintainers.

## Data flow and trust boundaries

1. Browser → LAN → nginx TLS sidecar on :8443 (LoadBalancer 10.20.20.228, TLS 1.2+, HSTS) → Next.js on :3000.
2. `apps/web/proxy.ts` gates every page and sets a per-request CSP nonce; access tokens stay server-side.
3. Next.js → API on :8080 with a bearer token. The API verifies it against Keycloak JWKS (audience `plm-api`),
   maps the subject through `identity_links` or a Talaan lookup, and reads active state, relationship and
   department from Talaan.
4. API and worker → PostgreSQL. The migration Job uses the same secret.
5. API → Talaan search API with Basic auth (read-only account, ADR-0005).
6. Worker → webhook subscribers, signed with HMAC-SHA256.
7. Admin port :9090 (`/livez`, `/readyz`, `/metrics`), unauthenticated, reachable only from the monitoring
   namespace.

Boundaries: B1 LAN and edge; B2 browser and session; B3 web → API and authentication; B4 project
authorization; B5 governance and approvals; B6 cross-organization and external exposure; B7 project transfer
(not built); B8 data integrity and audit; B9 outbox and webhooks; B10 secrets and chart; B11 supply chain.

## Threats

Residual is the risk with today's controls.

### B1 LAN and edge

| ID | Threat | Existing control | Residual | Recommended control |
|---|---|---|---|---|
| T-01 | Downgrade or plaintext on the LAN | TLS 1.2+ only, no plaintext listener [V `_helpers.tpl`] | Low | Keep. HSTS doesn't apply to IP hosts, so don't count it. |
| T-02 | Brute force or scraping of sign-in, directory search and approvals | None: no rate limiting [V `security.md`] | Medium | Rate limits in nginx and per subject in the API (SEC-15). |
| T-03 | Any source reaches the web pod if `web.lan.allowFrom` is empty | The LAN rule has no `from` when `allowFrom` is empty [V `networkpolicy.yaml`]; n1 values set 10.20.20.0/24 [A] | Medium | Make `allowFrom` required when LAN is enabled (SEC-16). |
| T-04 | Migration Job egress is unrestricted, with the database URL | No NetworkPolicy selects `component: migrate` [V] | Low | Policy for the Job: DNS and Postgres only (SEC-16). |
| T-05 | Metrics on the unauthenticated admin port | Port 9090 limited to the monitoring namespace [V] | Low | Keep. |

### B2 Browser and session

| ID | Threat | Existing control | Residual | Recommended control |
|---|---|---|---|---|
| T-06 | Stolen session cookie (it holds the refresh token) | Encrypted JWT; tokens not sent to the browser; `__Host-` prefix, HttpOnly, Secure and SameSite=Lax over https [V `auth.ts`, `lib/auth/cookies.ts`, `lib/auth/session.ts`] | Medium | Refreshed refresh token stored on each refresh, forced sign-in on refresh failure (SEC-19); reuse detection in Keycloak's refresh-token rotation setting [A]; maximum session age; `AUTH_SECRET` rotation runbook (SEC-22). |
| T-07 | Sign-out leaves the Keycloak session alive, so sign-in is silent again | RP-initiated logout to the discovered `end_session_endpoint` with `id_token_hint`; local sign-out only when discovery fails or `AUTH_URL` is unset [V `app/signin/actions.ts`, `lib/auth/logout.ts`] | Low | Keycloak must list the app origin as a valid post-logout redirect URI for `plm-web` (SEC-19). |
| T-08 | Cross-site POST to server actions | Next.js origin check [A]; CSP `form-action` [V `proxy.ts`] | Low | CI test with a cross-origin POST. |
| T-09 | XSS | Nonce CSP with `strict-dynamic`, `frame-ancestors 'none'` [V `proxy.ts`] | Low | Drop `style-src 'unsafe-inline'` if possible. |

### B3 Web → API and authentication

| ID | Threat | Existing control | Residual | Recommended control |
|---|---|---|---|---|
| T-10 | Forged, wrong-audience or wrong-algorithm token | go-oidc verifier, audience check, RS/ES/PS256 only [V `identity/adapters/oidc/oidc.go`] | Low | Add an `azp` check; confirm the audience mapper in the realm export (SEC-26). |
| T-11 | A new Keycloak account reusing a `preferred_username` inherits that Talaan identity | First-come lookup by `uid`, then linked [V `oidc.go`]; realm forbids self-registration and username edits [A] | Medium | Map only by an immutable claim; no username lookup after first link; alert on a second link (SEC-14). |
| T-12 | A user-editable trusted claim allows impersonation | `PLM_OIDC_TALAAN_CLAIM` is empty by default [V `values.yaml`] | Low (High if enabled carelessly) | Keep empty until the attribute is admin-only (SEC-14). |
| T-13 | Any realm role starting with `plm-` is trusted | Prefix match [V `oidc.go`] | Low | Allowlist of platform roles (SEC-14). |
| T-14 | Deactivation lag | Talaan inactive is refused; 60 s cache [V `authz.go`, `talaan.go`] | Low | Document the lag (access-token lifetime + 60 s) (SEC-25). |
| T-15 | An idempotency key stays in progress forever after a panic | Key deleted only on status ≥ 500 [V `transport/http/server.go`] | Low | Delete in a `defer` on panic (SEC-23). |
| T-16 | Internals in error bodies | Generic 500 text [V `server.go`] | Low | Keep. |

### B4 Project authorization

| ID | Threat | Existing control | Residual | Recommended control |
|---|---|---|---|---|
| T-17 | Manager grants `owner` to self or others (F-1) | None [V] | Medium; High once owner-gated rules exist | Role ceiling, only owners grant `owner`, no self-grant (SEC-2). |
| T-18 | RESTRICTED leaks through the list | Applied per item [V `project/application/service.go`] | Low | Fix the doc; test that list and detail agree (SEC-25). |
| T-19 | Project enumeration | 404 for unreadable projects [V] | Low | Keep. |
| T-20 | Changes after close or during freeze | Terminal read-only; freeze guard [V] | Low | Keep. |
| T-21 | Access after an external collaborator's expiry | SQL filter on `valid_until`; worker sweep [V] | Low | Keep. |
| T-22 | Lost update when `If-Match` is omitted | Version 0 skips the check [V] | Low | Require `If-Match` (428) on governed writes (SEC-23). |

### B5 Governance and approvals

| ID | Threat | Existing control | Residual | Recommended control |
|---|---|---|---|---|
| T-23 | External identity with `plm-approver` decides; approvers see the whole queue (F-3) | Active and role check, SoD by user id [V `authz.go`, `governance/application/service.go`] | Medium (conditional) | Require INTERNAL and project readability (SEC-3). |
| T-24 | The subject of a membership change decides it | SoD excludes only requester and initiator [V] | Medium | Exclude the change's subject (SEC-3). |
| T-25 | Approval payloads (amounts, user ids) visible across organizations | Unfiltered queue [V] | Medium | Scope queue rows to readable projects (SEC-3). |
| T-26 | Admin routes a step to `plm-auditor`, or to a role nobody holds | Regex check only [V PR #22] | Medium | Decider-role allowlist (SEC-11, required before #22 merged). |
| T-27 | One admin changes policy with no second approver | Audited [V PR #22] | Medium | Dual control (SEC-12). Interim: `plm-admin` held by the owner only. |
| T-28 | Custom external-allowed role carries management permissions | Permission names validated only [V PR #22] | Medium | Allowlist for external-allowed roles (SEC-13, required before #22 merged). |
| T-29 | Role catalog changes apply after a 30 s, per-process cache | TTL 30 s [V `bootstrap.go`] | Low | Document; one replica until the catalog is versioned [A]. |

### B6 Cross-organization and external exposure

| ID | Threat | Existing control | Residual | Recommended control |
|---|---|---|---|---|
| T-30 | Another organization's department joins with no say from that organization | Approval required (ADR-0012); decider not organization-scoped [V] | Medium | Receiving organization's owner decides (SEC-9). |
| T-31 | Enumeration of people and email with a 2-character directory query | `q` ≥ 2 [V `handlers.go`]; all matches fetched before the limit [V `talaan.go`] | Medium | Minimum 3 characters, size limit, drop `mail`, rate limit, audit (SEC-18). Done: 3 characters, 20 results, no `mail` fetched or matched, searches logged by actor and length. Residual: the Talaan search has no size parameter, so all matches are fetched before the cap. |
| T-32 | External subjects list all organizations and departments | No subject filter [V `handlers.go`] | Low | Restrict (SEC-18). Done: non-internal callers see their own organization and its departments only. |
| T-33 | Talaan Basic-auth password over plaintext if the URL is `http://` | Presence check only [V `config/config.go`] | Medium if http is used [A] | Require `https://` (SEC-17). |

### B7 Project transfer (not built)

| ID | Threat | Existing control | Residual | Recommended control |
|---|---|---|---|---|
| T-34 | Ownership changes on any non-empty `ApprovalRef` | Domain checks only that it's non-empty [V `project/domain/project.go`]; no caller yet | High when wired as is | Executor takes the approval aggregate and verifies kind, status, project, payload, version, single use (SEC-4). |
| T-35 | Transfer to an inactive organization or a dissolved or foreign department | Non-empty and same-organization checks only [V] | Medium | Revalidate against the directory at execution (SEC-4). |
| T-36 | Old and new owners don't both approve (spec §11.6) | SoD excludes only requester and initiator [V] | High | Two owner decisions, requester excluded (SEC-5). |
| T-37 | RMS executes ownership change with a broad identity; partial failure | Mock only [V PR #24] | High | Scoped RMS identity, per-step idempotency, reconcile before COMPLETED (SEC-10). |
| T-38 | Transfer packet exposed to the receiving organization | No read audit | Medium | Classification check; audit reads (SEC-8). |

### B8 Data integrity and audit

| ID | Threat | Existing control | Residual | Recommended control |
|---|---|---|---|---|
| T-39 | Undetected change to unhashed journal columns (F-2) | Partial hash [V] | Medium | Hash every column, with `hash_version` (SEC-6). |
| T-40 | The API's database role can disable triggers; it shares the migration secret | One secret for both [V `_helpers.tpl`, `migration-job.yaml`]; table ownership [A] | High for a stolen database credential; Medium overall | Migrator and app roles with separate secrets (SEC-7). |
| T-41 | `admin_audit` has no hash chain or external anchor | Append-only triggers [V PR #22] | Medium | Hash chain and anchoring (SEC-12, AUD-2). |
| T-42 | Reads and exports aren't audited (spec §20.11) | None [V] | Medium | Access audit (SEC-8). |
| T-43 | No break-glass procedure (spec §20.16) | None [V] | Medium | Time-bound, approved, audited elevation (SEC-24). |
| T-44 | Changes without attribution | Actor on each event; `decided_by` on decisions [V] | Low | Keep. |

### B9 Outbox and webhooks

| ID | Threat | Existing control | Residual | Recommended control |
|---|---|---|---|---|
| T-45 | Single HMAC key with no key id | ADR-0003 [V] | Low to Medium | Key id header and dual-key window (SEC-21). |
| T-46 | Project data sent to subscriber URLs | Full payload [V `journal.go`] | Low | Minimize fields per subscriber. |

### B10 Secrets and chart

| ID | Threat | Existing control | Residual | Recommended control |
|---|---|---|---|---|
| T-47 | Credentials committed to git | Pattern scan found none; the chart references Secrets but creates none [V] | Low | Keep gitleaks in CI. |
| T-48 | Manual rotation; pods don't restart on Secret change | Documented manual restart [V] | Medium | External Secrets, checksum restarts, runbooks (SEC-22). |
| T-49 | Secrets in environment variables | `secretKeyRef` [V] | Low | Restrict exec and pod read in the namespace [A]. |
| T-50 | Container escalation | Non-root, read-only root, drop ALL, seccomp, no token automount [V] | Low | Keep. |

### B11 Supply chain

| ID | Threat | Existing control | Residual | Recommended control |
|---|---|---|---|---|
| T-51 | A node-local image with the release tag runs instead of the release | `IfNotPresent`, tag defaults to `appVersion` [V]; images are imported by hand on homepc05 [A] | High (conditional) | Deploy by digest only; verify cosign on import (SEC-20). n1 already deploys by digest. |
| T-52 | Unsigned or foreign image admitted | Keyless signing [V `release.yml`]; no admission verification [A] | High | Admission policy requiring the release signature (SEC-20). |
| T-53 | Mutable base images | `FROM` by tag [V Dockerfiles] | Medium | Pin by digest (SEC-20). |
| T-54 | CI compromise | Actions pinned by SHA; `id-token: write` at workflow scope [V] | Low | Move `id-token` to the signing jobs (SEC-27). |
| T-55 | Export uses `GITHUB_TOKEN` as the registry password | Manual trigger, read scopes [V] | Low | Read-only scoped token (SEC-27). |
| T-56 | A stale synced directory keeps a deactivated or moved user's access until the next sync (ADR-0021) | Planned: sync at most every 15 minutes, stale-sync alert, sync now | Medium | ORG-4. |
| T-57 | LDAP bind password leaks from the database, a dump or the audit log (ADR-0021) | Implemented (ORG-4 step B): write-only field, AES-256-GCM under `PLM_SECRETS_KEY` from its own Secret, ciphertext only in the database, redacted audit (`set` or `unchanged`), no password in any response; tests in `tests/directory_source_test.go`. Residual: the key Secret must be backed up apart from the database (operator duty, see the configuration docs). | High | ORG-4. |

## Attack paths

- **AP-1** A manager adds themselves as `owner` (T-17). Trivial; small impact until owner-gated rules exist.
- **AP-2** A new Keycloak account reuses an existing Talaan `uid` and inherits that person's access (T-11). Depends on realm settings [A].
- **AP-3** A holder of the database secret disables the append-only triggers, edits `effective_at` or `snapshot`, and the integrity check still passes (F-2, T-39, T-40).
- **AP-4** A realm-role mistake gives an external identity `plm-approver` across all organizations (F-3).
- **AP-5** A hand-imported image under the release tag runs with the API's database secret (T-51, T-52).

## Compensating controls while items are open

- Keep PLM LAN-only with an explicit `allowFrom`.
- Don't give `plm-approver`, `plm-admin` or `plm-auditor` to any external identity; review realm role assignments.
- Until SEC-2 lands, review `project_members` rows with `role_key = 'owner'` by hand.
- Deploy by digest and verify cosign on import; record digests in GitOps.
- Keep mock modes off (`PLM_ALLOW_MOCKS` unset) in deployed environments.
- No shared operator shell holding the database URL.

## Not checked

The Keycloak realm, Talaan ACLs, deployed GitOps values, cluster admission and PodSecurity, node image state,
database role ownership, the content of `ci.yml`, and PR #24 in full. The secret scan was a pattern search, not
gitleaks. The backlog items SEC-2 to SEC-27 are listed in [Backlog](../BACKLOG.md).
