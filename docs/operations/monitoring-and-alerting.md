# Monitoring and alerting

This page lists the metrics, alerts, endpoints and log fields that the code provides. Dashboards and service-level objectives are not defined in the repository.

## Endpoints

Both `serve` and `worker` run an admin server on `PLM_ADMIN_ADDR` (default `:9090`). The chart exposes it only to the monitoring namespace, through the NetworkPolicy.

| Path | Component | Response |
|---|---|---|
| `GET /livez` | API, worker | `ok` while the process runs |
| `GET /readyz` | API, worker | `ready` when PostgreSQL answers a ping within 2 seconds; otherwise `503` with `not ready` |
| `GET /metrics` | API, worker | Prometheus text format |

The public API does not expose metrics. `GET /v1/integrations/health` (authenticated) reports the status of `postgres` and `talaan`. It is for operators, not for Prometheus.

## Scrape configuration

| Resource | Target | Interval (default) |
|---|---|---|
| ServiceMonitor `<fullname>-api` | API Service, port `admin`, path `/metrics` | `monitoring.serviceMonitor.interval`, 30 s |
| PodMonitor `<fullname>-worker` | Worker pods, port `admin`, path `/metrics` | same |

The `jobLabel` is `app.kubernetes.io/component`, so the job label is `api` or `worker`. The alert rules depend on those job values.

## Metrics

| Metric | Type | Labels | Emitted by | Meaning |
|---|---|---|---|---|
| `plm_http_requests_total` | counter | `route`, `method`, `code` | API | Requests by route pattern, method and status code. Unmatched paths use `route="unmatched"`. |
| `plm_http_request_duration_seconds` | histogram | `route`, `method` | API | Request latency. Buckets: 5 ms, 10 ms, 25 ms, 50 ms, 100 ms, 250 ms, 500 ms, 1 s, 2.5 s, 5 s. |
| `plm_outbox_pending` | gauge | none | Worker | Undelivered outbox rows |
| `plm_outbox_oldest_pending_seconds` | gauge | none | Worker | Age of the oldest undelivered outbox row |
| `plm_outbox_delivered_total` | counter | none | Worker | Outbox rows marked delivered |
| `plm_outbox_delivery_failures_total` | counter | none | Worker | Failed webhook attempts (one per failed URL call) |
| `plm_reconciliation_drift_total` | counter | none | Worker | New drift findings recorded by reconciliation. Already-open findings are not counted again. |

The Prometheus client library also exposes the standard Go runtime and process metrics on the same endpoint.

The gauges `plm_outbox_pending` and `plm_outbox_oldest_pending_seconds` are refreshed every 15 seconds. `plm_outbox_delivered_total` and the failure counter change with each delivery attempt.

## Alerts

The PrometheusRule (`deploy/helm/plm/templates/prometheusrule.yaml`) defines these alerts. Thresholds come from `monitoring.alerts` in `values.yaml`, and every expression is limited to the release namespace.

| Alert | Severity | Condition | For | Default threshold |
|---|---|---|---|---|
| `PLMAPIDown` | critical | No healthy API target is scraped, or the `up` series is absent | 5 minutes | `up == 0` or absent |
| `PLMAPIErrorRatioHigh` | warning | Share of 5xx responses over 5 minutes | 10 minutes | `monitoring.alerts.apiErrorRatio` = 0.05 |
| `PLMAPILatencyP95High` | warning | p95 latency over 5 minutes | 10 minutes | `monitoring.alerts.apiP95LatencySeconds` = 0.5 |
| `PLMWorkerDown` | critical | No healthy worker target is scraped, or the `up` series is absent | 5 minutes | `up == 0` or absent |
| `PLMOutboxLagHigh` | warning | Oldest undelivered outbox row is older than the threshold | 10 minutes | `monitoring.alerts.outboxOldestPendingSeconds` = 300 |
| `PLMOutboxDeliveryFailures` | warning | More than the threshold of failed deliveries in 15 minutes | 5 minutes | `monitoring.alerts.outboxFailuresPer15m` = 5 |
| `PLMReconciliationDrift` | warning | Drift counter increased in the last hour | 5 minutes | any increase |

The `PLMAPI*` and `PLMWorker*` down alerts are rendered only when that component is enabled. Otherwise `absent()` would fire permanently.

!!! note "Alert wording"
    The `PLMReconciliationDrift` description refers to a downstream system. The drift the metric counts is between PLM's references and the Talaan directory (see [Directory drift](runbooks/directory-drift.md)).

Runbooks: [Outbox backlog](runbooks/outbox-backlog.md) for the outbox alerts, [Directory drift](runbooks/directory-drift.md) for reconciliation, [Approval stuck](runbooks/approval-stuck.md) for governance backlog, and [Migration failure](runbooks/migration-failure.md).

## Logs

Logs are JSON lines on standard output. Every line from the process includes `cmd`, `version` and `commit`.

Request lines (`msg` = `http`) carry `method`, `route`, `status`, `duration_ms` and `correlation_id`. Failed requests with an unclassified error log `request failed` with `err` and `path`. A panic logs `panic`.

Worker lines include `worker task failed` with `task` (`outbox`, `outbox-metrics`, `membership-expiry` or `directory-reconciliation`) and `err`. Reconciliation logs `directory drift` at warning level with `unknown_references` and `projects_affected`. Outbox delivery failures log `outbox delivery failed` with `event_id`, `attempt` and `err`.

Set `PLM_LOG_LEVEL` to `debug` for more detail. Logs must not contain tokens or secrets; keep it that way when adding log lines.

## Tracing

Tracing is enabled when `OTEL_EXPORTER_OTLP_ENDPOINT` is set. The API wraps its HTTP handler with OpenTelemetry instrumentation, and the W3C trace-context and baggage propagators are installed. The worker does not create spans for its jobs.

## Not implemented yet

!!! warning "Not implemented yet"
    Grafana dashboards, service-level objectives and error budgets, alerts for failed workflows, approval backlog age, integration failures and Talaan availability, and audit-log export are not implemented. Specification section 19.6 and 34.3 list these. see BACKLOG
