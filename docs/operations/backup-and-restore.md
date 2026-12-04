# Backup and restore

!!! warning "Not implemented yet"
    The repository contains no backup job, no restore procedure with tested runbooks, and no restore validation. Backups are the responsibility of the PostgreSQL service in the target environment. The steps below use only mechanisms the application provides. Operational backup configuration must be documented by the platform owner. see BACKLOG

## What must be backed up

PLM keeps everything it owns in one PostgreSQL database. Restoring PLM means restoring that database.

| Data | Location | Notes |
|---|---|---|
| Projects, provenance, memberships, approvals | Tables `projects`, `project_origins`, `project_members`, `approvals`, and others (see [Data model](../architecture/data-model.md)) | Authoritative PLM state |
| Journal and snapshots | `project_events` | Hash-chained; the integrity endpoint checks it |
| Outbox state | `outbox` | Includes delivery status. Taken with the same snapshot as the state, so state and events stay consistent. |
| Identity links | `identity_links` | Re-creatable from the directory on next login, but the first-writer mapping would be re-decided |
| Reconciliation findings | `directory_drift` | Re-created by the next reconciliation |
| Resource requests and projections | `rms_resource_requests`, `rms_resources` | Business records, not re-created. Restore with the database; RMS remains authoritative for allocations, and the next RMS reconciliation compares the two. |
| RMS reconciliation findings | `rms_drift` | Re-created by the next RMS reconciliation |

Everything else is configuration: the chart, the environment values and the Secrets. Those are recovered from Git (chart and values), the secret store (Secrets) and the image registry (images by digest). Talaan and Keycloak are external systems with their own recovery.

## Consistency

- A single database snapshot is the unit of recovery. Restoring tables from different points in time can break the hash chain or the outbox state.
- Replication is not backup. Keep a copy that can be restored to a point before a bad change.

## Restore procedure (outline)

The following is the order the application requires. The database-side steps depend on the PostgreSQL platform, which is outside this repository.

1. Stop writes: scale the API and worker to zero replicas through the GitOps values, or pause the sync. Record the state first.
2. Restore the database to a new instance or after an approved wipe. This is a destructive, production-impacting action and needs explicit approval.
3. Confirm the target has the extension `btree_gist` or that the role can create it.
4. Run the migrations: `plm migrate` (the migration Job, or `go run ./cmd/plm migrate` from a checkout). Migrations applied before the backup are skipped; migrations missing from the backup are applied. Check the result in `schema_migrations`.
5. Start the API and worker. Confirm `GET /readyz` returns `ready`.
6. Spot-check integrity with an auditor token: `GET /v1/projects/{ref}/integrity` should report `"intact": true` for sampled projects.
7. Review outbox state. Events that were pending in the snapshot will be delivered again. Subscribers must treat events as at-least-once. Events delivered after the snapshot but before the failure are not in the restored data; they must be reconciled by the owner of the subscriber system.
8. Reconciliation runs every 15 minutes and rebuilds drift findings.

## Verification

| Check | How |
|---|---|
| Migrations current | `SELECT version, applied_at FROM schema_migrations ORDER BY version;` (read-only) |
| Journal intact | `GET /v1/projects/{ref}/integrity` as an auditor |
| Outbox healthy | `plm_outbox_pending` and `plm_outbox_oldest_pending_seconds` return to normal |
| API ready | `GET /readyz` returns `ready` |

No automated restore test exists in CI. The `migrations` CI job tests only that migrations apply twice cleanly. see BACKLOG

## Retention of journal data

The specification (section 28) lists retention and legal-hold requirements as open decisions. The application never deletes journal rows, and the database refuses deletes and truncation on the journal table. Any archival or purge process must be designed, approved and implemented outside these triggers, and it must not alter history silently.

## Related

- [Disaster recovery](disaster-recovery.md)
- [Rollback](../deployment/rollback.md)
