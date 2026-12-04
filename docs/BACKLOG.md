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
| WEB-2 | Live login check: chunked session cookies, concurrent token refresh against the realm's refresh-token rotation, deep-link `callbackUrl` (same-origin only) | WEB-1, OPS-3 | todo | Manual login on n1, then a Playwright test |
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
| FIN-4 | Database backstop: a budget version's currency must equal its budget's (composite FK on `(budget_id, currency)`); the domain already enforces it | FIN-1 | todo |
| RMS-1 | RMS port, contract, mock; project-linked resource requests | GOV-1 | tested | `services/api/tests/rms_test.go` (requests, authorization, quota refusal, inactive project, 503 without RMS); contract in `architecture/integrations.md`; ADR-0016 |
| RMS-2 | Asynchronous operation tracking, resource projections, reconciliation | RMS-1 | tested | `services/api/tests/rms_test.go` (lifecycle to SUCCEEDED and FAILED, idempotent retry, lost response, drift); `internal/rms/domain` unit tests |
| TRF-1 | Project Transfer Request: impact assessment, approval matrix, disposition plan (TRANSFER/RETAIN/DECOMMISSION) | GOV-2, RMS-1, FIN-2 | todo |
| TRF-2 | Durable transfer execution: steps, retries, compensation, manual recovery, reconciliation | TRF-1 | todo |
| SHR-1 | Data Sharing port, external grant revalidation on transfer and expiry | MEM-2 | todo |
| LIN-1 | Split, merge, spin-off relationships with lineage graph | GOV-1 | todo |
| CLS-1 | Closure checklist (deliverables, commitments, resources, grants, retention) before CLOSE | RMS-1 | todo |
| AUD-2 | Anchor journal chain heads outside the database | AUD-1 | todo |
| AUD-3 | Retention and legal-hold rules (owner decision), permission-controlled export | AUD-1 | todo |
| ORG-3 | Event-driven directory sync when Talaan offers a scoped change feed | ORG-2 | todo |
| OPS-2 | CNPG backups to object storage and a tested restore (**needs owner approval** for a bucket and user) | OPS-3 | todo (owner) |
| OPS-4 | SLOs, Grafana dashboard, load test | OPS-3 | implemented (SLO rules, burn-rate alerts, dashboard; load test todo) |
| OPS-5 | Public exposure via the tunnel (**owner decision**) | OPS-3 | todo (owner) |
| DOC-2 | Documentation hosting decision (private repo: Pages unavailable on the plan; Backstage TechDocs?) | DOC-1 | todo (owner) |
| SEC-1 | Threat model: transfer, ownership change, role escalation, cross-organization exposure | TRF-1 | todo |
