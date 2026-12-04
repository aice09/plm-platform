# Data model

The schema lives in `services/api/migrations/` as forward-only SQL files. The current files are `0001_core.sql`, `0002_directory_drift.sql`, `0003_participation_cross_org.sql`, `0004_finance.sql`, `0005_governance_matrix.sql` and `0006_rms.sql`. The migration process is described at the end of this page.

## Entity overview

```mermaid
erDiagram
    projects ||--|| project_origins : "provenance"
    projects ||--o{ project_ownership_history : "ownership periods"
    projects ||--o{ project_members : "memberships"
    project_roles ||--o{ project_members : "role"
    projects ||--o{ approvals : "approval requests"
    projects ||--o{ project_events : "journal"
    project_events ||--|| outbox : "published as"
    projects ||--o{ directory_drift : "drift findings"
    projects ||--o{ project_department_participation : "participation"
```

`identity_links` and `idempotency_keys` have no foreign keys; they are keyed by external identifiers and by subject.

## Tables

| Table | Purpose | Written by | Read by |
|---|---|---|---|
| `projects` | Current project state. Deletes are refused by trigger. | Project repository | Project list, detail, reconciliation |
| `project_origins` | Immutable provenance. Only `approved_at` and `approval_ref` may be filled in once. | Project repository | Project detail, approval projections |
| `project_ownership_history` | Effective-dated owner and primary department periods. One open period per project (unique partial index). | Project repository on create and on owner or department change | Not exposed by the API |
| `project_roles` | Role catalog. Eleven roles seeded by the migration. | Migration only | Membership catalog, authorization |
| `project_members` | Memberships with validity, removal and expiry. Overlapping periods for the same person and role are refused by an exclusion constraint. `sharing_notice_pending` (migration 0009) is set when an external grant ends and cleared when Data Sharing has been told (SHR-1). | Membership repository | Authorization, member lists, point-in-time member lists, Data Sharing notices |
| `project_department_participation` | Participating departments with effective period. | Written by the join and leave endpoints | Project list filter, reconciliation |
| `approvals` | Approval requests and decisions. One pending approval per project and kind, except `membership.external_access`. A decider may not equal the requester (check constraint). | Governance repository | Approval queue and detail |
| `project_events` | Append-only journal, hash-chained per project. Snapshots are stored on project events. | `platform/database` (`Append`) | History, point-in-time reads, integrity check |
| `project_lineage` | Lineage links from approved split, merge and spin-off changes (`SPLIT_FROM`, `MERGED_INTO`, `SPUN_OFF_FROM`). Each names an ancestor, a descendant and the approval that made it. Append-only. | Project repository (lineage store) | Lineage graph |
| `outbox` | One row per journal event, with delivery state and retry data. | `platform/database` (`Append`) | Outbox publisher in the worker |
| `idempotency_keys` | Stored responses for `Idempotency-Key` requests, per subject. | HTTP transport | HTTP transport |
| `identity_links` | Maps `(issuer, subject)` to a Talaan user ID. | OIDC adapter | OIDC adapter |
| `directory_cache` | Declared in the schema as a non-authoritative cache. | No code yet | No code yet |
| `sync_state` | Declared for directory change tracking. | No code yet | No code yet |
| `inbox` | Declared for consumer-side deduplication of inbound messages. | No code yet | No code yet |
| `project_code_counters` | Counter per prefix and year for `PREFIX-YYYY-NNNN` codes. | Code allocator | Code allocator |
| `directory_drift` | Open and resolved drift findings. Unique per kind, department and project while open. | Reconciliation store | Not exposed by the API |
| `rms_resource_requests` | Resource requests with their RMS operation status, idempotency key (the id), and dispatch columns (`attempts`, `next_attempt_at`, `last_error`). Never deleted. | RMS repository | Resource request endpoints, worker dispatch |
| `rms_resources` | Read model of the resources RMS reports for a project. Written only from a succeeded operation or by reconciliation. | RMS repository | Projection endpoint, reconciliation |
| `rms_drift` | Open and resolved RMS reconciliation findings (`missing_in_rms`, `unknown_to_plm`, `state_mismatch`). | Reconciliation store | Not exposed by the API |

Tables marked "No code yet" exist so later work can build on them. They carry no behaviour today. see BACKLOG

## Integrity rules enforced by the database

| Rule | Mechanism |
|---|---|
| Projects, origins, memberships and participation rows are never deleted | `BEFORE DELETE` triggers that raise an error |
| Project code and ID are immutable | `BEFORE UPDATE` trigger on `projects` |
| Provenance is immutable except the first approval | `BEFORE UPDATE` trigger on `project_origins` |
| Journal rows are never updated, deleted or truncated | Triggers on `project_events` |
| Lineage links are never updated, deleted or truncated | Triggers on `project_lineage` |
| Journal rows form a hash chain per project | Insert trigger computes `hash` with `plm_event_hash` over the previous hash and every column, under a per-project advisory lock. `VerifyChain` calls the same function. New rows use `hash_version` 2, a `jsonb_build_array` encoding. Rows from before migration 0007 keep version 1, the older `concat_ws('\|')` encoding over fewer columns. `seq` is drawn under the lock, so it follows chain order (SEC-29). `VerifyChain` catches a change to one row, or to part of a chain, that doesn't recompute every later hash, including a single row relabeled to version 1. It doesn't catch a database owner who rewrites and re-hashes a whole chain; that needs external anchoring (AUD-2, SEC-12) |
| One role per person per project at any instant | Exclusion constraint on `project_members` |
| One open owner period per project | Partial unique index on `project_ownership_history` |
| No self-approval at the database level | Check constraint on `approvals` |
| Only one pending approval per project and kind | Partial unique index on `approvals` |
| Role keys have a safe format | Check constraint on `project_roles.key` |
| Classification values are fixed | Check constraint on `projects.classification` |
| A budget version has its budget's currency | Composite foreign key `(budget_id, currency)` on `project_budget_versions`, unique `(id, currency)` on `project_budgets` (migration 0008, FIN-4) |

Consistency is also checked in application code. For example, the primary department must belong to the owner organization (`project/domain`), and external memberships need a sponsor, expiry and approval reference (`membership/domain`).

## Schema decisions worth knowing

- Identifiers: PLM IDs are UUIDv7 (time-ordered). External identifiers are stored as text (Talaan entry UUIDs).
- Money: budget versions are stored in minor units (integer) with an ISO 4217 currency code. Budget versions and allocation lines are append-only. See [finance](finance.md).
- Point-in-time reads: the project state at time `t` is the snapshot stored on the most recent project event at or before `t`. Membership at `t` is computed from `valid_from`, `valid_until` and removal time.
- The `correction_of` column on `project_events` is reserved for correction events. No code writes it yet. see BACKLOG

## Migration process

1. Each file in `services/api/migrations/` is embedded in the binary with `go:embed`.
2. `plm migrate` takes a PostgreSQL advisory lock with a fixed ID, creates `schema_migrations` if needed and applies each file whose version (file name without `.sql`) is not recorded. Each file runs in its own transaction together with its `schema_migrations` row.
3. The lock makes concurrent runs (for example a Job and a second pod) safe. Reruns apply nothing.
4. Files are forward-only. Never edit an applied migration; add a new file. The header of `0001_core.sql` says so.
5. CI applies the migrations twice and compares schema dumps (job `migrations` in `.github/workflows/ci.yml`).
6. In the cluster, the chart runs `plm migrate` as a Helm `pre-install,pre-upgrade` hook and an Argo CD `PreSync` hook. See [Helm chart](../deployment/helm.md).

Rollback does not reverse migrations. See [Rollback](../deployment/rollback.md) and [Migration failure](../operations/runbooks/migration-failure.md).
