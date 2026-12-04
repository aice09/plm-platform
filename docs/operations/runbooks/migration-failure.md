# Runbook: migration failure

**Symptoms:** the migration Job (`<release>-migrate`) fails; an Argo CD `PreSync` hook stays in progress; new API pods do not start because the schema is behind; a Helm upgrade fails at `pre-upgrade`.

**Audience:** on-call operator and the database owner. **Approval:** terminating a database session, changing database roles or extensions, and any schema change outside the normal migration files need explicit human approval.

## How migrations work

- Migrations are SQL files in `services/api/migrations/`, numbered in order (`0001_core.sql`, `0002_directory_drift.sql`, and so on).
- `plm migrate` takes a PostgreSQL advisory lock, creates the `schema_migrations` table if needed, and applies each file that is not yet recorded there.
- Migrations are forward-only. There are no down migrations. A fix is a new numbered file.
- The first migration needs the `btree_gist` extension (`CREATE EXTENSION IF NOT EXISTS btree_gist`). The database role must be allowed to create it, or the database owner must install it.

## Check

1. Read the Job logs and status.

    ```bash
    kubectl -n <namespace> logs job/<release>-migrate
    kubectl -n <namespace> describe job/<release>-migrate
    ```

    Expected on a healthy first run: `migration applied` lines with `version`. On a rerun with nothing new: no migration lines.

2. Read the applied versions (read-only).

    ```sql
    SELECT version, applied_at FROM schema_migrations ORDER BY version;
    ```

3. If the Job is waiting on the lock, check for advisory locks and the sessions that hold them (read-only).

    ```sql
    SELECT l.pid, l.granted, a.state, a.query_start, left(a.query, 120) AS query
    FROM pg_locks l
    LEFT JOIN pg_stat_activity a ON a.pid = l.pid
    WHERE l.locktype = 'advisory';
    ```

## Likely causes

| Cause | Evidence | Action |
|---|---|---|
| Missing `btree_gist` permission | Error about the extension in the Job log | The database owner installs `btree_gist`, then the Job is rerun |
| Another migration run holds the lock | Granted advisory lock held by a session that is still active | Wait for it to finish. If it is stuck, a human decides whether to end the session. |
| SQL error in a new migration file | Error names the file or statement | Fix the file in a new commit and review it. Do not edit a migration that has already been applied. |
| Connection or credential failure | Error from the database connection | Check the secret `plm-api-secrets` key `database-url` exists and the network policy egress allows the database. Do not print the value. |

## Mitigation

- Fix the cause, then rerun the Job. A migration that failed should not be recorded in `schema_migrations`, so the rerun attempts it again. Confirm with the query in the Check section.
- With Argo CD, sync again after the fix. With Helm alone, rerun the upgrade.
- Do not edit `schema_migrations` by hand. Do not drop or rewrite applied tables to make a migration pass.
- Do not roll the API image back to a version older than the schema without checking [Rollback](../../deployment/rollback.md). Older code may not match the newer schema.
- Ending a stuck session (`pg_terminate_backend`) is an action on production data. Get human approval first.

## Verify

- The Job completes with status `Complete`.
- `SELECT version, applied_at FROM schema_migrations ORDER BY version;` lists every file in `services/api/migrations/`.
- The API and worker pods become ready, and `GET /readyz` on the admin port returns `ready`.

## References

- [Kubernetes rollout check](../../deployment/kubernetes.md)
- [Rollback](../../deployment/rollback.md)
- [Troubleshooting](../troubleshooting.md)
