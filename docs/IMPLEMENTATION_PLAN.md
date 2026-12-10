# Implementation plan

Vertical slices in the order of spec §23. Status per item is tracked in the [backlog](https://github.com/aice09/plm-platform/blob/main/docs/BACKLOG.md); this
page states the plan and what each phase must prove before the next starts.

| Phase | Scope | Exit criteria | State |
|---|---|---|---|
| 0. Foundation | Repository, Go module, migrations, CI, Helm chart, docs site, architecture test | CI green on `main`; chart lints and validates | Done in code; CI being made green |
| 1. Core project | Project aggregate and lifecycle, provenance, ownership history, journal and outbox, API with ETags and idempotency | Acceptance 1, 2, 6, 12, 15, 16, 19, 20, 21 by integration tests | Tested |
| 2. Identity and directory | Keycloak JWT validation, Talaan adapter, identity links, reconciliation | Acceptance 13, 22; contract test against live Talaan | Tested (contract test opt-in) |
| 3. Membership and participation | Roles, effective dates, external collaborators with approval and expiry, participating departments | Acceptance 3, 4, 5, 14, 23 | Tested |
| 4. Governance | Approvals with separation of duties, change requests, freeze | Acceptance 2, 8 | Tested (one step per kind) |
| 5. Web | Projects, members, history, approvals, governance views | Lint, typecheck, unit tests, build; live login | Built and unit-tested; live login pending |
| 6. First deployment | n1 namespace `plm` via Argo CD: DB, realm, secrets, chart | Health, migrations, login, Talaan, API, UI, metrics, traces | Database, realm and secrets deployed; application pending the first release |
| 7. Next phases | Approval matrix, finance, RMS, transfers, lineage, closure checklist, backups, SLOs | Per backlog item | Not started |

## Sequencing rules

- A slice is complete only when its acceptance criteria pass in CI, not when the code exists.
- Deployment follows a tagged release with immutable image digests; nothing deploys from a branch.
- Owner decisions (classification taxonomy, backup bucket, public exposure, docs hosting) are requested
  when the phase that needs them starts. They are listed in the backlog as `todo (owner)`.
