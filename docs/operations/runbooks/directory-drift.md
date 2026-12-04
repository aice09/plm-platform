# Runbook: directory drift

**Alert:** `PLMReconciliationDrift` (the drift counter increased in the last hour).

**Audience:** on-call operator and the owner of the directory data. **Approval:** changing a project's department membership is a business action for the project's responsible holder. The operator must not edit `directory_drift` rows.

## What the alert means

Reconciliation runs every 15 minutes in the worker. It compares the department references stored on projects with the organization structure in the Talaan directory. A reference is a finding (drift) when its department no longer exists or has moved. Each finding is stored in `directory_drift` with a `kind`, the `department_id`, the `project_id` and `detected_at`.

The counter `plm_reconciliation_drift_total` increases only for new findings. An open finding that is seen again is not counted again.

Findings resolve automatically. Each run marks open findings as not seen, then marks as seen the ones it still finds. Any open finding that is still unseen after the run gets `resolved_at`. A fixed directory therefore clears the findings within one reconciliation cycle (about 15 minutes).

## Check

1. Read the worker log line `directory drift`, which has `unknown_references` and `projects_affected`.

    ```bash
    kubectl -n <namespace> logs deploy/<release>-worker --since=1h
    ```

2. Read the open findings (read-only).

    ```sql
    SELECT kind, department_id, project_id, detected_at, seen
    FROM directory_drift
    WHERE resolved_at IS NULL
    ORDER BY detected_at;

    SELECT kind, count(*) AS open_findings
    FROM directory_drift
    WHERE resolved_at IS NULL
    GROUP BY kind;
    ```

3. For each `department_id`, ask the directory owner whether the department was dissolved, renamed or moved. Check the directory through the read endpoints (`GET /v1/directory/organizations` and `GET /v1/directory/organizations/{id}/departments`) with an authorized token, or through Talaan directly.

## Mitigation

- If the department was moved or dissolved in the directory, the project's responsible holder updates the project's department membership through the API. Use the department endpoints in [Projects](../../api/overview.md). Where the change is governed, the change goes through [Approvals](../../workflows/approvals.md).
- If the directory is wrong, the directory owner corrects it in Talaan. The next reconciliation run clears the finding.
- Do not update or delete `directory_drift` rows. The findings table is the evidence trail.

## Verify

- The next reconciliation run logs no new `directory drift` line for the same references.
- The read-only open-findings query returns no rows for the fixed references (`resolved_at` is set).
- `PLMReconciliationDrift` resolves. Note that the alert looks at the counter increase, so it can clear before the findings do.

## Known limits

- If Talaan is unavailable, the reconciliation run fails and the worker logs `worker task failed` with `task=directory-reconciliation`. A missing `directory drift` line is therefore not proof that no drift exists. Check the worker logs first.
- Running more than one worker replica with reconciliation enabled is not verified. Check this before scaling the worker.

## References

- [Monitoring and alerting](../monitoring-and-alerting.md)
- [Integrations](../../architecture/integrations.md)
- [Data model](../../architecture/data-model.md)
