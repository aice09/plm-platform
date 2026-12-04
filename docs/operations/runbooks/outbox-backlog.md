# Runbook: outbox backlog

**Alerts:** `PLMOutboxLagHigh` (oldest undelivered event older than 300 seconds for 10 minutes), `PLMOutboxDeliveryFailures` (more than 5 failed deliveries in 15 minutes).

**Audience:** on-call operator. **Approval:** changing webhook configuration or the signing secret needs the owner of the subscriber system and a GitOps change. Any direct write to the `outbox` table needs explicit human approval.

## What the alert means

Every state change writes a row to `project_events` and a matching row to `outbox` in the same transaction. The worker delivers unsent rows as signed webhooks to the URLs in `PLM_OUTBOX_WEBHOOK_URLS`. An event is marked delivered only when every configured URL accepts it. Failed attempts are retried with a backoff capped at one hour, and the row stays in the table until delivery succeeds.

Undelivered events are not lost while they remain in the table. Subscribers see them late, not never.

## Check

1. Confirm the worker is running. `kubectl -n <namespace> get pods -l app.kubernetes.io/component=worker`. If `PLMWorkerDown` is also firing, start there.
2. Read the metrics on the worker admin port: `plm_outbox_pending`, `plm_outbox_oldest_pending_seconds`, `plm_outbox_delivery_failures_total`.
3. Read the worker logs for the `outbox delivery failed` lines. Each has `event_id`, `attempt` and `err`.

    ```bash
    kubectl -n <namespace> logs deploy/<release>-worker --since=1h
    ```

4. Read the backlog (read-only). The `last_error` column can contain a subscriber URL; do not paste it into shared tickets without redaction.

    ```sql
    SELECT count(*) AS pending, min(created_at) AS oldest_created
    FROM outbox WHERE delivered_at IS NULL;

    SELECT id, topic, attempts, available_at, left(last_error, 200) AS last_error
    FROM outbox WHERE delivered_at IS NULL
    ORDER BY id LIMIT 20;
    ```

## Likely causes

| Cause | Evidence | Mitigation |
|---|---|---|
| Subscriber down or returning errors | `outbox delivery failed` with HTTP errors in `err` | Ask the subscriber owner to restore service. The worker retries automatically. |
| Wrong URL in configuration | Connection or DNS errors | Correct `PLM_OUTBOX_WEBHOOK_URLS` through GitOps and sync |
| Signature mismatch | Subscriber rejects requests | Confirm the subscriber uses the same signing secret (`PLM_OUTBOX_SIGNING_SECRET`). Never print the secret. Rotate through the secret store with the subscriber owner. |
| Worker not running | `PLMWorkerDown`; no new log lines | See the worker check in [Troubleshooting](../troubleshooting.md) |
| Slow subscriber | Batch takes long; `plm_outbox_oldest_pending_seconds` grows while failures stay low | Each batch holds row locks while webhooks are called. Fix the slow subscriber. |

## Mitigation

- Restore the subscriber or its configuration. The worker drains the backlog on its own after the next successful attempt.
- Do not remove webhook URLs to clear the alert. With no URL configured, the worker marks pending events as delivered without sending them. Subscribers would never receive those events.
- Do not run `UPDATE outbox` or `DELETE FROM outbox`. These bypass delivery and the audit trail.
- Duplicates are expected. When one URL fails, the event is sent again to every configured URL, including those that already accepted it. Subscribers must deduplicate on the event `id`.

## Verify

- `plm_outbox_pending` returns to 0 or to its normal level.
- `plm_outbox_oldest_pending_seconds` is below 300.
- The read-only backlog query returns `pending = 0` (or the normal small count).
- Both alerts resolve.

## Rollback

Revert the configuration change through GitOps (see [Rollback](../../deployment/rollback.md)). Do not roll back the database.

## References

- [Monitoring and alerting](../monitoring-and-alerting.md)
- [Integrations](../../architecture/integrations.md)
- [Backup and restore](../backup-and-restore.md)
