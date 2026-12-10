# Security

This page describes the security controls implemented in the repository and the gaps that remain. Threats and controls are reviewed against specification section 20.

## Authentication

- Every `/v1` endpoint requires `Authorization: Bearer <token>`. A missing or malformed header returns `401` with `WWW-Authenticate: Bearer realm="plm"`.
- Tokens are verified by the OIDC library: signature (from the issuer's keys), issuer, audience and expiry. Any failure returns `401` with the message `invalid token`, without details.
- The admin server (`/livez`, `/readyz`, `/metrics`) has no authentication. It listens on a separate port (`PLM_ADMIN_ADDR`) that the chart exposes only to the monitoring namespace. Keep it off public ingress.
- PLM does not store passwords. Keycloak authenticates users.

## Subject identity

- A subject is a Talaan user, not a Keycloak account. See [Configuration](../getting-started/configuration.md), section "Subject mapping".
- Directory state (active flag, relationship, department) is read from the directory on every request. The Talaan HTTP client caches its lookups for `CacheTTL` (default one minute), so a directory change can take up to that long to apply. Token claims for organization and department are not used.
- Inactive users are refused by project creation and by project listing.

## Authorization

Authorization is enforced in the backend (`internal/authz`). Hiding UI controls is not a control.

### Platform roles

Realm roles from Keycloak. The API honours only the four names on its allowlist (`KnownPlatformRoles`, `internal/identity/subject.go`). Any other realm role, including a new `plm-*` role, is ignored until it is added to the allowlist:

| Role | Effect |
|---|---|
| `plm-auditor` | Read access to all projects and their history; integrity checks; sees the whole approval queue when `INTERNAL` (an external auditor reads only where the project allows external reads) |
| `plm-admin` | Read access to all projects, like the auditor; integrity checks; may place a governance freeze; administers catalogs, roles, approval policies and organization owners. Cannot change project data, manage members or decide approvals |
| `plm-approver` | Decides approvals and starts or returns a proposal review, only as an active internal user, without project membership (see Separation of duties); may place a governance freeze. The default policy of every kind is one decision by `plm-approver`, until an administrator stores a different policy |
| `plm-security` | A decider in approval policy steps, for the kinds whose policy names it (the decision roles are `plm-approver` and `plm-security`). Sees approvals of its own step role. Cannot place a freeze |

Approvers and admins do not gain project write permissions. Approval decisions are made through the approval queue. The directory search endpoint is available to any internal user, not to a platform role. The organization and department lists are open to internal users; any other caller sees only its own organization (SEC-18).

### Project roles

Project roles come from the role catalog (`project_roles`). Each role lists permissions. The authorizer checks the permission for each request:

| Permission | Granted to (seeded roles) |
|---|---|
| `project.read` | all project roles, including `external_collaborator` |
| `project.update` | sponsor, owner, manager, admin |
| `project.lifecycle` | sponsor, owner, manager |
| `members.read` | sponsor, owner, manager, technical lead, admin, contributor, security reviewer, data steward, auditor |
| `members.manage` | owner, manager, admin |
| `history.read` | sponsor, owner, manager, technical lead, admin, finance reviewer, security reviewer, data steward, auditor |
| `history.export` | owner, auditor (no export endpoint exists yet) |
| `governance.request` | sponsor, owner, manager |
| `finance.read`, `finance.request`, `resources.read`, `resources.request`, `departments.manage` | Used by the finance, resource request (RMS) and department participation endpoints. Of these, only `resources.read` may appear in an external-allowed role |

Responsibilities held directly on the project record (sponsor, manager, technical lead) add the matching role for that person.

### Attribute rules

- An external subject (relationship other than `INTERNAL`) gets only roles marked `external_allowed`, which is `external_collaborator` in the seed data.
- An external subject gets no access to `RESTRICTED` projects. The rule applies to single-project reads and to the project list, which keeps only the projects the caller may read.
- Terminal projects (closed, archived, rejected, cancelled, split, merged) keep only read permissions for everyone.
- A governance freeze blocks sensitive changes (responsibilities, classification, ownership, closure). Hold and suspend remain allowed.

### Membership grants

Granting a project role (`POST /v1/projects/{ref}/members`, and an approved external access when it executes) is limited by the granting person's rights on that project. These rules are enforced by `authz.CanGrant`:

- The granter must hold `members.manage` on the project (an owner, manager or admin by role).
- Nobody grants a role to themselves. A self-grant returns `403`.
- Only a holder of the `owner` role grants `owner`. Other granters get `403` for `owner`.
- A granter may grant only a role whose permissions they hold on that project. Otherwise the grant returns `403`, and the message names the first permission they lack.

The rules run twice for an external access. The request is checked when it is made. The approval then executes against the requester's rights at the time of the decision, so a requester who lost `members.manage` or a permission in the meantime gets no membership, and the approval stays `PENDING`. Platform roles (`plm-admin`, `plm-auditor`) give read access only and do not grant membership rights, so they cannot grant roles.

Handing over a responsibility (`POST /v1/projects/{ref}/responsibilities`: sponsor, manager or technical lead) confers that catalog role on the person named, so the same rules apply to it.

### External grant revalidation (SHR-1)

An external grant is checked again when its project's external grants are revalidated: after another external grant of the project expires, and on project transfer (TRF-1). The grant ends, with its rule as the reason, when its role is no longer external-allowed or carries a permission beyond `ExternalPermissions` (SEC-13, SEC-28), when the project is RESTRICTED, when the grantee or the sponsor is no longer active, or when the requester no longer holds the rights the grant needs (SEC-2). Each ended grant is journaled as `member_revoked` and owes Data Sharing a notice. The rules and their order are in [Integrations](integrations.md#external-grant-revalidation). A dependency that cannot answer ends nothing.

### Not found, not forbidden

When a caller has no read permission on a project, the API returns `404` with `project not found`, so the existence of another project is not revealed. Subresources (members, history, events) use the same rule. Writes without a permission on a readable project return `403`.

## Separation of duties

- The initiator cannot approve a change they initiated.
- The requester of an approval cannot decide it.
- The subject of a membership or external-access change (the `user_id` in its payload) cannot decide it, even if the directory later records them as internal.
- The initiator of a project cannot start or return its review. The check uses the initiator recorded at creation.
- Every governance decision and project review (`authz.CanDecideApproval`) requires an active `INTERNAL` decider holding the step's role. Platform decision roles need no project membership. An external identity holding `plm-approver` is refused with `403`, whatever its project roles.
- Visibility of approvals (`authz.PlatformView`): an active `INTERNAL` approver, auditor, or holder of the current step's role sees the queue and the detail of every project. Anyone else sees an approval only as a member who can read its project, so a `RESTRICTED` project stays hidden from external identities. Hidden approvals return `404` on the detail and are left out of the queue. A project filter naming a project the caller cannot see returns `404`, the same `404` as for a project that does not exist. Only an active internal approver or auditor may filter by any project (SEC-30).
- An external auditor reads approvals only where the project allows external reads (the auditor's read access does not extend to `RESTRICTED` projects).
- The database refuses an approval whose decider equals its requester.
- Only the requester may cancel a pending approval.

## Data protection in requests

| Control | Behaviour |
|---|---|
| Unknown JSON fields | Refused with `422`, so clients cannot set protected fields such as `status` |
| Body size | Limited to 1 MiB |
| Identifiers | Parsed as UUIDs; invalid values return `404` or `422` |
| Idempotency | `Idempotency-Key` (up to 128 characters) replays the stored response for the same subject, key and request. Reusing a key with a different body returns `422`. |
| Concurrency | `If-Match` carries the project version and is required on `PATCH`, lifecycle actions and responsibility changes. A missing header returns `428`, `0` returns `422`, a mismatch returns `412`. |
| Response headers | `X-Correlation-ID`, `X-Content-Type-Options: nosniff`, `Cache-Control: no-store` |
| Server errors | Return `500` with the message `internal error; quote the correlation id when reporting it`. Details go to the log only. |

## Audit and integrity

- Every material change writes an event to `project_events` in the same transaction as the state change.
- Each event row stores a hash computed over its identifiers, actor, timestamps, reason, approval reference and payload, chained to the previous event of the same project.
- Triggers prevent updates, deletes and truncation of events, and prevent deletes of projects, origins, memberships and participation rows.
- `GET /v1/projects/{ref}/integrity` (auditor or admin) recomputes the chain and reports the first broken event.
- Corrections are not yet implemented; history is never edited. see BACKLOG

Reads are not audited. Specification section 20 item 11 requires auditing of sensitive reads and exports. see BACKLOG

## Secrets

- The chart references existing Kubernetes Secrets by name and never creates them. See [Configuration and secrets](../deployment/configuration-and-secrets.md).
- Secrets used: database connection string, outbox signing key, Talaan password. The web-related secrets are not used by this repository's API.
- `.gitignore` excludes environment files, private keys, kubeconfig files and local values overrides.
- The CI database credentials are throwaway values for ephemeral CI services only.

## Network

The chart enables a default-deny NetworkPolicy for each component. Ingress to the API comes from web pods and from explicitly listed peers; admin ports are reachable only from the monitoring namespace. Egress is blocked except for DNS and the destinations listed in the values file. See [Helm chart](../deployment/helm.md).

## Supply chain

- Container images are built with `-trimpath`, run as UID 65532 on a distroless base, and are signed by digest with cosign in the release workflow.
- CI runs `govulncheck`, `gitleaks`, Trivy filesystem and image scans, and `go mod verify`.
- Third-party GitHub Actions are pinned to commit SHAs.

## Known gaps

| Gap | Reference |
|---|---|
| Rate limits are per subject for authenticated requests and per client address for the others (SEC-15). Abuse controls beyond that are open: repeated `closure_refused` events (CLS-6), and the address the limits see behind a shared peer address (SEC-44) | see BACKLOG |
| The API sets no CORS or CSP configuration. The web frontend's headers and CSRF handling are not verified in these pages. | see BACKLOG |
| No break-glass elevation, no time-bound roles and no audited exports. Reads are not audited (see Audit and integrity). The emergency procedure in [Break-glass access](../operations/runbooks/break-glass.md) uses only the existing `plm-admin` role | see BACKLOG (SEC-24) |
| No policy engine; permissions are coded in `internal/authz` | see BACKLOG |
| Threat model open items (for example T-43, break-glass) | see [Threat model](https://github.com/aice09/plm-platform/blob/main/docs/architecture/threat-model.md) and BACKLOG |
