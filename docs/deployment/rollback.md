# Rollback

This page describes how to roll back the application, the chart and the database. The most important rule: migrations are forward-only and a chart rollback does not undo schema changes.

## Decide what to roll back

| Symptom | Likely layer | Start with |
|---|---|---|
| New API or worker version misbehaves, schema unchanged | Application | Application rollback (below) |
| Migration Job failed | Schema | [Migration failure](../operations/runbooks/migration-failure.md) |
| New version applied a migration and must be undone | Schema | Forward fix, or restore from backup with approval (below) |
| Chart rendering change caused a problem | Chart | Revert the chart version in the values, then sync |

## Application rollback

1. Identify the last known-good release: its commit, image digests and chart version. These are in the release summary of the run that produced them.
2. Confirm that the previous image is compatible with the current schema. Migrations are never reversed, so the older code must work with the newer tables. Check the migration files added after the previous release. If the older code cannot run against the newer schema, a schema fix is needed before rolling back the application.
3. Revert the digests in the environment values in the infrastructure repository (`api.image.digest`, `worker.image.digest`, `web.image.digest`), then sync the GitOps application. See [GitOps](gitops.md).
4. Or, for a laboratory cluster managed by Helm, run `helm rollback <release> <revision>`.
5. Verify the rollout as described in [Kubernetes](kubernetes.md) (rollout check section): readiness, the admin `readyz` endpoint, and an authenticated `GET /v1/integrations/health`.
6. Watch the alerts in [Monitoring and alerting](../operations/monitoring-and-alerting.md) for at least one outbox cycle.

Pods roll back to the previous immutable image. The worker and the API roll back together only if both digests are reverted.

## Chart rollback

Reverting the chart version changes the rendered resources. The migration hook runs again only on upgrade. It runs `plm migrate` from the API image set in the values (`api.image`), not from the chart version itself. Check that image reference before syncing. Applied migrations are skipped, so rerunning the hook is safe.

## Schema

- Migrations are forward-only. The migration runner has no down migrations.
- Do not drop tables, columns, rows or the `schema_migrations` table to "undo" a migration without written approval. Several tables are append-only by design and cannot be changed by the application anyway.
- The safe options are: a forward migration that corrects the problem, or a restore from backup. Restore procedures are in [Backup and restore](../operations/backup-and-restore.md), and restoring is an approved, production-impacting action.

## Recovery checklist

1. Stop the change that caused the problem (pause sync, or revert the digest).
2. Record the current state: the failing revision, pod status, relevant log lines with correlation IDs, and the `schema_migrations` contents.
3. Roll back the application as above.
4. Confirm the readiness and smoke checks.
5. If a migration was involved, follow the runbook and do not change applied migration files.
6. Document the incident and any follow-up in the project's decision and backlog records.

## Not implemented yet

!!! warning "Not implemented yet"
    Automated rollback, canary or blue-green deployment, and automatic rollback on failed smoke checks are not implemented. The chart has no progressive delivery resources. see BACKLOG
